package document

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestPDFWithTextLayerReturnsItsText(t *testing.T) {
	res, err := Read(context.Background(), "notes.pdf",
		bytes.NewReader(textPagePDF("Alchemy reads documents.", "It never guesses.")), nil)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if !strings.Contains(res.Text, "Alchemy reads documents.") {
		t.Errorf("Text = %q, want the first line in it", res.Text)
	}
	if !strings.Contains(res.Text, "It never guesses.") {
		t.Errorf("Text = %q, want the second line in it", res.Text)
	}
	if len(res.Unread) != 0 {
		t.Errorf("a page with text must not be reported unread: %+v", res.Unread)
	}
	if len(res.Pages) != 1 {
		t.Fatalf("Pages = %d, want 1", len(res.Pages))
	}
	if res.Pages[0].Locator != "page 1" || res.Text[res.Pages[0].Start:res.Pages[0].End] != res.Pages[0].Text {
		t.Errorf("Page[0] = %+v, does not match Text %q", res.Pages[0], res.Text)
	}
}

func TestPDFMultiPageLocatorsAndOffsets(t *testing.T) {
	doc := pagesPDF(textLine("First page prose."), textLine("Second page prose."), textLine("Third page prose."))
	res, err := Read(context.Background(), "multi.pdf", bytes.NewReader(doc), nil)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if len(res.Pages) != 3 {
		t.Fatalf("Pages = %d, want 3", len(res.Pages))
	}
	wants := []struct {
		loc  string
		substr string
	}{
		{"page 1", "First page prose."},
		{"page 2", "Second page prose."},
		{"page 3", "Third page prose."},
	}
	for i, w := range wants {
		p := res.Pages[i]
		if p.Locator != w.loc {
			t.Errorf("Pages[%d].Locator = %q, want %q", i, p.Locator, w.loc)
		}
		if p.Start < 0 || p.End > len(res.Text) || p.Start >= p.End {
			t.Fatalf("Pages[%d] invalid bounds [%d:%d] for len %d", i, p.Start, p.End, len(res.Text))
		}
		if got := res.Text[p.Start:p.End]; got != p.Text {
			t.Errorf("Text[%d:%d] = %q, want Page.Text %q", p.Start, p.End, got, p.Text)
		}
		if !strings.Contains(p.Text, w.substr) {
			t.Errorf("Pages[%d].Text = %q, want substring %q", i, p.Text, w.substr)
		}
	}
}

func TestPDFMixedMediaOCR(t *testing.T) {
	pdfBytes := mixedTextAndImagePDF("Caption above diagram.", 32, 24)

	t.Run("default skips embedded images when text exists", func(t *testing.T) {
		ocr := &fakeOCR{text: "Diagram text"}
		res, err := Read(context.Background(), "mixed.pdf", bytes.NewReader(pdfBytes), ocr)
		if err != nil {
			t.Fatalf("Read: %v", err)
		}
		if ocr.calls != 0 {
			t.Errorf("OCR called %d times without OCRMixedMedia, want 0", ocr.calls)
		}
		if len(res.Unread) != 0 {
			t.Errorf("unexpected Unread: %+v", res.Unread)
		}
	})

	t.Run("OCRMixedMedia with OCR appends text and counts call", func(t *testing.T) {
		ocr := &fakeOCR{text: "Diagram label: Valve A"}
		res, err := ReadWithOptions(context.Background(), "mixed.pdf", bytes.NewReader(pdfBytes), Options{
			OCR:           ocr,
			OCRMixedMedia: true,
		})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		if !strings.Contains(res.Text, "Caption above diagram.") || !strings.Contains(res.Text, "Diagram label: Valve A") {
			t.Fatalf("Text = %q, want both caption and OCR text", res.Text)
		}
		if len(res.Pages) != 1 || res.Text[res.Pages[0].Start:res.Pages[0].End] != res.Pages[0].Text {
			t.Fatalf("Pages = %+v", res.Pages)
		}
		if len(res.ModelCalls) != 1 || res.ModelCalls[0].Stage != "ocr" || res.ModelCalls[0].Calls != 1 {
			t.Fatalf("ModelCalls = %+v", res.ModelCalls)
		}
		if len(res.Unread) != 0 {
			t.Errorf("unexpected Unread: %+v", res.Unread)
		}
	})

	t.Run("OCRMixedMedia without OCR reports Unread for embedded image", func(t *testing.T) {
		res, err := ReadWithOptions(context.Background(), "mixed.pdf", bytes.NewReader(pdfBytes), Options{
			OCRMixedMedia: true,
		})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		if !strings.Contains(res.Text, "Caption above diagram.") {
			t.Fatalf("Text = %q, want caption preserved", res.Text)
		}
		if len(res.Unread) != 1 || res.Unread[0].Locator != "page 1" {
			t.Fatalf("Unread = %+v, want 1 entry for page 1", res.Unread)
		}
		if !strings.Contains(strings.ToLower(res.Unread[0].Reason), "embedded image") {
			t.Errorf("Reason = %q, want mention of embedded image", res.Unread[0].Reason)
		}
	})

	t.Run("OCRMixedMedia on text-only PDF produces no Unread", func(t *testing.T) {
		res, err := ReadWithOptions(context.Background(), "plain.pdf",
			bytes.NewReader(textPagePDF("Just plain text.")), Options{OCRMixedMedia: true})
		if err != nil {
			t.Fatalf("ReadWithOptions: %v", err)
		}
		if len(res.Unread) != 0 {
			t.Errorf("text-only PDF with OCRMixedMedia should not report Unread: %+v", res.Unread)
		}
	})
}
