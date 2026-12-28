// Fedya Pro File Server — лек файлов сървър в един binary файл.
package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"errors"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed web
var webFS embed.FS

var pages = template.Must(template.ParseFS(webFS, "web/*.html"))

type App struct {
	root      string // реалният (без symlink) път до споделената директория
	name      string
	lang      string
	user      string
	pass      string
	maxUpload int64
	links     *LinkStore
	thumbs    chan struct{} // ограничава паралелните миниатюри
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func newApp(dir, stateDir string) (*App, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, err
	}
	links, err := openLinks(filepath.Join(stateDir, "links.json"), root)
	if err != nil {
		return nil, err
	}
	return &App{root: root, links: links, thumbs: make(chan struct{}, 2),
		name: "Fedya's File Server", lang: "bg", user: "admin", maxUpload: 500 << 20}, nil
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()

	// Без парола
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("OK")) })
	mux.HandleFunc("GET /temp/{token}", a.tempLink)
	mux.HandleFunc("POST /temp/{token}", a.tempLink)
	mux.Handle("GET /-/static/", http.StripPrefix("/-/", http.FileServerFS(mustSub(webFS, "web"))))

	// С парола
	mux.HandleFunc("GET /{path...}", a.auth(a.browse))
	mux.HandleFunc("POST /{path...}", a.auth(a.upload))
	mux.HandleFunc("GET /-/docx/{path...}", a.auth(a.docx))
	mux.HandleFunc("GET /-/search", a.auth(a.search))
	mux.HandleFunc("GET /-/zip/{path...}", a.auth(a.zip))
	mux.HandleFunc("GET /-/thumb/{path...}", a.auth(a.thumb))
	mux.HandleFunc("POST /-/mkdir", a.auth(a.mkdir))
	mux.HandleFunc("POST /-/rename", a.auth(a.rename))
	mux.HandleFunc("POST /-/delete", a.auth(a.remove))
	mux.HandleFunc("POST /-/link", a.auth(a.createLink))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Content-Security-Policy",
			"default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'self'")
		mux.ServeHTTP(w, r)
	})
}

// auth: Basic Auth + защита от CSRF за заявките, които променят нещо.
func (a *App) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		userOK := subtle.ConstantTimeCompare([]byte(user), []byte(a.user))
		passOK := subtle.ConstantTimeCompare([]byte(pass), []byte(a.pass))
		if !ok || userOK&passOK != 1 {
			if ok {
				host, _, _ := net.SplitHostPort(r.RemoteAddr)
				log.Printf("неуспешен вход от %s (X-Forwarded-For: %q)", host, r.Header.Get("X-Forwarded-For"))
				time.Sleep(time.Second)
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="Fedya Pro", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && !sameOrigin(r) {
			http.Error(w, "Cross-origin request blocked", http.StatusForbidden)
			return
		}
		next(w, r)
	}
}

func sameOrigin(r *http.Request) bool {
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" {
		return site == "same-origin" || site == "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // curl и други не-браузъри
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host == r.Host
}

func main() {
	a, err := newApp(getenv("FILE_DIR", "/var/www/files"), getenv("STATE_DIR", "/var/lib/fedya"))
	if err != nil {
		log.Fatalf("инициализация: %v", err)
	}
	a.name = getenv("SERVER_NAME", a.name)
	// LANG е системна променлива (напр. bg_BG.UTF-8); пази се само за стари инсталации.
	if strings.HasPrefix(getenv("UI_LANG", os.Getenv("LANG")), "en") {
		a.lang = "en"
	}
	a.user = getenv("AUTH_USER", a.user)
	a.pass = os.Getenv("AUTH_PASS")
	if a.pass == "" || a.pass == "changeme" {
		log.Fatal("задай силна парола в AUTH_PASS")
	}
	if mb, err := strconv.ParseInt(getenv("MAX_UPLOAD_MB", "500"), 10, 64); err == nil && mb > 0 && mb < 1<<30 {
		a.maxUpload = mb << 20
	}

	// Без Read/Write timeout: те прекъсват големи качвания и сваляния.
	srv := &http.Server{
		Addr:              net.JoinHostPort(os.Getenv("BIND_ADDR"), getenv("PORT", "8080")),
		Handler:           a.routes(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Printf("%s слуша на %s, директория %s", a.name, srv.Addr, a.root)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	stop()
}
