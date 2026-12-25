package document

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// fakeOCR is the caller-supplied model, faked. It records what it was handed so
// the tests can assert that the reader passed a real page image and not, say,
// a slice of the PDF file.
type fakeOCR struct {
	mu    sync.Mutex
	text  string
	err   error
	calls int
	pages [][]byte
	media []string
}

func (f *fakeOCR) Name() string { return "fake-ocr" }

func (f *fakeOCR) Recognize(ctx context.Context, page []byte, mediaType string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.pages = append(f.pages, page)
	f.media = append(f.media, mediaType)
	return f.text, f.err
}

func TestScannedPageWithOCRUsesTheRecognisedText(t *testing.T) {
	for _, tc := range []struct {
		name string
		pdf  []byte
	}{
		{"jpeg image", jpegScanPDF(64, 48)},
		{"flate image", flateScanPDF(64, 48)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ocr := &fakeOCR{text: "the scanned words"}
			res, err := Read(context.Background(), "scan.pdf", bytes.NewReader(tc.pdf), ocr)
			if err != nil {
				t.Fatalf("Read: %v", err)
			}
			if !strings.Contains(res.Text, "the scanned words") {
				t.Errorf("Text = %q, want the OCR result in it", res.Text)
			}
			if len(res.Unread) != 0 {
				t.Errorf("a page OCR read must not be unread: %+v", res.Unread)
			}
			want := []alchemy.ModelCall{{Model: "fake-ocr", Stage: "ocr", Calls: 1}}
			if len(res.ModelCalls) != 1 || res.ModelCalls[0] != want[0] {
				t.Errorf("ModelCalls = %+v, want %+v", res.ModelCalls, want)
			}
			// What OCR was handed must be an image. Handing it the PDF's own
			// bytes is the harness-rs bug wearing a different hat.
			if ocr.calls != 1 {
				t.Fatalf("OCR called %d times, want 1", ocr.calls)
			}
			if bytes.HasPrefix(ocr.pages[0], []byte("%PDF-")) {
				t.Fatal("OCR was handed the PDF file instead of a page image")
			}
			cfg, format, err := image.DecodeConfig(bytes.NewReader(ocr.pages[0]))
			if err != nil {
				t.Fatalf("bytes handed to OCR do not decode as an image: %v", err)
			}
			if !strings.Contains(ocr.media[0], format) {
				t.Errorf("media type %q does not match the actual format %q", ocr.media[0], format)
			}
			if cfg.Width != 64 || cfg.Height != 48 {
				t.Errorf("page image is %dx%d, want 64x48", cfg.Width, cfg.Height)
			}
		})
	}
}

func TestScannedPageWhereOCRReturnsNothingIsReportedUnread(t *testing.T) {
	ocr := &fakeOCR{text: "   \n  "}
	res, err := Read(context.Background(), "scan.pdf", bytes.NewReader(jpegScanPDF(32, 32)), ocr)
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if strings.TrimSpace(res.Text) != "" {
		t.Errorf("Text = %q, want empty", res.Text)
	}
	if len(res.Unread) != 1 {
		t.Fatalf("want 1 unread page, got %+v", res.Unread)
	}
	if !strings.Contains(strings.ToLower(res.Unread[0].Reason), "ocr") {
		t.Errorf("Reason = %q, want it to name OCR", res.Unread[0].Reason)
	}
	// The call still happened and still cost something.
	if len(res.ModelCalls) != 1 || res.ModelCalls[0].Calls != 1 {
		t.Errorf("ModelCalls = %+v, want the attempt recorded", res.ModelCalls)
	}
}

func TestScannedPageWhereOCRFailsIsReportedUnread(t *testing.T) {
	ocr := &fakeOCR{err: errors.New("model endpoint refused")}
	res, err := Read(context.Background(), "scan.pdf", bytes.NewReader(jpegScanPDF(32, 32)), ocr)
	if err != nil {
		t.Fatalf("an OCR failure is a page-level fact, not a document error: %v", err)
	}
	if strings.TrimSpace(res.Text) != "" {
		t.Errorf("Text = %q, want empty", res.Text)
	}
	if len(res.Unread) != 1 {
		t.Fatalf("want 1 unread page, got %+v", res.Unread)
	}
	if !strings.Contains(res.Unread[0].Reason, "model endpoint refused") {
		t.Errorf("Reason = %q, want the model's own error in it", res.Unread[0].Reason)
	}
}

