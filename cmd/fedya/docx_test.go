package main

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestDocx(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range map[string]string{
		"word/styles.xml": `<w:styles xmlns:w="w"><w:style w:styleId="1"><w:name w:val="heading 1"/></w:style></w:styles>`,
		"word/document.xml": `<w:document xmlns:w="w"><w:body>
<w:p><w:pPr><w:pStyle w:val="1"/></w:pPr><w:r><w:t>Заглавие</w:t></w:r></w:p>
<w:p><w:pPr><w:rPr><w:b/></w:rPr></w:pPr><w:r><w:t>обикновен &lt;script&gt;</w:t></w:r><w:r><w:rPr><w:b/></w:rPr><w:t>важно</w:t></w:r></w:p>
<w:tbl><w:tr><w:tc><w:p><w:r><w:t>клетка</w:t></w:r></w:p></w:tc></w:tr></w:tbl></w:body></w:document>`,
	} {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(data))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	got, err := docxToHTML(zr)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<h1>Заглавие</h1>", "<p>обикновен &lt;script&gt;<b>важно</b></p>", "<table><tr><td><p>клетка</p>"} {
		if !strings.Contains(got, want) {
			t.Errorf("липсва %q в %s", want, got)
		}
	}
}
