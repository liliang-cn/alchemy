package document

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// maxPPTXXMLBytes caps a single decompressed XML member inside a PPTX archive.
const maxPPTXXMLBytes = 128 << 20

// maxPPTXImageBytes caps a single embedded media image handed to OCR.
const maxPPTXImageBytes = 32 << 20

type pptxSlide struct {
	num  int
	file *zip.File
}

// isPPTXArchive reports whether zr looks like an OOXML PowerPoint presentation.
func isPPTXArchive(zr *zip.Reader) bool {
	if findZipFile(zr, "ppt/presentation.xml") != nil {
		return true
	}
	for _, f := range zr.File {
		if _, ok := parseSlideNumber(f.Name); ok {
			return true
		}
	}
	return false
}

// parseSlideNumber extracts N from "ppt/slides/slideN.xml" for N >= 1.
func parseSlideNumber(name string) (int, bool) {
	const prefix = "ppt/slides/slide"
	const suffix = ".xml"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
		return 0, false
	}
	mid := name[len(prefix) : len(name)-len(suffix)]
	if mid == "" {
		return 0, false
	}
	n, err := strconv.Atoi(mid)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func readPPTXZip(ctx context.Context, source string, zr *zip.Reader, opts Options) (Result, error) {
	var slides []pptxSlide
	mediaByName := map[string]*zip.File{}
	for _, f := range zr.File {
		if num, ok := parseSlideNumber(f.Name); ok {
			slides = append(slides, pptxSlide{num: num, file: f})
		} else if strings.HasPrefix(f.Name, "ppt/media/") && mediaTypeForImage(f.Name) != "" {
			mediaByName[f.Name] = f
		}
	}
	sort.Slice(slides, func(i, j int) bool { return slides[i].num < slides[j].num })

	var res Result
	var pageEntries []Page
	calls := 0
	referencedMedia := map[string]bool{}
	var emptySlides []int // indices into slides with no text and no slide-level rels

	// Pre-parse slide text and slide-level image relationships.
	type parsedSlide struct {
		num    int
		blocks []string
		images []*zip.File
	}
	parsed := make([]parsedSlide, len(slides))
	for i, s := range slides {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		blocks, err := parsePPTXSlide(ctx, s.file)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return Result{}, err
			}
			return Result{}, fmt.Errorf("read %s: %w", source, err)
		}
		imgs := slideImages(zr, s.num, mediaByName)
		for _, mf := range imgs {
			referencedMedia[mf.Name] = true
		}
		parsed[i] = parsedSlide{num: s.num, blocks: blocks, images: imgs}
		if len(blocks) == 0 && len(imgs) == 0 {
			emptySlides = append(emptySlides, i)
		}
	}

	// Collect unreferenced images in ppt/media/ (e.g. minimal archives without
	// slideN.xml.rels).
	var unrefMedia []*zip.File
	for name, mf := range mediaByName {
		if !referencedMedia[name] {
			unrefMedia = append(unrefMedia, mf)
		}
	}
	sort.Slice(unrefMedia, func(i, j int) bool { return unrefMedia[i].Name < unrefMedia[j].Name })

	// Attach unreferenced ppt/media/ images when unambiguous:
	// - If there is exactly one slide in the deck, attach them to it.
	// - Else if there is exactly one empty slide and not mixed-media, attach to it.
	attachUnrefToSlide := -1
	if len(unrefMedia) > 0 {
		if len(parsed) == 1 {
			attachUnrefToSlide = 0
		} else if len(emptySlides) == 1 && !opts.OCRMixedMedia {
			attachUnrefToSlide = emptySlides[0]
		}
	}
	if attachUnrefToSlide >= 0 {
		parsed[attachUnrefToSlide].images = append(parsed[attachUnrefToSlide].images, unrefMedia...)
		unrefMedia = nil
	}

	for _, ps := range parsed {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		locator := fmt.Sprintf("slide %d", ps.num)
		hasText := len(ps.blocks) > 0

		if !hasText && len(ps.images) > 0 {
			ocrTexts, err := ocrPPTXImages(ctx, source, locator, ps.images, opts.OCR, false, &res, &calls)
			if err != nil {
				return Result{}, err
			}
			ps.blocks = append(ps.blocks, ocrTexts...)
		} else if hasText && opts.OCRMixedMedia && len(ps.images) > 0 {
			ocrTexts, err := ocrPPTXImages(ctx, source, locator, ps.images, opts.OCR, true, &res, &calls)
			if err != nil {
				return Result{}, err
			}
			ps.blocks = append(ps.blocks, ocrTexts...)
		}

		if len(ps.blocks) > 0 {
			pageEntries = append(pageEntries, Page{
				Locator: locator,
				Text:    strings.Join(ps.blocks, "\n\n"),
			})
		}
	}

	// Any remaining unreferenced ppt/media/ images when at least one slide had
	// no text (or there were no slides) or opts.OCRMixedMedia is enabled.
	if len(unrefMedia) > 0 && (len(emptySlides) > 0 || len(parsed) == 0 || opts.OCRMixedMedia) {
		mixed := len(parsed) > 0 && len(emptySlides) == 0
		for _, mf := range unrefMedia {
			if err := ctx.Err(); err != nil {
				return Result{}, err
			}
			ocrTexts, err := ocrPPTXImages(ctx, source, mf.Name, []*zip.File{mf}, opts.OCR, mixed, &res, &calls)
			if err != nil {
				return Result{}, err
			}
			if len(ocrTexts) > 0 {
				pageEntries = append(pageEntries, Page{
					Locator: mf.Name,
					Text:    strings.Join(ocrTexts, "\n\n"),
				})
			}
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

func ocrPPTXImages(ctx context.Context, source, locator string, imgs []*zip.File,
	ocr alchemy.OCR, mixedMedia bool, res *Result, calls *int) ([]string, error) {

	prefix := "slide has no text layer"
	if mixedMedia {
		prefix = "slide has embedded images"
	}

	var out []string
	for _, mf := range imgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ocr == nil {
			res.Unread = append(res.Unread, alchemy.Unread{
				Source:  source,
				Locator: locator,
				Reason:  prefix + " and no OCR model was supplied",
			})
			continue
		}
		imgBytes, err := readZipBytes(ctx, mf, maxPPTXImageBytes)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return nil, err
			}
			res.Unread = append(res.Unread, alchemy.Unread{
				Source:  source,
				Locator: locator,
				Reason:  prefix + " and its image could not be read: " + err.Error(),
			})
			continue
		}
		*calls++
		text, err := ocr.Recognize(ctx, imgBytes, mediaTypeForImage(mf.Name))
		if err != nil {
			res.Unread = append(res.Unread, alchemy.Unread{
				Source:  source,
				Locator: locator,
				Reason:  prefix + " and OCR failed: " + err.Error(),
			})
			continue
		}
		if strings.TrimSpace(text) == "" {
			if !mixedMedia {
				res.Unread = append(res.Unread, alchemy.Unread{
					Source:  source,
					Locator: locator,
					Reason:  prefix + " and OCR returned no text",
				})
			}
			continue
		}
		out = append(out, text)
	}
	return out, nil
}

