package main

import (
	"bytes"
	"context"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const (
	maxResults     = 500
	maxContentSize = 2 << 20
)

// contains търси в текстов файл; binary файловете (с нулев байт) се пропускат.
func contains(file, needle string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxContentSize+1))
	if err != nil || len(data) > maxContentSize || bytes.IndexByte(data, 0) >= 0 {
		return false
	}
	return strings.Contains(strings.ToLower(string(data)), needle)
}

func (a *App) search(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rel := clean(q.Get("dir"))
	query := strings.TrimSpace(q.Get("q"))
	p := a.page(rel)
	if query == "" || len(query) > 200 {
		http.Redirect(w, r, p.Back, http.StatusSeeOther)
		return
	}
	dir, err := a.resolve(rel)
	if err != nil {
		fail(w, err)
		return
	}
	p.Search, p.Query, p.Content = true, query, q.Get("content") == "1"
	p.Back = "/-/search?" + r.URL.RawQuery
	needle := strings.ToLower(query)

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	_ = filepath.WalkDir(dir, func(full string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil || len(p.Items) >= maxResults {
			p.Truncated = true
			return fs.SkipAll
		}
		if err != nil || full == dir || strings.HasPrefix(d.Name(), tmpPrefix) {
			return nil
		}
		match := strings.Contains(strings.ToLower(d.Name()), needle)
		if !match && p.Content && d.Type().IsRegular() {
			match = contains(full, needle)
		}
		if !match {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		sub, err := filepath.Rel(dir, full)
		if err != nil {
			return nil
		}
		it := newItem(path.Join(rel, filepath.ToSlash(sub)), info)
		it.Where = "/" + clean(path.Dir(it.Rel))
		p.Items = append(p.Items, it)
		return nil
	})
	render(w, "page.html", p)
}
