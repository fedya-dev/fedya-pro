#!/bin/bash
#
# Fedya Pro File Server v5.0 — Production Installer
# https://github.com/fedya-dev/fedya-pro
#
# Usage:
#   curl -sSL https://raw.githubusercontent.com/fedya-dev/fedya-pro/main/install.sh | sudo bash
#   or
#   sudo ./install.sh
#

set -euo pipefail

RED='\e[1;31m'
GREEN='\e[1;32m'
YELLOW='\e[1;33m'
BLUE='\e[1;34m'
CYAN='\e[1;36m'
MAGENTA='\e[1;35m'
NC='\e[0m'

clear

echo -e "${CYAN}"
cat << "EOF"
  ███████╗███████╗██████╗ ██╗   ██╗ █████╗     ██████╗ ██████╗  ██████╗ 
  ██╔════╝██╔════╝██╔══██╗╚██╗ ██╔╝██╔══██╗    ██╔══██╗██╔══██╗██╔═══██╗
  █████╗  █████╗  ██║  ██║ ╚████╔╝ ███████║    ██████╔╝██████╔╝██║   ██║
  ██╔══╝  ██╔══╝  ██║  ██║  ╚██╔╝  ██╔══██║    ██╔═══╝ ██╔══██╗██║   ██║
  ██║     ███████╗██████╔╝   ██║   ██║  ██║    ██║     ██║  ██║╚██████╔╝
  ╚═╝     ╚══════╝╚═════╝    ╚═╝   ╚═╝  ╚═╝    ╚═╝     ╚═╝  ╚═╝ ╚═════╝ 
EOF
echo -e "${NC}"

echo -e "${MAGENTA}FEDYA PRO FILE SERVER v5.0 — PRODUCTION READY${NC}"
echo -e "${BLUE}════════════════════════════════════════════════════════════════════════${NC}"
echo

if [ "$EUID" -ne 0 ]; then
    echo -e "${RED}❌ Please run as root (sudo)${NC}"
    exit 1
fi

# -------------------- Configuration --------------------
echo -e "${YELLOW}⚙️  Server configuration:${NC}"
echo

read -p "$(echo -e "${CYAN}📁 Files directory${NC} [${GREEN}/var/www/files${NC}]: ")" DIR
DIR=${DIR:-"/var/www/files"}

read -p "$(echo -e "${CYAN}🌐 Port${NC} [${GREEN}8080${NC}]: ")" PORT
PORT=${PORT:-"8080"}