type parallelOCR struct {
	active    atomic.Int32
	maxActive atomic.Int32
	calls     atomic.Int32
}

func (p *parallelOCR) Name() string { return "parallel-ocr" }

func (p *parallelOCR) Recognize(ctx context.Context, data []byte, _ string) (string, error) {
	cur := p.active.Add(1)
	for {
		prev := p.maxActive.Load()
		if cur <= prev || p.maxActive.CompareAndSwap(prev, cur) {
			break
		}
	}
	defer p.active.Add(-1)
	p.calls.Add(1)

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	// Encode page index in width (20 + pageNum). Give earlier pages a longer
	// delay so workers finish out of order — assembly must still be exact page order.
	pageNum := cfg.Width - 20
	delay := time.Duration(8-pageNum) * 12 * time.Millisecond
	if delay > 0 {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(delay):
		}
	}
	if pageNum == 5 {
		return "", errors.New("page 5 ocr timeout")
	}
	return fmt.Sprintf("OCR text for page %d.", pageNum), nil
}

func TestMultiPageConcurrentOCRRunsInParallelAndPreservesExactOrder(t *testing.T) {
	pdf := multiPageMixedScanPDF([]multiPageScanSpec{
		{width: 21, height: 16},                             // page 1: scanned
		{width: 22, height: 16},                             // page 2: scanned
		{text: "Native text on page 3."},                    // page 3: text layer only
		{text: "Caption on page 4.", width: 24, height: 16}, // page 4: mixed-media
		{width: 25, height: 16},                             // page 5: scanned, OCR fails -> Unread
		{width: 26, height: 16},                             // page 6: scanned
	})

	ocr := &parallelOCR{}
	res, err := ReadWithOptions(context.Background(), "book.pdf", bytes.NewReader(pdf), Options{
		OCR:            ocr,
		OCRMixedMedia:  true,
		OCRConcurrency: 3,
	})
	if err != nil {
		t.Fatalf("ReadWithOptions: %v", err)
	}
	if got := ocr.maxActive.Load(); got < 2 || got > 3 {
		t.Errorf("maxActive OCR workers = %d, want between 2 and 3", got)
	}
	if got := ocr.calls.Load(); got != 5 {
		t.Errorf("OCR calls = %d, want 5", got)
	}
	if len(res.ModelCalls) != 1 || res.ModelCalls[0].Stage != "ocr" || res.ModelCalls[0].Calls != 5 {
		t.Fatalf("ModelCalls = %+v, want 5 ocr calls", res.ModelCalls)
	}
	if len(res.Unread) != 1 || res.Unread[0].Locator != "page 5" || !strings.Contains(res.Unread[0].Reason, "page 5 ocr timeout") {
		t.Fatalf("Unread = %+v, want single unread entry for page 5", res.Unread)
	}

	wantPages := []struct {
		loc    string
		substr string
	}{
		{"page 1", "OCR text for page 1."},
		{"page 2", "OCR text for page 2."},
		{"page 3", "Native text on page 3."},
		{"page 4", "Caption on page 4."},
		{"page 6", "OCR text for page 6."},
	}
	if len(res.Pages) != len(wantPages) {
		t.Fatalf("Pages = %d (%+v), want %d", len(res.Pages), res.Pages, len(wantPages))
	}
	for i, w := range wantPages {
		p := res.Pages[i]
		if p.Locator != w.loc {
			t.Errorf("Pages[%d].Locator = %q, want %q", i, p.Locator, w.loc)
		}
		if res.Text[p.Start:p.End] != p.Text {
			t.Errorf("Pages[%d] offsets [%d:%d] do not match Text", i, p.Start, p.End)
		}
		if !strings.Contains(p.Text, w.substr) {
			t.Errorf("Pages[%d].Text = %q, want %q", i, p.Text, w.substr)
		}
	}
	if !strings.Contains(res.Pages[3].Text, "OCR text for page 4.") {
		t.Errorf("mixed page 4 missing OCR text: %q", res.Pages[3].Text)
	}
}
