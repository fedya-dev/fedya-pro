package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"io"
	"io/fs"
	"log"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

const tmpPrefix = ".upload-" // незавършени качвания; не се показват

var errOutside = errors.New("пътят е извън споделената директория")

func mustSub(f fs.FS, dir string) fs.FS {
	s, err := fs.Sub(f, dir)
	if err != nil {
		panic(err)
	}
	return s
}

func (a *App) inside(p string) bool {
	rel, err := filepath.Rel(a.root, p)
	return err == nil && filepath.IsLocal(rel)
}

// clean връща относителен път без ".." ("" означава корена).
func clean(p string) string { return strings.TrimPrefix(path.Clean("/"+p), "/") }

// resolve следва symlink-овете и отказва всичко, което сочи навън.
func (a *App) resolve(rel string) (string, error) {
	real, err := filepath.EvalSymlinks(filepath.Join(a.root, filepath.FromSlash(clean(rel))))
	if err != nil {
		return "", err
	}
	if !a.inside(real) {
		return "", errOutside
	}
	return real, nil
}

// entry е за триене и преименуване: проверява родителя, без да следва самия елемент.
func (a *App) entry(rel string) (string, error) {
	rel = clean(rel)
	if rel == "" {
		return "", errOutside
	}
	dir, err := a.resolve(path.Dir(rel))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, path.Base(rel)), nil
}

func fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errOutside), errors.Is(err, fs.ErrPermission):
		http.Error(w, "Forbidden", http.StatusForbidden)
	case errors.Is(err, fs.ErrNotExist):
		http.Error(w, "Not found", http.StatusNotFound)
	default:
		log.Print(err)
		http.Error(w, "Server error", http.StatusInternalServerError)
	}
}

func validName(n string) bool {
	return n != "" && n != "." && n != ".." && len(n) <= 255 &&
		!strings.ContainsAny(n, "/\\\x00") && !strings.HasPrefix(n, tmpPrefix)
}

func reserved(dir, name string) bool {
	return dir == "" && (name == "-" || name == "temp" || name == "health")
}

func kindOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		return "image"
	case ".pdf":
		return "pdf"
	case ".docx":
		return "docx"
	case ".mp4", ".webm":
		return "video"
	case ".mp3", ".ogg", ".wav", ".m4a", ".flac":
		return "audio"
	case ".txt", ".md", ".log", ".csv", ".json", ".yaml", ".yml", ".toml", ".ini", ".conf", ".cfg",
		".sh", ".go", ".py", ".js", ".ts", ".css", ".html", ".xml", ".svg", ".sql", ".rsc", ".service":
		return "text"
	}
	return "other"
}

var mediaTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp",
	".pdf": "application/pdf", ".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg",
	".ogg": "audio/ogg", ".wav": "audio/wav", ".m4a": "audio/mp4", ".flac": "audio/flac",
}

