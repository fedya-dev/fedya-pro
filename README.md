# Fedya Pro File Server v5.0

**Production-ready single-binary file server** written in Go.

Modern web UI · Temporary share links · ZIP download · Image thumbnails · Drag & Drop · Basic Auth · Systemd hardening

---

## ✨ Features

| Feature | Description |
|---------|-------------|
| **Basic Auth** | Username + password protection (constant-time comparison) |
| **Temporary links** | 1h / 24h / 7d / one-time links (persisted to disk) |
| **Upload** | Multi-file + Drag & Drop |
| **ZIP** | Download entire folder as ZIP |
| **Thumbnails** | Automatic image previews |
| **Delete** | Remove files and folders |
| **Multi-language** | Bulgarian (`bg`) and English (`en`) |
| **Security** | Non-root user, path traversal protection, systemd hardening |
| **Health check** | `GET /health` → `OK` |
| **Graceful shutdown** | SIGINT / SIGTERM |

---

## 🚀 Quick Install (Ubuntu / Debian)

```bash
# Clone the repository
git clone https://github.com/urocibg/fedya-pro.git
cd fedya-pro

# Run the installer
sudo ./install.sh
```

The installer will:

1. Create a system user `fedya`
2. Ask for configuration (directory, port, language, credentials…)
3. Build the binary
4. Install a hardened systemd service
5. Start the server

After installation open:

```
http://YOUR_SERVER_IP:8080
```

---

## ⚙️ Configuration

All settings are passed via environment variables:

| Variable | Default | Description |
|----------|---------|-------------|
| `FILE_DIR` | `/var/www/files` | Root directory for files |
| `PORT` | `8080` | Listen port |
| `SERVER_NAME` | `Fedya's File Server` | Display name in UI |
| `LANG` | `bg` | Interface language (`bg` or `en`) |
| `AUTH_USER` | `admin` | Basic Auth username |
| `AUTH_PASS` | `changeme` | Basic Auth password |
| `MAX_UPLOAD_MB` | `500` | Maximum upload size in MB |

When using the systemd service, credentials are stored in:

```
/etc/fedya-pro.env          # permissions 600
```

---

## 🔒 Security Notes

- The server **runs as non-root** user `fedya`
- Path traversal is blocked
- Temporary links are stored in `/var/lib/fedya/links.json`
- Systemd unit includes multiple hardening directives
- **Strongly recommended**: put **nginx** or **Caddy** in front and enable HTTPS

Example minimal Caddy config:

```
files.example.com {
    reverse_proxy localhost:8080
}
```

---

## 🛠 Manual Build

```bash
git clone https://github.com/urocibg/fedya-pro.git
cd fedya-pro

CGO_ENABLED=0 go build -ldflags="-s -w" -o fedya-pro ./cmd/fedya

# Run
FILE_DIR=/var/www/files \
PORT=8080 \
AUTH_USER=admin \
AUTH_PASS=your-strong-password \
./fedya-pro
```

---

## 📁 Project Structure

```
fedya-pro/
├── cmd/fedya/main.go          # Application source
├── systemd/fedya-pro.service  # Systemd unit template
├── install.sh                 # One-command installer
├── go.mod
├── LICENSE                    # MIT
└── README.md
```

---

## 🇧🇬 Български

### Какво е Fedya Pro?

Лек и модерен файлов сървър в един бинарен файл. Подходящ за:

- споделяне на файлове в локална мрежа
- временни линкове към клиенти
- прост личен cloud

### Бърза инсталация

```bash
git clone https://github.com/urocibg/fedya-pro.git
cd fedya-pro
sudo ./install.sh
```

### Важни препоръки

1. Винаги слагай **nginx** или **Caddy** пред сървъра за HTTPS.
2. Използвай силна парола.
3. Не излагай порта директно в интернет без reverse proxy.

---

## License

MIT License © 2026 Fedya Serafiev / [linuxdev](https://linuxdev.fedia.eu/)
