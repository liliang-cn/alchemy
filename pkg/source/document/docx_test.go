package document

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

func buildZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("zip write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestReadDOCXHeadingsParagraphsAndTables(t *testing.T) {
	docXML := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p>
      <w:pPr><w:pStyle w:val="Title"/></w:pPr>
      <w:r><w:t>Architecture Overview</w:t></w:r>
    </w:p>
    <w:p>
      <w:pPr><w:pStyle w:val="CustomH2"/></w:pPr>
      <w:r><w:t>Services</w:t></w:r>
    </w:p>
    <w:p>
      <w:r><w:t>Alice leads </w:t></w:r>
      <w:r><w:t>Ravel</w:t></w:r>
      <w:r><w:br/><w:t>based in Berlin.</w:t></w:r>
    </w:p>
    <w:tbl>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Service</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Owner</w:t></w:r></w:p></w:tc>
      </w:tr>
      <w:tr>
        <w:tc><w:p><w:r><w:t>Ravel</w:t></w:r></w:p></w:tc>
        <w:tc><w:p><w:r><w:t>Alice</w:t></w:r></w:p></w:tc>
      </w:tr>
    </w:tbl>
  </w:body>
</w:document>`

	stylesXML := `<?xml version="1.0" encoding="UTF-8"?>
<w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:style w:type="paragraph" w:styleId="CustomH2">
    <w:name w:val="heading 2"/>
  </w:style>
</w:styles>`

	data := buildZip(t, map[string][]byte{
		"word/document.xml": []byte(docXML),
		"word/styles.xml":   []byte(stylesXML),
	})

	// Content-first detection: even with a .txt extension, DOCX bytes are parsed as DOCX.
	res, err := Read(context.Background(), "spec.txt", bytes.NewReader(data), nil)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(res.Unread) != 0 {
		t.Fatalf("unexpected unread: %+v", res.Unread)
	}
	want := "# Architecture Overview\n\n## Services\n\nAlice leads Ravel\nbased in Berlin.\n\nService | Owner\nRavel | Alice"
	if res.Text != want {
		t.Fatalf("Text =\n%q\nwant\n%q", res.Text, want)
	}
}

func TestReadDOCXImageOnlyReportsUnreadWithoutOCRAndUsesOCRWhenSupplied(t *testing.T) {
	emptyDoc := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body><w:p/></w:body>
</w:document>`

	data := buildZip(t, map[string][]byte{
		"word/document.xml":   []byte(emptyDoc),
		"word/media/img1.png": []byte("\x89PNG\r\n\x1a\nfake"),
	})

	res, err := Read(context.Background(), "scan.docx", bytes.NewReader(data), nil)
	if err != nil {
		t.Fatalf("Read without OCR: %v", err)
	}
	if res.Text != "" {
		t.Fatalf("want empty text without OCR, got %q", res.Text)
	}
	if len(res.Unread) != 1 || res.Unread[0].Locator != "word/media/img1.png" {
		t.Fatalf("unread = %+v, want word/media/img1.png", res.Unread)
	}

	ocr := &docxStubOCR{name: "vision-1", out: "Scanned clause 1"}
	res, err = Read(context.Background(), "scan.docx", bytes.NewReader(data), ocr)
	if err != nil {
		t.Fatalf("Read with OCR: %v", err)
	}
	if res.Text != "Scanned clause 1" {
		t.Fatalf("Text = %q, want Scanned clause 1", res.Text)
	}
	if len(res.Unread) != 0 {
		t.Fatalf("unexpected unread: %+v", res.Unread)
	}
	if len(res.ModelCalls) != 1 || res.ModelCalls[0].Model != "vision-1" || res.ModelCalls[0].Calls != 1 {
		t.Fatalf("ModelCalls = %+v", res.ModelCalls)
	}
}

func TestReadDOCXMixedMedia(t *testing.T) {
	docXML := `<?xml version="1.0" encoding="UTF-8"?>
<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main">
  <w:body>
    <w:p><w:r><w:t>System Architecture</w:t></w:r></w:p>
  </w:body>
</w:document>`

	data := buildZip(t, map[string][]byte{
		"word/document.xml":      []byte(docXML),
		"word/media/diagram.png": []byte("\x89PNG\r\n\x1a\nfake"),
	})

	t.Run("default ignores embedded media when text is present", func(t *testing.T) {
		ocr := &docxStubOCR{name: "vision-1", out: "Diagram Box A"}
		res, err := Read(context.Background(), "spec.docx", bytes.NewReader(data), ocr)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if res.Text != "System Architecture" {
			t.Fatalf("Text = %q, want System Architecture", res.Text)
		}
		if len(res.ModelCalls) != 0 || len(res.Unread) != 0 {
			t.Fatalf("unexpected ModelCalls=%+v Unread=%+v", res.ModelCalls, res.Unread)
		}
	})

	t.Run("OCRMixedMedia with OCR appends image text", func(t *testing.T) {
		ocr := &docxStubOCR{name: "vision-1", out: "Diagram Box A"}
		res, err := ReadWithOptions(context.Background(), "spec.docx", bytes.NewReader(data), Options{
			OCR:           ocr,
			OCRMixedMedia: true,
		})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		want := "System Architecture\n\nDiagram Box A"
		if res.Text != want {
			t.Fatalf("Text = %q, want %q", res.Text, want)
		}
		if len(res.ModelCalls) != 1 || res.ModelCalls[0].Model != "vision-1" || res.ModelCalls[0].Calls != 1 {
			t.Fatalf("ModelCalls = %+v", res.ModelCalls)
		}
		if len(res.Unread) != 0 {
			t.Fatalf("unexpected Unread: %+v", res.Unread)
		}
	})

	t.Run("OCRMixedMedia without OCR reports embedded image unread", func(t *testing.T) {
		res, err := ReadWithOptions(context.Background(), "spec.docx", bytes.NewReader(data), Options{
			OCRMixedMedia: true,
		})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		if res.Text != "System Architecture" {
			t.Fatalf("Text = %q, want System Architecture", res.Text)
		}
		if len(res.Unread) != 1 || res.Unread[0].Locator != "word/media/diagram.png" {
			t.Fatalf("Unread = %+v, want word/media/diagram.png", res.Unread)
		}
	})
}

func TestReadDOCXRefusesNonDOCXZip(t *testing.T) {
	data := buildZip(t, map[string][]byte{"notes.txt": []byte("hello")})
	_, err := Read(context.Background(), "archive.zip", bytes.NewReader(data), nil)
	if !errors.Is(err, ErrNotText) {
		t.Fatalf("err = %v, want ErrNotText", err)
	}
	if !strings.Contains(err.Error(), "archive.zip") {
		t.Fatalf("error %q does not name source", err)
	}
}

type docxStubOCR struct {
	name string
	out  string
}

func (f *docxStubOCR) Name() string { return f.name }
func (f *docxStubOCR) Recognize(context.Context, []byte, string) (string, error) {
	return f.out, nil
}