// slideImages returns the image files under ppt/media/ referenced by
// ppt/slides/_rels/slide<num>.xml.rels, sorted by archive path.
func slideImages(zr *zip.Reader, num int, mediaByName map[string]*zip.File) []*zip.File {
	relsFile := findZipFile(zr, fmt.Sprintf("ppt/slides/_rels/slide%d.xml.rels", num))
	if relsFile == nil {
		return nil
	}
	rc, err := relsFile.Open()
	if err != nil {
		return nil
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxPPTXXMLBytes))
	seen := map[string]bool{}
	var imgs []*zip.File
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		target := xmlAttr(start.Attr, "Target")
		if target == "" {
			continue
		}
		resolved := resolvePPTXRelTarget(target)
		if seen[resolved] {
			continue
		}
		if mf, ok := mediaByName[resolved]; ok {
			seen[resolved] = true
			imgs = append(imgs, mf)
		}
	}
	sort.Slice(imgs, func(i, j int) bool { return imgs[i].Name < imgs[j].Name })
	return imgs
}

func resolvePPTXRelTarget(target string) string {
	t := strings.ReplaceAll(target, "\\", "/")
	if strings.HasPrefix(t, "/") {
		return path.Clean(strings.TrimPrefix(t, "/"))
	}
	return path.Clean(path.Join("ppt/slides", t))
}