// serveFile: само безопасни типове се отварят в браузъра. HTML и SVG се подават
// като обикновен текст, за да не изпълнят скрипт от името на сървъра.
func serveFile(w http.ResponseWriter, r *http.Request, full string, download bool) {
	f, err := os.Open(full)
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	disposition := "inline"
	ctype := mediaTypes[strings.ToLower(filepath.Ext(full))]
	if ctype == "" {
		if kindOf(full) == "text" {
			ctype = "text/plain; charset=utf-8"
		} else {
			ctype, disposition = "application/octet-stream", "attachment"
		}
	}
	if download {
		disposition = "attachment"
	}
	if ctype == "application/pdf" {
		// вграденият PDF визуализатор на браузъра не работи с object-src 'none'
		w.Header().Set("Content-Security-Policy", "frame-ancestors 'self'")
	}
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": info.Name()}))
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

type Item struct {
	Name, Rel, URL, Thumb, Kind, Size, Date, Where string
	Dir                                            bool
	Bytes, Unix                                    int64
}

type Crumb struct{ Name, URL string }

type Page struct {
	Name, Lang, Path, Up, Zip, Back, Query string
	T                                      map[string]string
	Crumbs                                 []Crumb
	Items                                  []Item
	Files, Dirs, Images                    int
	Content, Search, Truncated             bool
}

func link(prefix, rel string) string {
	return (&url.URL{Path: prefix + rel}).EscapedPath()
}

func humanSize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v, units, i := float64(n)/1024, []string{"KB", "MB", "GB", "TB"}, 0
	for v >= 1024 && i < len(units)-1 {
		v, i = v/1024, i+1
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}

func newItem(rel string, info fs.FileInfo) Item {
	it := Item{Name: path.Base(rel), Rel: rel, Dir: info.IsDir(), Date: info.ModTime().Format("02.01.2006 15:04"), Unix: info.ModTime().Unix()}
	if it.Dir {
		it.Kind, it.URL = "dir", link("/", rel+"/")
		return it
	}
	it.Kind, it.URL, it.Size, it.Bytes = kindOf(rel), link("/", rel), humanSize(info.Size()), info.Size()
	if it.Kind == "image" {
		it.Thumb = link("/-/thumb/", rel)
	}
	return it
}

func (a *App) page(rel string) Page {
	p := Page{Name: a.name, Lang: a.lang, Path: rel, T: texts[a.lang], Zip: link("/-/zip/", rel), Back: "/"}
	if rel != "" {
		p.Back = link("/", rel+"/")
		p.Up = "/"
		if d := path.Dir(rel); d != "." {
			p.Up = link("/", d+"/")
		}
		parts := strings.Split(rel, "/")
		for i, name := range parts {
			p.Crumbs = append(p.Crumbs, Crumb{name, link("/", strings.Join(parts[:i+1], "/")+"/")})
		}
	}
	return p
}

func render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if err := pages.ExecuteTemplate(w, name, data); err != nil {
		log.Print(err)
	}
}

func (a *App) browse(w http.ResponseWriter, r *http.Request) {
	rel := clean(r.PathValue("path"))
	full, err := a.resolve(rel)
	if err != nil {
		fail(w, err)
		return
	}
	info, err := os.Stat(full)
	if err != nil {
		fail(w, err)
		return
	}
	if !info.IsDir() {
		serveFile(w, r, full, r.URL.Query().Has("dl"))
		return
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		fail(w, err)
		return
	}
	p := a.page(rel)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), tmpPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		it := newItem(path.Join(rel, e.Name()), info)
		switch {
		case it.Dir:
			p.Dirs++
		case it.Kind == "image":
			p.Images++
			p.Files++
		default:
			p.Files++
		}
		p.Items = append(p.Items, it)
	}
	sort.Slice(p.Items, func(i, j int) bool {
		if p.Items[i].Dir != p.Items[j].Dir {
			return p.Items[i].Dir
		}
		return strings.ToLower(p.Items[i].Name) < strings.ToLower(p.Items[j].Name)
	})
	render(w, "page.html", p)
}

// freeName не презаписва съществуващ файл: "a.txt" става "a (1).txt".
func freeName(dir, name string) string {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	full := filepath.Join(dir, name)
	for i := 1; i < 10000; i++ {
		if _, err := os.Lstat(full); errors.Is(err, fs.ErrNotExist) {
			break
		}
		full = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", base, i, ext))
	}
	return full
}

func saveUpload(dir, name string, src io.Reader) error {
	tmp, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, src)
	if err2 := tmp.Chmod(0o640); err == nil {
		err = err2
	}
	if err2 := tmp.Close(); err == nil {
		err = err2
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), freeName(dir, name))
}

