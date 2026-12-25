package document

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestReadPPTXSlidesOrderTitlesParagraphsAndTables(t *testing.T) {
	presXML := `<?xml version="1.0" encoding="UTF-8"?>
<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"/>`

	slide1 := `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
       xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:nvSpPr><p:nvPr><p:ph type="ctrTitle"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>Factory Roadmap</a:t></a:r></a:p></p:txBody>
    </p:sp>
    <p:sp>
      <p:nvSpPr><p:nvPr><p:ph type="subTitle"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>Q4 Plan</a:t></a:r></a:p></p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
</p:sld>`

	slide2 := `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
       xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:nvSpPr><p:nvPr><p:ph type="title"/></p:nvPr></p:nvSpPr>
      <p:txBody><a:p><a:r><a:t>Components</a:t></a:r></a:p></p:txBody>
    </p:sp>
    <p:graphicFrame>
      <a:graphic><a:graphicData>
        <a:tbl>
          <a:tr>
            <a:tc><a:txBody><a:p><a:r><a:t>Part</a:t></a:r></a:p></a:txBody></a:tc>
            <a:tc><a:txBody><a:p><a:r><a:t>Qty</a:t></a:r></a:p></a:txBody></a:tc>
          </a:tr>
          <a:tr>
            <a:tc><a:txBody><a:p><a:r><a:t>Motor</a:t></a:r></a:p></a:txBody></a:tc>
            <a:tc><a:txBody><a:p><a:r><a:t>4</a:t></a:r></a:p></a:txBody></a:tc>
          </a:tr>
        </a:tbl>
      </a:graphicData></a:graphic>
    </p:graphicFrame>
  </p:spTree></p:cSld>
</p:sld>`

	// Slide 10 verifies numeric ordering (1, 2, 10) rather than lexical (1, 10, 2).
	slide10 := `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
       xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp>
      <p:txBody><a:p><a:r><a:t>Appendix notes</a:t></a:r></a:p></p:txBody>
    </p:sp>
  </p:spTree></p:cSld>
</p:sld>`

	data := buildZip(t, map[string][]byte{
		"ppt/presentation.xml":   []byte(presXML),
		"ppt/slides/slide10.xml": []byte(slide10),
		"ppt/slides/slide2.xml":  []byte(slide2),
		"ppt/slides/slide1.xml":  []byte(slide1),
	})

	// Content-first detection: even named .txt, PPTX ZIP bytes parse as PPTX.
	res, err := Read(context.Background(), "deck.txt", bytes.NewReader(data), nil)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(res.Unread) != 0 {
		t.Fatalf("unexpected Unread: %+v", res.Unread)
	}
	if len(res.Pages) != 3 {
		t.Fatalf("Pages = %d, want 3: %+v", len(res.Pages), res.Pages)
	}

	wantLocs := []string{"slide 1", "slide 2", "slide 10"}
	for i, wantLoc := range wantLocs {
		p := res.Pages[i]
		if p.Locator != wantLoc {
			t.Errorf("Pages[%d].Locator = %q, want %q", i, p.Locator, wantLoc)
		}
		if res.Text[p.Start:p.End] != p.Text {
			t.Errorf("Pages[%d] offset slice %q != Text %q", i, res.Text[p.Start:p.End], p.Text)
		}
	}

	if res.Pages[0].Text != "# Factory Roadmap\n\n## Q4 Plan" {
		t.Errorf("slide 1 text = %q", res.Pages[0].Text)
	}
	wantSlide2 := "# Components\n\n| Part | Qty |\n| --- | --- |\n| Motor | 4 |"
	if res.Pages[1].Text != wantSlide2 {
		t.Errorf("slide 2 text =\n%q\nwant\n%q", res.Pages[1].Text, wantSlide2)
	}
	if res.Pages[2].Text != "Appendix notes" {
		t.Errorf("slide 10 text = %q", res.Pages[2].Text)
	}
}

