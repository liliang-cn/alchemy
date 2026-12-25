package document

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	pdflib "github.com/ledongthuc/pdf"
	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

const defaultPDFOCRConcurrency = 4

// pdfPagePlan holds the sequentially extracted state of one PDF page before
// bounded-concurrent OCR runs, plus the OCR outcome written by its worker.
type pdfPagePlan struct {
	hasText      bool
	baseText     string
	unreadReason string

	needsOCR bool
	mixed    bool
	img      pageImage

	called  bool
	ocrText string
	ocrErr  error
}

// readPDF extracts a PDF's text page by page.
//
// The PDF format is random-access — the cross-reference table at the end names
// byte offsets throughout the file — so a parser needs io.ReaderAt and cannot
// work from a stream. DESIGN.md §8.4 forbids holding the source in memory, so
// the bytes are spooled to a temp file that is removed before this returns.
func readPDF(ctx context.Context, source string, r io.Reader, opts Options) (Result, error) {
	f, size, err := spool(ctx, r)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
			// A cancelled caller gets the cancellation, not a report about the
			// half-copied file it caused.
			return Result{}, err
		}
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}
	defer func() {
		f.Close()
		os.Remove(f.Name())
	}()

	doc, err := openPDF(f, size)
	if err != nil {
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}

	pageCount, err := numPages(doc)
	if err != nil {
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}

	// Phase 1: walk pdflib.Reader and jpegFinder sequentially — neither is
	// goroutine-safe — extracting text layers and any page images needing OCR.
	jpegs := &jpegFinder{f: f, size: size}
	plans := make([]pdfPagePlan, pageCount)
	var ocrJobs []int
	for i := 1; i <= pageCount; i++ {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		p := &plans[i-1]
		text, perr := pageText(doc, i)
		switch {
		case perr != nil:
			// A page whose content stream will not parse is a different fact
			// from a page with no text on it, and OCR is the answer to the
			// second one only. Saying which is what makes the report useful.
			p.unreadReason = "page could not be parsed: " + perr.Error()
		case strings.TrimSpace(text) != "":
			p.hasText = true
			p.baseText = text
			if opts.OCRMixedMedia && pageHasImage(doc, i) {
				preparePDFPageOCR(p, doc, i, jpegs, opts.OCR, true)
				if p.needsOCR {
					ocrJobs = append(ocrJobs, i-1)
				}
			}
		default:
			preparePDFPageOCR(p, doc, i, jpegs, opts.OCR, false)
			if p.needsOCR {
				ocrJobs = append(ocrJobs, i-1)
			}
		}
	}

	// Phase 2: fan out only the OCR network calls across a bounded worker pool.
	// Each worker writes exclusively to plans[idx], so assembly stays race-free
	// and deterministic in exact page order.
	if len(ocrJobs) > 0 {
		if err := runPDFOCRJobs(ctx, plans, ocrJobs, opts.OCR, opts.OCRConcurrency); err != nil {
			return Result{}, err
		}
	}

	// Phase 3: assemble text, page locators, Unread, and ModelCalls in exact
	// page order.
	var res Result
	var pageEntries []Page
	calls := 0
	for i := range plans {
		p := &plans[i]
		pageNum := i + 1
		if p.unreadReason != "" {
			res.unread(source, pageNum, p.unreadReason)
			if p.hasText {
				pageEntries = append(pageEntries, Page{
					Locator: fmt.Sprintf("page %d", pageNum),
					Text:    p.baseText,
				})
			}
			continue
		}
		if p.needsOCR {
			if p.called {
				calls++
			}
			if p.mixed {
				text := p.baseText
				switch {
				case p.ocrErr != nil:
					res.unread(source, pageNum, "page has embedded images and OCR failed: "+p.ocrErr.Error())
				case strings.TrimSpace(p.ocrText) != "":
					text = strings.TrimRight(text, "\n") + "\n\n" + p.ocrText
				}
				pageEntries = append(pageEntries, Page{
					Locator: fmt.Sprintf("page %d", pageNum),
					Text:    text,
				})
			} else {
				switch {
				case p.ocrErr != nil:
					res.unread(source, pageNum, "page has no text layer and OCR failed: "+p.ocrErr.Error())
				case strings.TrimSpace(p.ocrText) == "":
					res.unread(source, pageNum, "page has no text layer and OCR returned no text")
				default:
					pageEntries = append(pageEntries, Page{
						Locator: fmt.Sprintf("page %d", pageNum),
						Text:    p.ocrText,
					})
				}
			}
			continue
		}
		if p.hasText {
			pageEntries = append(pageEntries, Page{
				Locator: fmt.Sprintf("page %d", pageNum),
				Text:    p.baseText,
			})
		}
	}
	if calls > 0 {
		res.ModelCalls = append(res.ModelCalls, alchemy.ModelCall{
			Model: opts.OCR.Name(), Stage: "ocr", Calls: calls,
		})
	}
	res.Text, res.Pages = assemblePages(pageEntries)
	return res, nil
}