// upload чете потока директно към диска, без да държи файла в паметта.
func (a *App) upload(w http.ResponseWriter, r *http.Request) {
	rel := clean(r.PathValue("path"))
	dir, err := a.resolve(rel)
	if err != nil {
		fail(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, a.maxUpload)
	mr, err := r.MultipartReader()
	if err != nil {
		http.Error(w, "Bad request", http.StatusBadRequest)
		return
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err == nil {
			name := part.FileName()
			if part.FormName() != "f" || !validName(name) || reserved(rel, name) {
				continue
			}
			err = saveUpload(dir, name, part)
		}
		if err != nil {
			var tooBig *http.MaxBytesError
			if errors.As(err, &tooBig) {
				http.Error(w, "Upload too large", http.StatusRequestEntityTooLarge)
				return
			}
			fail(w, err)
			return
		}
	}
	http.Redirect(w, r, a.page(rel).Back, http.StatusSeeOther)
}

// back приема само локален път, за да няма open redirect.
func back(w http.ResponseWriter, r *http.Request) {
	to := r.PostFormValue("back")
	if !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.Contains(to, "\\") {
		to = "/"
	}
	http.Redirect(w, r, to, http.StatusSeeOther)
}

func (a *App) mkdir(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	rel, name := clean(r.PostFormValue("dir")), strings.TrimSpace(r.PostFormValue("name"))
	if !validName(name) || reserved(rel, name) {
		http.Error(w, "Invalid name", http.StatusBadRequest)
		return
	}
	dir, err := a.resolve(rel)
	if err == nil {
		err = os.Mkdir(filepath.Join(dir, name), 0o750)
	}
	if errors.Is(err, fs.ErrExist) {
		http.Error(w, "Already exists", http.StatusConflict)
		return
	}
	if err != nil {
		fail(w, err)
		return
	}
	back(w, r)
}

func (a *App) rename(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	rel, name := clean(r.PostFormValue("path")), strings.TrimSpace(r.PostFormValue("name"))
	dir := clean(path.Dir(rel))
	if !validName(name) || reserved(dir, name) {
		http.Error(w, "Invalid name", http.StatusBadRequest)
		return
	}
	old, err := a.entry(rel)
	if err != nil {
		fail(w, err)
		return
	}
	target := filepath.Join(filepath.Dir(old), name)
	if _, err := os.Lstat(target); err == nil {
		http.Error(w, "Already exists", http.StatusConflict)
		return
	}
	if err := os.Rename(old, target); err != nil {
		fail(w, err)
		return
	}
	a.links.forget(rel)
	back(w, r)
}

func (a *App) remove(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	rel := clean(r.PostFormValue("path"))
	full, err := a.entry(rel)
	if err == nil {
		err = os.RemoveAll(full)
	}
	if err != nil {
		fail(w, err)
		return
	}
	a.links.forget(rel)
	back(w, r)
}

func (a *App) zip(w http.ResponseWriter, r *http.Request) {
	dir, err := a.resolve(r.PathValue("path"))
	if err != nil {
		fail(w, err)
		return
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		http.Error(w, "Not a directory", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition",
		mime.FormatMediaType("attachment", map[string]string{"filename": filepath.Base(dir) + ".zip"}))
	zw := zip.NewWriter(w)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		// symlink-ове и специални файлове се пропускат
		if err != nil || !d.Type().IsRegular() || strings.HasPrefix(d.Name(), tmpPrefix) {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		out, err := zw.Create(filepath.ToSlash(rel))
		if err != nil {
			return err
		}
		_, err = io.Copy(out, f)
		return err
	})
	if err == nil {
		err = zw.Close()
	}
	if err != nil {
		log.Printf("zip: %v", err)
		panic(http.ErrAbortHandler) // клиентът вижда прекъсване, а не "цял" повреден архив
	}
}

func (a *App) thumb(w http.ResponseWriter, r *http.Request) {
	full, err := a.resolve(r.PathValue("path"))
	if err != nil {
		fail(w, err)
		return
	}
	if strings.EqualFold(filepath.Ext(full), ".webp") { // няма WebP decoder в stdlib
		serveFile(w, r, full, false)
		return
	}
	a.thumbs <- struct{}{}
	defer func() { <-a.thumbs }()

	f, err := os.Open(full)
	if err != nil {
		fail(w, err)
		return
	}
	defer f.Close()
	// Защита от "decompression bomb": малък файл с огромни размери
	cfg, _, err := image.DecodeConfig(f)
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > 40_000_000/cfg.Height {
		http.Error(w, "Unsupported image", http.StatusUnsupportedMediaType)
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		fail(w, err)
		return
	}
	img, _, err := image.Decode(f)
	if err != nil {
		http.Error(w, "Unsupported image", http.StatusUnsupportedMediaType)
		return
	}
	b := img.Bounds()
	nw, nh := 160, 120
	if b.Dx()*nh > b.Dy()*nw {
		nh = max(1, b.Dy()*nw/b.Dx())
	} else {
		nw = max(1, b.Dx()*nh/b.Dy())
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := range nh {
		for x := range nw {
			dst.Set(x, y, img.At(b.Min.X+x*b.Dx()/nw, b.Min.Y+y*b.Dy()/nh))
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	_ = jpeg.Encode(w, dst, &jpeg.Options{Quality: 82})
}