func TestReadPPTXImageOnlyAndMixedMediaOCR(t *testing.T) {
	presXML := `<?xml version="1.0" encoding="UTF-8"?>
<p:presentation xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"/>`
	emptySlide := `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"><p:cSld><p:spTree/></p:cSld></p:sld>`
	textSlide := `<?xml version="1.0" encoding="UTF-8"?>
<p:sld xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main"
       xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main">
  <p:cSld><p:spTree>
    <p:sp><p:txBody><a:p><a:r><a:t>Overview</a:t></a:r></a:p></p:txBody></p:sp>
  </p:spTree></p:cSld>
</p:sld>`
	slide1Rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="../media/chart1.png"/>
</Relationships>`
	slide2Rels := `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Id="rId1" Target="../media/scan2.png"/>
</Relationships>`

	data := buildZip(t, map[string][]byte{
		"ppt/presentation.xml":             []byte(presXML),
		"ppt/slides/slide1.xml":            []byte(textSlide),
		"ppt/slides/_rels/slide1.xml.rels": []byte(slide1Rels),
		"ppt/slides/slide2.xml":            []byte(emptySlide),
		"ppt/slides/_rels/slide2.xml.rels": []byte(slide2Rels),
		"ppt/media/chart1.png":             []byte("\x89PNG\r\n\x1a\nchart"),
		"ppt/media/scan2.png":              []byte("\x89PNG\r\n\x1a\nscan"),
	})

	t.Run("default without OCR reports image-only slide 2 unread", func(t *testing.T) {
		res, err := Read(context.Background(), "deck.pptx", bytes.NewReader(data), nil)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if res.Text != "Overview" {
			t.Fatalf("Text = %q, want Overview", res.Text)
		}
		if len(res.Unread) != 1 || res.Unread[0].Locator != "slide 2" {
			t.Fatalf("Unread = %+v, want slide 2", res.Unread)
		}
	})

	t.Run("default with OCR runs OCR only on image-only slide 2", func(t *testing.T) {
		ocr := &fakeOCR{text: "Scanned slide two"}
		res, err := Read(context.Background(), "deck.pptx", bytes.NewReader(data), ocr)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if len(res.Pages) != 2 || res.Pages[0].Locator != "slide 1" || res.Pages[1].Locator != "slide 2" {
			t.Fatalf("Pages = %+v", res.Pages)
		}
		if res.Pages[1].Text != "Scanned slide two" {
			t.Errorf("slide 2 text = %q", res.Pages[1].Text)
		}
		if ocr.calls != 1 || len(res.ModelCalls) != 1 || res.ModelCalls[0].Calls != 1 {
			t.Fatalf("calls = %d, ModelCalls = %+v", ocr.calls, res.ModelCalls)
		}
	})

	t.Run("OCRMixedMedia with OCR recognises both slide 1 and slide 2 images", func(t *testing.T) {
		ocr := &fakeOCR{text: "OCR text"}
		res, err := ReadWithOptions(context.Background(), "deck.pptx", bytes.NewReader(data), Options{
			OCR:           ocr,
			OCRMixedMedia: true,
		})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		if !strings.Contains(res.Pages[0].Text, "Overview") || !strings.Contains(res.Pages[0].Text, "OCR text") {
			t.Errorf("slide 1 text = %q, want Overview + OCR text", res.Pages[0].Text)
		}
		if res.Pages[1].Text != "OCR text" {
			t.Errorf("slide 2 text = %q, want OCR text", res.Pages[1].Text)
		}
		if ocr.calls != 2 || len(res.ModelCalls) != 1 || res.ModelCalls[0].Calls != 2 {
			t.Fatalf("calls = %d, ModelCalls = %+v", ocr.calls, res.ModelCalls)
		}
	})

	t.Run("OCRMixedMedia without OCR reports both slide 1 and slide 2 unread", func(t *testing.T) {
		res, err := ReadWithOptions(context.Background(), "deck.pptx", bytes.NewReader(data), Options{
			OCRMixedMedia: true,
		})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		if len(res.Unread) != 2 {
			t.Fatalf("Unread = %+v, want 2 entries", res.Unread)
		}
		if res.Unread[0].Locator != "slide 1" || res.Unread[1].Locator != "slide 2" {
			t.Errorf("Unread locators = %q, %q", res.Unread[0].Locator, res.Unread[1].Locator)
		}
	})
}
