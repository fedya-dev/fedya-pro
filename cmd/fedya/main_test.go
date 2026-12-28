package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestServer(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "files")
	a, err := newApp(root, filepath.Join(base, "state"))
	if err != nil {
		t.Fatal(err)
	}
	a.pass = "secret"
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	write := func(p, data string) {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(base, "outside.txt"), "TOPSECRET")
	write(root+"/docs/Отчет #1?.txt", "Здравей СВЯТ")
	write(root+"/page.html", "<script>alert(1)</script>")
	write(root+"/a.pdf", "%PDF-1.4")
	var img bytes.Buffer
	_ = png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 400, 100)))
	write(root+"/pic.png", img.String())
	if err := os.Symlink(base, root+"/escape"); err != nil {
		t.Fatal(err)
	}

	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	do := func(method, p string, body io.Reader, ctype string, auth bool, hdr ...string) (*http.Response, string) {
		req, err := http.NewRequest(method, srv.URL+p, body)
		if err != nil {
			t.Fatal(err)
		}
		if ctype != "" {
			req.Header.Set("Content-Type", ctype)
		}
		if auth {
			req.SetBasicAuth("admin", "secret")
		}
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res, string(b)
	}
	get := func(p string) (*http.Response, string) { return do("GET", p, nil, "", true) }
	form := func(p string, v url.Values, hdr ...string) (*http.Response, string) {
		return do("POST", p, strings.NewReader(v.Encode()), "application/x-www-form-urlencoded", true, hdr...)
	}
	want := func(name string, ok bool) {
		t.Helper()
		if !ok {
			t.Error(name)
		}
	}

	res, _ := do("GET", "/", nil, "", false)
	want("auth required", res.StatusCode == 401)
	res, body := do("GET", "/health", nil, "", false)
	want("health", res.StatusCode == 200 && body == "OK")
	res, body = get("/")
	want("listing", res.StatusCode == 200 && strings.Contains(body, "a.pdf") && strings.Contains(body, "</html>"))

	for _, p := range []string{"/escape/outside.txt", "/..%2foutside.txt", "/-/zip/escape", "/-/search?q=out&dir=escape"} {
		res, body = get(p)
		want("escape "+p, res.StatusCode >= 400 && !strings.Contains(body, "TOPSECRET"))
	}
	res, body = get("/-/search?q=topsecret&content=1")
	want("search stays inside", !strings.Contains(body, "outside.txt"))

	res, body = get("/-/search?q=" + url.QueryEscape("отчет"))
	want("search name", strings.Contains(body, "Отчет #1?.txt"))
	res, body = get("/-/search?q=" + url.QueryEscape("свят") + "&content=1")
	want("search content", strings.Contains(body, "Отчет #1?.txt"))
	res, body = get("/docs/" + url.PathEscape("Отчет #1?.txt"))
	want("special name", res.StatusCode == 200 && body == "Здравей СВЯТ")

	res, _ = get("/page.html")
	want("html not executed", strings.HasPrefix(res.Header.Get("Content-Type"), "text/plain"))
	res, _ = get("/a.pdf")
	want("pdf inline", res.Header.Get("Content-Type") == "application/pdf" && strings.HasPrefix(res.Header.Get("Content-Disposition"), "inline"))
	res, _ = get("/-/thumb/pic.png")
	want("thumb", res.StatusCode == 200 && res.Header.Get("Content-Type") == "image/jpeg")

	upload := func(p, name, data string, hdr ...string) *http.Response {
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		f, _ := mw.CreateFormFile("f", name)
		_, _ = f.Write([]byte(data))
		mw.Close()
		res, _ := do("POST", p, &b, mw.FormDataContentType(), true, hdr...)
		return res
	}
	want("upload", upload("/", "u.txt", "one").StatusCode == 303)
	upload("/", "u.txt", "two")
	one, _ := os.ReadFile(root + "/u.txt")
	two, _ := os.ReadFile(root + "/u (1).txt")
	want("no overwrite", string(one) == "one" && string(two) == "two")
	want("csrf upload", upload("/", "x.txt", "x", "Sec-Fetch-Site", "cross-site").StatusCode == 403)
	a.maxUpload = 1024
	want("too big", upload("/", "big.bin", strings.Repeat("x", 4096)).StatusCode == 413)
	a.maxUpload = 1 << 20
	left, _ := filepath.Glob(root + "/.upload-*")
	_, bigErr := os.Stat(root + "/big.bin")
	want("no leftovers", len(left) == 0 && os.IsNotExist(bigErr))

	res, body = get("/-/zip/")
	zr, err := zip.NewReader(strings.NewReader(body), int64(len(body)))
	want("zip valid", err == nil)
	if err == nil {
		for _, f := range zr.File {
			want("zip no symlink", !strings.HasPrefix(f.Name, "escape"))
		}
	}

	mk := func(kind, p string) string {
		res, body := form("/-/link", url.Values{"path": {p}, "e": {kind}})
		var out map[string]string
		if res.StatusCode != 200 || json.Unmarshal([]byte(body), &out) != nil {
			t.Fatal("link", res.StatusCode, body)
		}
		return strings.TrimPrefix(out["url"], srv.URL)
	}
	once := mk("once", "u.txt")
	res, body = do("GET", once, nil, "", false)
	want("once page", res.StatusCode == 200 && strings.Contains(body, "<form"))
	res, body = do("POST", once, nil, "", false, "Range", "bytes=0-0")
	want("once download", res.StatusCode == 200 && body == "one")
	res, _ = do("POST", once, nil, "", false)
	want("once used", res.StatusCode == 410)

	hour := mk("1h", "u.txt")
	res, body = do("GET", hour, nil, "", false)
	want("1h link", res.StatusCode == 200 && body == "one")
	res, _ = form("/-/rename", url.Values{"path": {"u.txt"}, "name": {"v.txt"}, "back": {"//evil.example"}})
	want("rename, no open redirect", res.StatusCode == 303 && res.Header.Get("Location") == "/")
	res, _ = do("GET", hour, nil, "", false)
	want("link dropped after rename", res.StatusCode == 410)
	res, _ = form("/-/rename", url.Values{"path": {"v.txt"}, "name": {"a.pdf"}})
	want("rename no overwrite", res.StatusCode == 409)
	res, _ = form("/-/delete", url.Values{"path": {""}})
	want("root protected", res.StatusCode == 403)
	form("/-/delete", url.Values{"path": {"escape"}})
	_, outErr := os.Stat(base + "/outside.txt")
	_, escErr := os.Lstat(root + "/escape")
	want("delete symlink only", outErr == nil && os.IsNotExist(escErr))
	res, _ = form("/-/mkdir", url.Values{"dir": {""}, "name": {"temp"}})
	want("reserved name", res.StatusCode == 400)
}
