# Fedya Pro File Server v5.2

Лек файлов сървър на Go в един binary файл, без външни зависимости.
*A small single-binary file server written in Go. UI in Bulgarian and English.*

![Начален екран на Fedya Pro](docs/screenshot.png)

## Възможности

- Качване на много файлове и drag & drop; съществуващ файл не се презаписва (`a (1).txt`)
- Нова папка, преименуване, изтриване
- **Търсене** по име в текущата папка и подпапките, по избор и в съдържанието на текстови файлове
- **Преглед** на PDF, DOCX, снимки, текст, аудио и видео
- Бутон „Начало“, кликаем път, сортиране по име, размер и дата
- Лента за прогрес при качване
- Временни линкове: 1 час, 24 часа, 7 дни, еднократни
- Сваляне на папка като ZIP, миниатюри за JPEG, PNG и GIF
- Basic Auth, защита от path traversal, symlink escape и CSRF, systemd hardening
- `GET /health` връща `OK`

![Екран на Fedya Pro, scripts](docs/screenshot2.png)

## Инсталация (Ubuntu / Debian със systemd)

Нужни са Go 1.22+ и git. Ако Go липсва, инсталаторът опитва `apt-get install golang-go`.
Ако версията в дистрибуцията е по-стара, инсталирай Go от <https://go.dev/doc/install>.

```bash
git clone https://github.com/fedya-dev/fedya-pro.git
cd fedya-pro
sudo bash install.sh
```

### Обновяване

```bash
git pull
sudo bash install.sh --update
```

`--update` подменя само binary файла и рестартира услугата. Без него инсталаторът пита отново
за настройките, а старата конфигурация остава в `/etc/fedya-pro.env.bak`.

## Настройки

Файл `/etc/fedya-pro.env` (права 600). След промяна: `sudo systemctl restart fedya-pro`.

| Променлива | По подразбиране | Описание |
|---|---|---|
| `FILE_DIR` | `/var/www/files` | Споделена директория |
| `STATE_DIR` | `/var/lib/fedya` | Къде се пазят временните линкове |
| `BIND_ADDR` | всички | Адрес за слушане |
| `PORT` | `8080` | Порт |
| `SERVER_NAME` | `Fedya's File Server` | Име в интерфейса |
| `UI_LANG` | `bg` | `bg` или `en` |
| `AUTH_USER` | `admin` | Потребител |
| `AUTH_PASS` | няма | **Задължителна.** Без нея (или с `changeme`) сървърът не стартира |
| `MAX_UPLOAD_MB` | `500` | Лимит за една заявка за качване (всички файлове заедно) |

Ако смениш `FILE_DIR` на ръка, промени и `ReadWritePaths` и `WorkingDirectory` в
`/etc/systemd/system/fedya-pro.service`, после `sudo systemctl daemon-reload`.

## HTTPS зад reverse proxy

Basic Auth по обикновен HTTP не е криптиран. Задай `BIND_ADDR=127.0.0.1` и сложи proxy отпред.

Caddy:

```
files.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

nginx (в `server` блока с TLS):

```nginx
client_max_body_size 500m;
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_request_buffering off;
    proxy_buffering off;
}
```

## Ограничения

- Един потребител.
- DOCX прегледът е опростен: без точно оформление, номерация, цветове, колонтитули и бележки под линия.
  Списъците се показват с точки. Старият формат `.doc` не се поддържа.
- Временният линк дава достъп **без парола** на всеки, който го има.
- Търсенето в съдържание е само в текстови файлове до 2 MB (не в PDF и Office документи).
  Дава най-много 500 резултата и спира след 15 секунди.
- На мобилни браузъри PDF прегледът в страницата може да не работи. Ползвай „Отвори в нов раздел“.
- Няма вградено ограничаване на опитите за вход, само забавяне. За публичен достъп ползвай fail2ban или VPN.

## Разработка

```bash
go test ./...
CGO_ENABLED=0 go build -ldflags="-s -w" -o fedya-pro ./cmd/fedya
AUTH_PASS='силна-парола' FILE_DIR=./data STATE_DIR=./state ./fedya-pro
```

```
cmd/fedya/          main.go, files.go, docx.go, search.go, links.go, texts.go, main_test.go
cmd/fedya/web/      HTML, CSS, JavaScript (вграждат се в binary файла)
install.sh          инсталатор
docs/               скрийншот
systemd/            примерен unit файл
```

## Лиценз

MIT © 2026 Fedya Serafiev

## Автор

Федя Серафиев — https://serafiev.com/