read -p "$(echo -e "${CYAN}🏷️  Server name${NC} [${GREEN}Fedya's File Server${NC}]: ")" NAME
NAME=${NAME:-"Fedya's File Server"}

read -p "$(echo -e "${CYAN}🌍 Language (bg/en)${NC} [${GREEN}bg${NC}]: ")" LANG
LANG=${LANG:-"bg"}

read -p "$(echo -e "${CYAN}👤 Basic Auth username${NC} [${GREEN}admin${NC}]: ")" AUTH_USER
AUTH_USER=${AUTH_USER:-"admin"}

read -s -p "$(echo -e "${CYAN}🔑 Basic Auth password${NC} (leave empty to generate): ")" AUTH_PASS
echo
if [ -z "$AUTH_PASS" ]; then
    AUTH_PASS=$(openssl rand -base64 16 | tr -d '=+/' | cut -c1-16)
    echo -e "${YELLOW}⚠️  Generated password: ${GREEN}${AUTH_PASS}${NC}"
fi

read -p "$(echo -e "${CYAN}📦 Max upload size (MB)${NC} [${GREEN}500${NC}]: ")" MAX_UPLOAD
MAX_UPLOAD=${MAX_UPLOAD:-"500"}

read -p "$(echo -e "${CYAN}🔧 Install as systemd service?${NC} [${GREEN}Y${NC}/n]: ")" SVC
[[ "$SVC" =~ ^[Nn]$ ]] && SERVICE=false || SERVICE=true

# -------------------- Preparation --------------------
echo -e "\n${YELLOW}📦 Preparing system...${NC}"

if ! id "fedya" &>/dev/null; then
    useradd --system --home-dir /var/lib/fedya --shell /usr/sbin/nologin fedya
    echo -e "  Created system user: fedya"
fi

mkdir -p "$DIR" /var/lib/fedya /var/log/fedya
chown -R fedya:fedya "$DIR" /var/lib/fedya /var/log/fedya
chmod 750 "$DIR"

# Install Go if missing
if ! command -v go &>/dev/null; then
    echo -e "${YELLOW}📥 Installing Go...${NC}"
    apt-get update -qq
    apt-get install -y -qq golang-go
fi

# -------------------- Build --------------------
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TMP=$(mktemp -d)
cd "$TMP"

echo -e "${YELLOW}🔨 Building server...${NC}"

# Prefer local source if available (when running from cloned repo)
if [ -f "$SCRIPT_DIR/cmd/fedya/main.go" ]; then
    echo -e "${GREEN}✓ Using local source from: $SCRIPT_DIR${NC}"
    cp -r "$SCRIPT_DIR/cmd" "$SCRIPT_DIR/go.mod" .
else
    # Fallback: download from GitHub (correct repo)
    REPO_URL="https://github.com/fedya-dev/fedya-pro.git"
    echo -e "${YELLOW}📥 Downloading source from GitHub...${NC}"

    if command -v git &>/dev/null; then
        # Use --depth 1 for faster clone, and GIT_TERMINAL_PROMPT=0 to prevent hanging on auth
        if ! GIT_TERMINAL_PROMPT=0 git clone --depth 1 "$REPO_URL" src 2>/dev/null; then
            echo -e "${RED}❌ Failed to clone repository. Please check:${NC}"
            echo -e "${RED}   - Internet connection${NC}"
            echo -e "${RED}   - Repository exists: $REPO_URL${NC}"
            echo -e "${YELLOW}💡 Tip: Clone the repo manually first, then run install.sh from the cloned directory${NC}"
            exit 1
        fi
        cp -r src/cmd src/go.mod .
    else
        echo -e "${RED}❌ git is required to download source. Install git or clone the repo first.${NC}"
        exit 1
    fi
fi

if ! CGO_ENABLED=0 go build -ldflags="-s -w" -o fedya-pro ./cmd/fedya; then
    echo -e "${RED}❌ Build failed${NC}"
    exit 1
fi

install -m 755 fedya-pro /usr/local/bin/fedya-pro
chown root:root /usr/local/bin/fedya-pro

# -------------------- Systemd --------------------
systemctl stop fedya-pro 2>/dev/null || true

if $SERVICE; then
    # Secure environment file for password
    cat > /etc/fedya-pro.env << EOF
FILE_DIR=$DIR
PORT=$PORT
SERVER_NAME=$NAME
LANG=$LANG
AUTH_USER=$AUTH_USER
AUTH_PASS=$AUTH_PASS
MAX_UPLOAD_MB=$MAX_UPLOAD
EOF
    chmod 600 /etc/fedya-pro.env
    chown root:root /etc/fedya-pro.env

    cat > /etc/systemd/system/fedya-pro.service << EOF
[Unit]
Description=$NAME - Production File Server
Documentation=https://github.com/fedya-dev/fedya-pro
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=fedya
Group=fedya
EnvironmentFile=/etc/fedya-pro.env
ExecStart=/usr/local/bin/fedya-pro
WorkingDirectory=$DIR
Restart=always
RestartSec=3
LimitNOFILE=65535

# Hardening
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=$DIR /var/lib/fedya /var/log/fedya
PrivateTmp=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectControlGroups=true
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
RestrictNamespaces=true
LockPersonality=true
MemoryDenyWriteExecute=true
RestrictRealtime=true

[Install]
WantedBy=multi-user.target
EOF

    systemctl daemon-reload
    systemctl enable fedya-pro
    systemctl start fedya-pro

    echo -e "${GREEN}✅ Service is active${NC}"
    sleep 1
    systemctl --no-pager -l status fedya-pro || true
else
    echo -e "\n${YELLOW}📝 Manual start command:${NC}"
    echo -e "${CYAN}FILE_DIR='$DIR' PORT='$PORT' SERVER_NAME='$NAME' LANG='$LANG' AUTH_USER='$AUTH_USER' AUTH_PASS='$AUTH_PASS' MAX_UPLOAD_MB='$MAX_UPLOAD' /usr/local/bin/fedya-pro${NC}"
fi

# -------------------- Done --------------------
IP=$(hostname -I 2>/dev/null | awk '{print $1}' || echo "YOUR_IP")

echo
echo -e "${GREEN}🎉 FEDYA PRO v5.0 IS READY!${NC}"
echo
echo -e "${CYAN}🌐 Access:${NC}"
echo -e "   ${YELLOW}http://$IP:$PORT${NC}"
echo
echo -e "${MAGENTA}🔐 Login credentials:${NC}"
echo -e "   Username: ${GREEN}$AUTH_USER${NC}"
echo -e "   Password: ${GREEN}$AUTH_PASS${NC}"
echo
echo -e "${GREEN}✅ Features:${NC}"
echo -e "   • Basic Auth protection"
echo -e "   • Runs as non-root (fedya)"
echo -e "   • Persistent temporary links"
echo -e "   • File/folder deletion"
echo -e "   • Drag & Drop upload"
echo -e "   • Graceful shutdown"
echo -e "   • Systemd hardening"
echo -e "   • Health check: /health"
echo
echo -e "${YELLOW}💡 Recommendation: put nginx or Caddy in front for HTTPS${NC}"
echo -e "${BLUE}📚 Docs: https://github.com/fedya-dev/fedya-pro${NC}"

rm -rf "$TMP"