// preparePDFPageOCR extracts a page image sequentially so the OCR call can run
// concurrently later. A missing model or unextractable image becomes Unread
// immediately, matching DESIGN.md §5.
func preparePDFPageOCR(p *pdfPagePlan, doc *pdflib.Reader, page int, jpegs *jpegFinder, ocr alchemy.OCR, mixed bool) {
	if ocr == nil {
		if mixed {
			p.unreadReason = "page has embedded images and no OCR model was supplied"
		} else {
			p.unreadReason = "page has no text layer and no OCR model was supplied"
		}
		return
	}
	img, err := extractPageImage(doc, page, jpegs)
	if err != nil {
		if mixed {
			p.unreadReason = "page has embedded images that could not be given to OCR: " + err.Error()
		} else {
			p.unreadReason = "page has no text layer and its image could not be given to OCR: " + err.Error()
		}
		return
	}
	p.needsOCR = true
	p.mixed = mixed
	p.img = img
}

// runPDFOCRJobs executes OCR calls across at most concurrency workers while
// honouring ctx cancellation.
func runPDFOCRJobs(ctx context.Context, plans []pdfPagePlan, jobs []int, ocr alchemy.OCR, concurrency int) error {
	workers := concurrency
	if workers <= 0 {
		workers = defaultPDFOCRConcurrency
	}
	if workers > len(jobs) {
		workers = len(jobs)
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
dispatch:
	for _, idx := range jobs {
		select {
		case <-ctx.Done():
			break dispatch
		case sem <- struct{}{}:
		}
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			// The attempt is counted before it is made: a call that failed still
			// cost the caller a call, and §7.2 says cost is never hidden.
			p := &plans[idx]
			p.called = true
			p.ocrText, p.ocrErr = ocr.Recognize(ctx, p.img.data, p.img.mediaType)
		}(idx)
	}
	wg.Wait()
	return ctx.Err()
}

// unread appends one unread page. Locator is a page number because that is what
// a person looking at the document in a viewer can act on.
func (res *Result) unread(source string, page int, reason string) {
	res.Unread = append(res.Unread, alchemy.Unread{
		Source:  source,
		Locator: fmt.Sprintf("page %d", page),
		Reason:  reason,
	})
}

// openPDF wraps the library's constructor. It reports malformed input by
// panicking in places, and a source reader that can be crashed by a customer's
// file is a service that can be crashed by a customer's file.
func openPDF(f io.ReaderAt, size int64) (doc *pdflib.Reader, err error) {
	defer func() {
		if r := recover(); r != nil {
			doc, err = nil, fmt.Errorf("malformed PDF: %v", r)
		}
	}()
	return pdflib.NewReader(f, size)
}

// numPages counts the pages. Walking to the page tree already touches the
// cross-reference table and the object graph, so a file that is malformed
// anywhere near the root reaches this first — and the library reports malformed
// input by panicking.
func numPages(doc *pdflib.Reader) (n int, err error) {
	defer func() {
		if r := recover(); r != nil {
			n, err = 0, fmt.Errorf("malformed PDF: %v", r)
		}
	}()
	return doc.NumPage(), nil
}

// pageText returns one page's text. An error means the page could not be
// parsed; empty text with no error means the page has no text layer. Keeping
// those two apart is the whole requirement — see the package comment.
func pageText(doc *pdflib.Reader, num int) (text string, err error) {
	defer func() {
		if r := recover(); r != nil {
			text, err = "", fmt.Errorf("%v", r)
		}
	}()
	page := doc.Page(num)
	if page.V.IsNull() {
		return "", fmt.Errorf("page %d is missing from the page tree", num)
	}
	// Checked before the interpreter runs, because the failure it prevents is
	// an infinite loop and there is no recovering from one.
	if err := pageIsSafe(page); err != nil {
		return "", err
	}
	return page.GetPlainText(nil)
}

// spool copies r to a temp file so the PDF parser can seek in it. The copy is
// cancellable: §8.4's 10GB source is exactly the one a caller gives up on.
func spool(ctx context.Context, r io.Reader) (*os.File, int64, error) {
	f, err := os.CreateTemp("", "alchemy-document-*.pdf")
	if err != nil {
		return nil, 0, err
	}
	n, err := io.Copy(f, cancellable{ctx: ctx, r: r})
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		return nil, 0, err
	}
	return f, n, nil
}
