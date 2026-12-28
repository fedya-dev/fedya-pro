package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type TempLink struct {
	Path    string    `json:"path"` // относителен спрямо FILE_DIR
	Expiry  time.Time `json:"expiry"`
	OneTime bool      `json:"one_time"`
	Used    bool      `json:"used,omitempty"` // от стария формат
}

type LinkStore struct {
	mu    sync.Mutex
	file  string
	links map[string]TempLink
}

func openLinks(file, root string) (*LinkStore, error) {
	s := &LinkStore{file: file, links: map[string]TempLink{}}
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &s.links); err != nil {
		return nil, err
	}
	for k, l := range s.links { // v5.0 пазеше абсолютни пътища
		if filepath.IsAbs(l.Path) {
			rel, err := filepath.Rel(root, l.Path)
			if err != nil || !filepath.IsLocal(rel) {
				delete(s.links, k)
				continue
			}
			l.Path = filepath.ToSlash(rel)
			s.links[k] = l
		}
	}
	return s, nil
}

// save се вика при заключен mutex; изчиства изтеклите и пише атомарно.
func (s *LinkStore) save() error {
	for k, l := range s.links {
		if l.Used || time.Now().After(l.Expiry) {
			delete(s.links, k)
		}
	}
	data, err := json.MarshalIndent(s.links, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(s.file+".tmp", data, 0o600); err != nil {
		return err
	}
	return os.Rename(s.file+".tmp", s.file)
}

func (s *LinkStore) add(l TempLink) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.links[token] = l
	return token, s.save()
}

// get връща валиден линк; consume го унищожава в същото заключване.
func (s *LinkStore) get(token string, consume bool) (TempLink, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.links[token]
	if !ok || l.Used || time.Now().After(l.Expiry) {
		return TempLink{}, false, nil
	}
	if consume {
		delete(s.links, token)
		if err := s.save(); err != nil {
			s.links[token] = l
			return TempLink{}, false, err
		}
	}
	return l, true, nil
}

// forget маха линковете към изтрит или преименуван път.
func (s *LinkStore) forget(rel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, l := range s.links {
		if l.Path == rel || strings.HasPrefix(l.Path, rel+"/") {
			delete(s.links, k)
		}
	}
	if err := s.save(); err != nil {
		log.Print(err)
	}
}

func (a *App) createLink(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	rel := clean(r.PostFormValue("path"))
	full, err := a.resolve(rel)
	if err != nil {
		fail(w, err)
		return
	}
	if info, err := os.Stat(full); err != nil || !info.Mode().IsRegular() {
		http.Error(w, "Not a file", http.StatusBadRequest)
		return
	}
	ttl := map[string]time.Duration{"1h": time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "once": 30 * 24 * time.Hour}
	kind := r.PostFormValue("e")
	d, ok := ttl[kind]
	if !ok {
		http.Error(w, "Invalid expiry", http.StatusBadRequest)
		return
	}
	l := TempLink{Path: rel, Expiry: time.Now().Add(d), OneTime: kind == "once"}
	token, err := a.links.add(l)
	if err != nil {
		fail(w, err)
		return
	}
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]string{
		"url": scheme + "://" + r.Host + "/temp/" + token, "expires": l.Expiry.Format("02.01.2006 15:04")})
}

// tempLink: еднократният линк се изразходва чак при натискане на бутона (POST),
// за да не го "изяде" preview робот на чат приложение.
func (a *App) tempLink(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	l, ok, err := a.links.get(token, false)
	if ok && l.OneTime && r.Method != http.MethodPost {
		render(w, "once.html", map[string]any{"T": texts[a.lang], "Lang": a.lang, "File": path.Base(l.Path)})
		return
	}
	var full string
	if ok {
		full, err = a.resolve(l.Path)
	}
	if ok && err == nil && l.OneTime {
		_, ok, err = a.links.get(token, true)
		r.Header.Del("Range")
		r.Header.Del("If-Modified-Since")
		r.Method = http.MethodGet
	}
	if !ok || err != nil {
		http.Error(w, "Link expired or invalid", http.StatusGone)
		return
	}
	serveFile(w, r, full, l.OneTime)
}
