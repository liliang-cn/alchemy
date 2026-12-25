// Package document turns a document into text a chunker can split.
//
// It reads PDFs with a text layer, markdown, plain text and HTML. Its one
// non-negotiable obligation comes from DESIGN.md §5: a page that could not be
// read is reported in Result.Unread with its page number and a reason. It is
// never returned as empty text, and raw bytes are never coerced into a string.
// harness-rs shipped the other behaviour — pdf-extract returned nothing for a
// scan and the fallback pushed raw PDF bytes through a lossy UTF-8 conversion —
// and the result was an OCR that looked like it worked.
package document

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// ErrNotText is returned for bytes that match no signature this package reads
// and are not valid UTF-8. It is deliberately an error and not an empty
// Result: a caller that receives "" cannot tell a refusal from a blank file.
var ErrNotText = errors.New("not a document this reader can read: the bytes are neither a PDF nor valid UTF-8 text")

// Options configures how a document is read.
type Options struct {
	// OCR recognises text from scanned pages, image-only documents, standalone
	// images, and — when OCRMixedMedia is true — images embedded alongside text.
	// May be nil, in which case unreadable visual content is reported in Result.Unread.
	OCR alchemy.OCR
	// OCRMixedMedia enables OCR (or Unread reporting when OCR is nil) for images
	// embedded inside pages or documents that already contain a text layer.
	OCRMixedMedia bool
	// OCRConcurrency bounds how many PDF page OCR calls run in parallel.
	// Values <= 0 use the default of 4 workers.
	OCRConcurrency int
}

// Page records the text and byte span of one logical page, slide, or image
// within Result.Text.
type Page struct {
	Locator string // e.g. "page 1", "slide 2", "image"
	Text    string
	Start   int // byte offset into Result.Text
	End     int // byte offset into Result.Text
}

// Result is what one document produced.
type Result struct {
	// Text is the document's text, ready for pkg/chunk.
	Text string
	// Pages records per-page/slide/image locators and their byte offsets into
	// Text when the document format has page, slide, or image boundaries.
	Pages []Page
	// Unread names the pages or sections that could not be read, and why.
	// Empty Text with a non-empty Unread is the honest report of a scan; empty
	// Text with an empty Unread means the document really is blank.
	Unread []alchemy.Unread
	// ModelCalls records the OCR calls this document cost. §7.2: cost is not
	// optimised for, but it is never hidden.
	ModelCalls []alchemy.ModelCall
}

// Read reads r as a document named source. ocr may be nil, in which case a page
// with no text layer is reported unread rather than guessed at.
//
// source is metadata: it names the document in errors and in Unread, and its
// extension is consulted only when the bytes are ambiguous (see detect).
func Read(ctx context.Context, source string, r io.Reader, ocr alchemy.OCR) (Result, error) {
	return ReadWithOptions(ctx, source, r, Options{OCR: ocr})
}

// ReadWithOptions reads r as a document named source using opts.
func ReadWithOptions(ctx context.Context, source string, r io.Reader, opts Options) (Result, error) {
	if r == nil {
		return Result{}, fmt.Errorf("read %s: no reader", source)
	}
	// Checked here rather than in each reader: a cancelled caller is not
	// waiting for the answer, so not even the first read should happen.
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	// Detection needs the first bytes; the readers need all of them. Peeking
	// through a bufio.Reader is how both happen without buffering the document
	// twice or seeking a stream that may not be seekable.
	br := bufio.NewReaderSize(r, sniffLen*4)
	prefix, err := br.Peek(sniffLen)
	if err != nil && err != io.EOF && !errors.Is(err, bufio.ErrBufferFull) {
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}
	switch detect(source, prefix) {
	case formatPDF:
		return readPDF(ctx, source, br, opts)
	case formatZIP:
		return readZIPDocument(ctx, source, br, opts)
	case formatImage:
		return readImage(ctx, source, br, opts)
	case formatHTML:
		return readHTML(ctx, source, br)
	case formatMarkdown, formatText:
		return readText(ctx, source, br)
	default:
		return Result{}, fmt.Errorf("read %s: %w", source, ErrNotText)
	}
}

// assemblePages joins page texts with "\n\n" and records each page's exact
// [Start, End) byte offsets into the joined string.
func assemblePages(entries []Page) (string, []Page) {
	if len(entries) == 0 {
		return "", nil
	}
	var b strings.Builder
	pages := make([]Page, 0, len(entries))
	for i, e := range entries {
		if i > 0 {
			b.WriteString("\n\n")
		}
		start := b.Len()
		b.WriteString(e.Text)
		end := b.Len()
		pages = append(pages, Page{
			Locator: e.Locator,
			Text:    e.Text,
			Start:   start,
			End:     end,
		})
	}
	return b.String(), pages
}

// cancellable makes a read stop at the first chunk after cancellation. io.Copy
// has no context, and a 10GB source is exactly the case where noticing matters.
type cancellable struct {
	ctx context.Context
	r   io.Reader
}

func (c cancellable) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