// parsePPTXSlide extracts titles, body paragraphs, and Markdown tables from one
// slide XML file.
func parsePPTXSlide(ctx context.Context, zf *zip.File) ([]string, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("opening %s: %w", zf.Name, err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(cancellable{ctx: ctx, r: io.LimitReader(rc, maxPPTXXMLBytes)})
	var blocks []string

	// Track placeholder type per <p:sp> shape so slide titles become Markdown
	// headings while plain shapes remain paragraphs.
	type shapeState struct {
		phType string
	}
	var shapes []shapeState

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", zf.Name, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "sp":
				shapes = append(shapes, shapeState{})
			case "ph":
				if len(shapes) > 0 {
					if pt := xmlAttr(t.Attr, "type"); pt != "" {
						shapes[len(shapes)-1].phType = pt
					}
				}
			case "tbl":
				tbl, err := parsePPTXTable(dec)
				if err != nil {
					return nil, err
				}
				if tbl != "" {
					blocks = append(blocks, tbl)
				}
			case "p":
				text, err := parsePPTXParagraph(dec)
				if err != nil {
					return nil, err
				}
				if text == "" {
					continue
				}
				phType := ""
				if len(shapes) > 0 {
					phType = shapes[len(shapes)-1].phType
				}
				switch phType {
				case "title", "ctrTitle":
					blocks = append(blocks, "# "+text)
				case "subTitle":
					blocks = append(blocks, "## "+text)
				default:
					blocks = append(blocks, text)
				}
			}
		case xml.EndElement:
			if t.Name.Local == "sp" && len(shapes) > 0 {
				shapes = shapes[:len(shapes)-1]
			}
		}
	}
	return blocks, nil
}

// parsePPTXParagraph reads until the matching </a:p> end element.
func parsePPTXParagraph(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	depth := 1
	inText := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("parsing pptx paragraph: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "t":
				inText = true
			case "br":
				b.WriteByte('\n')
			}
		case xml.CharData:
			if inText {
				b.Write(t)
			}
		case xml.EndElement:
			if t.Name.Local == "t" {
				inText = false
			}
			depth--
		}
	}
	return strings.TrimSpace(b.String()), nil
}

// parsePPTXTable reads until the matching </a:tbl> end element and renders the
// table as a Markdown table.
func parsePPTXTable(dec *xml.Decoder) (string, error) {
	var rows [][]string
	var curRow []string
	var curCell []string
	var curPara strings.Builder
	depth := 1
	inCell := false
	inPara := false
	inText := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("parsing pptx table: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "tr":
				curRow = nil
			case "tc":
				inCell = true
				curCell = nil
			case "p":
				if inCell {
					inPara = true
					curPara.Reset()
				}
			case "t":
				if inPara {
					inText = true
				}
			case "br":
				if inPara {
					curPara.WriteByte(' ')
				}
			}
		case xml.CharData:
			if inText {
				curPara.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inText = false
			case "p":
				if inPara {
					if s := strings.TrimSpace(curPara.String()); s != "" {
						curCell = append(curCell, s)
					}
					inPara = false
				}
			case "tc":
				if inCell {
					curRow = append(curRow, strings.Join(curCell, " "))
					inCell = false
				}
			case "tr":
				hasContent := false
				for _, c := range curRow {
					if c != "" {
						hasContent = true
						break
					}
				}
				if hasContent {
					rows = append(rows, curRow)
				}
			}
			depth--
		}
	}
	if len(rows) == 0 {
		return "", nil
	}

	cols := 0
	for _, r := range rows {
		if len(r) > cols {
			cols = len(r)
		}
	}
	var out []string
	for i, r := range rows {
		cells := make([]string, cols)
		for j := 0; j < cols; j++ {
			if j < len(r) {
				cells[j] = strings.ReplaceAll(r[j], "|", `\|`)
			}
		}
		out = append(out, "| "+strings.Join(cells, " | ")+" |")
		if i == 0 && len(rows) > 1 {
			sep := make([]string, cols)
			for j := range sep {
				sep[j] = "---"
			}
			out = append(out, "| "+strings.Join(sep, " | ")+" |")
		}
	}
	return strings.Join(out, "\n"), nil
}
