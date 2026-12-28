#!/usr/bin/env bash
#
# Fedya Pro File Server v5.2 — installer
# https://github.com/fedya-dev/fedya-pro
#
# Usage:
#   sudo ./install.sh
#   sudo ./install.sh --update    # само нов binary, настройките остават
#   curl -fsSL https://raw.githubusercontent.com/fedya-dev/fedya-pro/main/install.sh | sudo bash
#

set -euo pipefail

REPO_URL="https://github.com/fedya-dev/fedya-pro.git"
BIN=/usr/local/bin/fedya-pro
ENV_FILE=/etc/fedya-pro.env
UNIT=/etc/systemd/system/fedya-pro.service
TMP=""

RED=$'\e[1;31m' GREEN=$'\e[1;32m' YELLOW=$'\e[1;33m' CYAN=$'\e[1;36m' NC=$'\e[0m'

info() { printf '%s\n' "${CYAN}==>${NC} $*"; }
warn() { printf '%s\n' "${YELLOW}ВНИМАНИЕ:${NC} $*" >&2; }
die()  { printf '%s\n' "${RED}ГРЕШКА:${NC} $*" >&2; exit 1; }

cleanup() { if [[ -n "$TMP" ]]; then rm -rf -- "$TMP"; fi; }
trap cleanup EXIT

# ask VAR "въпрос" "стойност по подразбиране"
# Чете от терминала, за да работи и при "curl ... | sudo bash".
ask() {
    local answer
    read -r -p "$2 [$3]: " answer </dev/tty
    printf -v "$1" '%s' "${answer:-$3}"
}

