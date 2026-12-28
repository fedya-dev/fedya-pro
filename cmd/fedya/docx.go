// Опростен преглед на DOCX само със стандартната библиотека: заглавия, абзаци,
// удебелен и курсивен текст, списъци, таблици и вградени снимки.
package main

import (
	"archive/zip"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"html"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
)

const (
	maxDocxXML    = 20 << 20 // разархивиран XML
	maxDocxImages = 20 << 20 // общо за снимките в един документ
)

var errTooBig = errors.New("документът е твърде голям за преглед")

func readPart(files map[string]*zip.File, name string, limit int64) ([]byte, error) {
	f, ok := files[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	rc, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errTooBig
	}
	return data, err
}

func attr(e xml.StartElement, name string) string {
	for _, a := range e.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

// xmlElements извиква fn за всеки отварящ таг.
func xmlElements(data []byte, fn func(xml.StartElement)) {
	d := xml.NewDecoder(strings.NewReader(string(data)))
	for {
		t, err := d.Token()
		if err != nil {
			return
		}
		if e, ok := t.(xml.StartElement); ok {
			fn(e)
		}
	}
}

// Нивото -1 означава стил на списък.
// headingLevels свързва styleId с ниво на заглавие. Името на стила ("heading 1")
// не зависи от езика на Word, за разлика от styleId.
func headingLevels(styles []byte) map[string]int {
	levels, id := map[string]int{}, ""
	xmlElements(styles, func(e xml.StartElement) {
		switch e.Name.Local {
		case "style":
			id = attr(e, "styleId")
		case "numPr":
			if levels[id] == 0 {
				levels[id] = -1
			}
		case "name":
			name := strings.ToLower(attr(e, "val"))
			if name == "title" {
				levels[id] = 1
			} else if n, err := strconv.Atoi(strings.TrimPrefix(name, "heading ")); err == nil && n > 0 {
				levels[id] = min(n, 6)
			}
		}
	})
	return levels
}

type paragraph struct {
	text    strings.Builder
	level   int
	list    bool
	bold    bool
	italic  bool
	inProps bool
}

func docxToHTML(zr *zip.Reader) (string, error) {
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	doc, err := readPart(files, "word/document.xml", maxDocxXML)
	if err != nil {
		return "", err
	}
	styles, _ := readPart(files, "word/styles.xml", maxDocxXML)
	levels := headingLevels(styles)

	targets := map[string]string{} // r:id -> път в архива
	rels, _ := readPart(files, "word/_rels/document.xml.rels", maxDocxXML)
	xmlElements(rels, func(e xml.StartElement) {
		if e.Name.Local == "Relationship" && attr(e, "TargetMode") != "External" {
			t := attr(e, "Target")
			if !strings.HasPrefix(t, "/") {
				t = "word/" + t
			}
			targets[attr(e, "Id")] = strings.TrimPrefix(path.Clean(t), "/")
		}
	})

	var out strings.Builder
	var stack []*paragraph // текстови полета влагат абзац в абзац
	imageBytes, inText := 0, false

	image := func(id string) string {
		name := targets[id]
		mime := mediaTypes[strings.ToLower(path.Ext(name))]
		if !strings.HasPrefix(mime, "image/") {
			return "<i>[неподдържано изображение]</i>"
		}
		data, err := readPart(files, name, int64(maxDocxImages-imageBytes))
		if err != nil {
			return "<i>[изображението не е показано]</i>"
		}
		imageBytes += len(data)
		return `<img alt="" src="data:` + mime + `;base64,` + base64.StdEncoding.EncodeToString(data) + `">`
	}

	d := xml.NewDecoder(strings.NewReader(string(doc)))
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		var p *paragraph
		if len(stack) > 0 {
			p = stack[len(stack)-1]
		}
		switch t := token.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "Fallback": // дубликат на съдържанието за стари версии
				if err := d.Skip(); err != nil {
					return "", err
				}
			case "p":
				stack = append(stack, &paragraph{})
			case "tbl":
				out.WriteString("<table>")
			case "tr":
				out.WriteString("<tr>")
			case "tc":
				out.WriteString("<td>")
			case "blip":
				if p != nil {
					p.text.WriteString(image(attr(t, "embed")))
				}
			}
			if p == nil {
				continue
			}
			on := attr(t, "val") != "0" && attr(t, "val") != "false" && attr(t, "val") != "none"
			switch t.Name.Local {
			case "pPr":
				p.inProps = true
			case "pStyle":
				p.level = levels[attr(t, "val")]
				p.list = p.list || p.level < 0
			case "numPr":
				p.list = true
			case "r":
				p.bold, p.italic = false, false
			case "b":
				p.bold = on && !p.inProps
			case "i":
				p.italic = on && !p.inProps
			case "t":
				inText = true
			case "tab":
				if !p.inProps {
					p.text.WriteString(" &emsp;")
				}
			case "br", "cr":
				p.text.WriteString("<br>")
			}
		case xml.CharData:
			if inText && p != nil {
				s := html.EscapeString(string(t))
				if p.italic {
					s = "<i>" + s + "</i>"
				}
				if p.bold {
					s = "<b>" + s + "</b>"
				}
				p.text.WriteString(s)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "pPr":
				if p != nil {
					p.inProps = false
				}
			case "tbl":
				out.WriteString("</table>")
			case "tr":
				out.WriteString("</tr>")
			case "tc":
				out.WriteString("</td>")
			case "p":
				if p == nil {
					continue
				}
				stack = stack[:len(stack)-1]
				tag, class := "p", ""
				if p.level > 0 {
					tag = "h" + strconv.Itoa(p.level)
				} else if p.list {
					class = ` class="li"`
				}
				out.WriteString("<" + tag + class + ">" + p.text.String() + "</" + tag + ">\n")
			}
		}
		if out.Len() > 2*maxDocxImages {
			return "", errTooBig
		}
	}
	return out.String(), nil
}

func (a *App) docx(w http.ResponseWriter, r *http.Request) {
	full, err := a.resolve(r.PathValue("path"))
	if err != nil {
		fail(w, err)
		return
	}
	zr, err := zip.OpenReader(full)
	if err != nil {
		http.Error(w, "Файлът не е валиден DOCX", http.StatusUnsupportedMediaType)
		return
	}
	defer zr.Close()
	body, err := docxToHTML(&zr.Reader)
	if err != nil {
		http.Error(w, "Прегледът не е възможен. Свали файла.", http.StatusUnsupportedMediaType)
		return
	}
	w.Header().Set("Content-Security-Policy",
		"default-src 'none'; style-src 'self'; img-src data:; frame-ancestors 'self'")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, `<!DOCTYPE html><html><head><meta charset="UTF-8">`+
		`<meta name="viewport" content="width=device-width,initial-scale=1">`+
		`<link rel="stylesheet" href="/-/static/style.css"></head><body class="doc">`+body+`</body></html>`)
}