# Екраниране за стойност в двойни кавички в EnvironmentFile
quote() {
    local s=${1//\\/\\\\}
    s=${s//\"/\\\"}
    s=${s//\$/\\\$}
    s=${s//\`/\\\`}
    printf '"%s"' "$s"
}

UPDATE=false
case "${1:-}" in
    "") ;;
    --update) UPDATE=true ;;
    *) die "Непознат параметър: $1" ;;
esac

[[ $EUID -eq 0 ]] || die "Стартирай с sudo."
if $UPDATE; then
    [[ -f "$ENV_FILE" && -f "$UNIT" ]] || die "Няма предишна инсталация като услуга. Пусни без --update."
else
    { : </dev/tty; } 2>/dev/null || die "Няма интерактивен терминал."
fi

# -------------------- Зависимости и изходен код --------------------
# Всичко, което може да се провали, е преди промените по системата.
export PATH="$PATH:/usr/local/go/bin"

if ! command -v go >/dev/null; then
    info "Инсталирам Go..."
    apt-get update -qq
    apt-get install -y -qq golang-go
fi

GO_VER=$(GOTOOLCHAIN=local go env GOVERSION 2>/dev/null || true)
GO_VER=${GO_VER#go}
[[ -n "$GO_VER" ]] && printf '1.22\n%s\n' "$GO_VER" | sort -V -C ||
    die "Нужен е Go 1.22 или по-нов (наличен: ${GO_VER:-неизвестен}). Виж https://go.dev/doc/install"

TMP=$(mktemp -d)
SCRIPT_PATH=${BASH_SOURCE[0]:-}
SRC=""
if [[ -n "$SCRIPT_PATH" ]]; then
    SRC=$(cd -- "$(dirname -- "$SCRIPT_PATH")" && pwd)
fi

if [[ -z "$SRC" || ! -f "$SRC/go.mod" ]]; then
    command -v git >/dev/null || die "Липсва git: apt-get install git"
    info "Изтеглям кода от $REPO_URL"
    GIT_TERMINAL_PROMPT=0 git clone --quiet --depth 1 "$REPO_URL" "$TMP/src" ||
        die "Клонирането се провали."
    SRC="$TMP/src"
fi

[[ -f "$SRC/cmd/fedya/main.go" ]] ||
    die "Липсва $SRC/cmd/fedya/main.go. Изходният код не е в хранилището (провери .gitignore)."

info "Компилирам..."
( cd -- "$SRC" && CGO_ENABLED=0 go build -buildvcs=false -trimpath \
    -ldflags="-s -w" -o "$TMP/fedya-pro" ./cmd/fedya ) || die "Компилацията се провали."

if $UPDATE; then
    install -o root -g root -m 755 "$TMP/fedya-pro" "$BIN"
    systemctl restart fedya-pro
    sleep 2
    systemctl is-active --quiet fedya-pro ||
        die "Услугата не стартира. Виж: journalctl -u fedya-pro -n 50"
    info "${GREEN}Обновено. Настройките не са променяни.${NC}"
    exit 0
fi

# -------------------- Настройки --------------------
ask DIR         "Директория за файлове" /var/www/files
ask PORT        "Порт" 8080
ask BIND        "Адрес за слушане (127.0.0.1 зад reverse proxy)" 0.0.0.0
ask NAME        "Име на сървъра" "Fedya's File Server"
ask UI_LANG     "Език (bg/en)" bg
ask AUTH_USER   "Потребител" admin
read -r -s -p "Парола (празно = генерирана): " AUTH_PASS </dev/tty
echo
ask MAX_UPLOAD  "Максимален размер за качване в MB" 500
ask SVC         "Инсталиране като systemd услуга (y/n)" y

DIR=$(realpath -m -- "$DIR")
[[ "$DIR" =~ ^/[A-Za-z0-9._/-]+$ ]] ||
    die "Пътят може да съдържа само латински букви, цифри и . _ - /"
case "$DIR/" in
    //|/bin/*|/boot/*|/dev/*|/etc/*|/lib/*|/lib64/*|/proc/*|/sbin/*|/sys/*|/usr/*)
        die "$DIR е системна директория." ;;
    /home/*|/root/*|/run/user/*)
        die "$DIR е недостъпна за услугата (ProtectHome=true)." ;;
    /tmp/*|/var/tmp/*)
        die "$DIR е недостъпна за услугата (PrivateTmp=true)." ;;
    /var/|/var/www/|/srv/|/opt/|/mnt/|/media/)
        die "Избери поддиректория, не самата $DIR." ;;
esac
[[ "$PORT" =~ ^[1-9][0-9]{0,4}$ ]] && (( PORT <= 65535 )) || die "Невалиден порт: $PORT"
[[ "$BIND" =~ ^[0-9a-fA-F.:]+$ ]] || die "Невалиден адрес: $BIND"
[[ "$MAX_UPLOAD" =~ ^[1-9][0-9]{0,6}$ ]] || die "Невалиден размер: $MAX_UPLOAD"
[[ "$UI_LANG" == bg || "$UI_LANG" == en ]] || die "Езикът трябва да е bg или en."
[[ "$AUTH_USER" != *:* ]] || die "Basic Auth не позволява ':' в потребителското име."

GENERATED=false
if [[ -z "$AUTH_PASS" ]]; then
    AUTH_PASS=$(head -c 512 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9' | cut -c1-20)
    GENERATED=true
fi

SERVICE=true
[[ "$SVC" =~ ^[Nn]$ ]] && SERVICE=false
if ! $SERVICE && (( PORT < 1024 )); then
    die "Порт под 1024 без systemd услуга не работи за потребител fedya."
fi
if $SERVICE && [[ ! -d /run/systemd/system ]]; then
    die "systemd не работи на тази машина. Стартирай пак и избери 'n'."
fi

# -------------------- Инсталация --------------------
if ! id fedya &>/dev/null; then
    useradd --system --user-group --home-dir /var/lib/fedya \
        --shell /usr/sbin/nologin fedya
fi

# Без рекурсивен chown върху съществуващи данни
if [[ ! -d "$DIR" ]] || [[ -z "$(ls -A -- "$DIR")" ]]; then
    install -d -o fedya -g fedya -m 750 -- "$DIR"
else
    warn "$DIR не е празна. Не променям права. Ако потребител fedya няма достъп:"
    warn "  sudo chown -R fedya:fedya $DIR"
fi
install -d -o fedya -g fedya -m 750 /var/lib/fedya /var/log/fedya

install -o root -g root -m 755 "$TMP/fedya-pro" "$BIN"

if [[ -e "$ENV_FILE" ]]; then
    cp -p -- "$ENV_FILE" "$ENV_FILE.bak"
    warn "Старата конфигурация е запазена в $ENV_FILE.bak"
fi
(
    umask 077
    {
        echo "FILE_DIR=$(quote "$DIR")"
        echo "PORT=$PORT"
        echo "BIND_ADDR=$BIND"
        echo "SERVER_NAME=$(quote "$NAME")"
        echo "UI_LANG=$UI_LANG"
        echo "AUTH_USER=$(quote "$AUTH_USER")"
        echo "AUTH_PASS=$(quote "$AUTH_PASS")"
        echo "MAX_UPLOAD_MB=$MAX_UPLOAD"
    } >"$ENV_FILE"
)
chmod 600 "$ENV_FILE"

if $SERVICE; then
    CAPS=""
    if (( PORT < 1024 )); then
        CAPS=$'AmbientCapabilities=CAP_NET_BIND_SERVICE\nCapabilityBoundingSet=CAP_NET_BIND_SERVICE'
    fi
    cat >"$UNIT" <<EOF
[Unit]
Description=Fedya Pro File Server
Documentation=https://github.com/fedya-dev/fedya-pro
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=fedya
Group=fedya
EnvironmentFile=$ENV_FILE
ExecStart=$BIN
WorkingDirectory=$DIR
Restart=always
RestartSec=3
LimitNOFILE=65535
$CAPS

# Hardening
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$DIR /var/lib/fedya /var/log/fedya
PrivateTmp=true
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
RestrictNamespaces=true
LockPersonality=true
MemoryDenyWriteExecute=true
RestrictRealtime=true
SystemCallFilter=@system-service
SystemCallErrorNumber=EPERM

[Install]
WantedBy=multi-user.target
EOF
    systemctl daemon-reload
    systemctl enable --quiet fedya-pro
    systemctl restart fedya-pro
    sleep 2
    systemctl is-active --quiet fedya-pro ||
        die "Услугата не стартира. Виж: journalctl -u fedya-pro -n 50"
    info "${GREEN}Услугата работи.${NC}"
else
    info "Ръчно стартиране:"
    echo "  sudo bash -c 'set -a; . $ENV_FILE; exec runuser -u fedya -- $BIN'"
fi

IP=$BIND
if [[ "$BIND" == 0.0.0.0 || "$BIND" == :: ]]; then
    IP=$(hostname -I 2>/dev/null | awk '{print $1}' || true)
fi
echo
echo "Адрес:       http://${IP:-IP_НА_СЪРВЪРА}:$PORT"
echo "Потребител:  $AUTH_USER"
if $GENERATED; then
    echo "Парола:      $AUTH_PASS   (записана и в $ENV_FILE)"
fi
warn "Basic Auth по HTTP не е криптиран. Сложи Caddy или nginx с HTTPS отпред."
