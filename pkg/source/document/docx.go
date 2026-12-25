package document

import (
	"archive/zip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// maxDOCXXMLBytes caps a single decompressed XML member inside a DOCX archive
// so a maliciously compressed zip bomb cannot exhaust memory.
const maxDOCXXMLBytes = 128 << 20

// maxDOCXImageBytes caps a single embedded media image handed to OCR.
const maxDOCXImageBytes = 32 << 20

// readZIPDocument spools a ZIP container once, inspects its central directory
// to distinguish OOXML Word (.docx) from PowerPoint (.pptx), and refuses any
// other ZIP archive with ErrNotText.
func readZIPDocument(ctx context.Context, source string, r io.Reader, opts Options) (Result, error) {
	f, size, err := spool(ctx, r)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
			return Result{}, err
		}
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}
	defer func() {
		f.Close()
		os.Remove(f.Name())
	}()

	zr, err := zip.NewReader(f, size)
	if err != nil {
		return Result{}, fmt.Errorf("read %s: malformed office archive: %w", source, err)
	}

	if docFile := findZipFile(zr, "word/document.xml"); docFile != nil {
		return readDOCXZip(ctx, source, zr, docFile, opts)
	}
	if isPPTXArchive(zr) {
		return readPPTXZip(ctx, source, zr, opts)
	}
	return Result{}, fmt.Errorf("read %s: zip archive is neither a docx nor a pptx document: %w", source, ErrNotText)
}

// readDOCXZip extracts text, Markdown-formatted headings and tables from an
// already-opened OOXML Word document (.docx).
//
// If the archive carries no text layer (or opts.OCRMixedMedia is true) and
// embeds images under word/media/, it follows §5: images are handed to opts.OCR
// when supplied, or named in Result.Unread when no OCR model was given.
func readDOCXZip(ctx context.Context, source string, zr *zip.Reader, docFile *zip.File, opts Options) (Result, error) {
	headings := parseDOCXStyles(findZipFile(zr, "word/styles.xml"))
	blocks, err := parseDOCXDocument(ctx, docFile, headings)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
			return Result{}, err
		}
		return Result{}, fmt.Errorf("read %s: %w", source, err)
	}

	if len(blocks) > 0 {
		if !opts.OCRMixedMedia {
			return Result{Text: strings.Join(blocks, "\n\n")}, nil
		}
		mediaRes, err := ocrDOCXMedia(ctx, source, zr, opts.OCR, true)
		if err != nil {
			return Result{}, err
		}
		if mediaRes.Text != "" {
			blocks = append(blocks, mediaRes.Text)
		}
		return Result{
			Text:       strings.Join(blocks, "\n\n"),
			Unread:     mediaRes.Unread,
			ModelCalls: mediaRes.ModelCalls,
		}, nil
	}

	// No text extracted: check for embedded images (scanned/image-only DOCX).
	return ocrDOCXMedia(ctx, source, zr, opts.OCR, false)
}

func findZipFile(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

// parseDOCXStyles reads word/styles.xml (when present) to map custom style IDs
// whose display name is "heading 1".."heading 6" or "title" to Markdown
// heading levels. Errors are ignored because styles.xml is optional and
// built-in style IDs (Heading1..Heading6, Title) are handled directly anyway.
func parseDOCXStyles(zf *zip.File) map[string]int {
	levels := map[string]int{}
	if zf == nil {
		return levels
	}
	rc, err := zf.Open()
	if err != nil {
		return levels
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxDOCXXMLBytes))
	var curID string
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch el := tok.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "style":
				curID = xmlAttr(el.Attr, "styleId")
			case "name":
				if curID != "" {
					if lvl := headingLevelFromName(xmlAttr(el.Attr, "val")); lvl > 0 {
						levels[curID] = lvl
					}
				}
			}
		case xml.EndElement:
			if el.Name.Local == "style" {
				curID = ""
			}
		}
	}
	return levels
}

func headingLevel(styleID string, styles map[string]int) int {
	if styleID == "" {
		return 0
	}
	if lvl, ok := styles[styleID]; ok {
		return lvl
	}
	return headingLevelFromName(styleID)
}

func headingLevelFromName(name string) int {
	s := strings.ToLower(strings.TrimSpace(name))
	if s == "title" {
		return 1
	}
	s = strings.TrimPrefix(s, "heading")
	s = strings.TrimSpace(s)
	if len(s) == 1 && s[0] >= '1' && s[0] <= '6' {
		n, _ := strconv.Atoi(s)
		return n
	}
	return 0
}

func xmlAttr(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func parseDOCXDocument(ctx context.Context, zf *zip.File, styles map[string]int) ([]string, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("opening word/document.xml: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(cancellable{ctx: ctx, r: io.LimitReader(rc, maxDOCXXMLBytes)})
	var blocks []string

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("parsing word/document.xml: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch start.Name.Local {
		case "p":
			text, lvl, err := parseDOCXParagraph(dec, styles)
			if err != nil {
				return nil, err
			}
			if text == "" {
				continue
			}
			if lvl > 0 {
				blocks = append(blocks, strings.Repeat("#", lvl)+" "+text)
			} else {
				blocks = append(blocks, text)
			}
		case "tbl":
			tbl, err := parseDOCXTable(dec)
			if err != nil {
				return nil, err
			}
			if tbl != "" {
				blocks = append(blocks, tbl)
			}
		}
	}
	return blocks, nil
}

// parseDOCXParagraph reads until the matching </w:p> end element.
func parseDOCXParagraph(dec *xml.Decoder, styles map[string]int) (string, int, error) {
	var b strings.Builder
	var styleID string
	depth := 1
	inText := false

	for depth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", 0, fmt.Errorf("parsing docx paragraph: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "pStyle":
				if styleID == "" {
					styleID = xmlAttr(t.Attr, "val")
				}
			case "t":
				inText = true
			case "tab":
				b.WriteByte('\t')
			case "br", "cr":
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
	text := strings.TrimSpace(b.String())
	return text, headingLevel(styleID, styles), nil
}

// parseDOCXTable reads until the matching </w:tbl> end element and renders each
// non-empty row with cells separated by " | ".
func parseDOCXTable(dec *xml.Decoder) (string, error) {
	var rows []string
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
			return "", fmt.Errorf("parsing docx table: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "tr":
				curRow = curRow[:0]
			case "tc":
				inCell = true
				curCell = curCell[:0]
			case "p":
				if inCell {
					inPara = true
					curPara.Reset()
				}
			case "t":
				if inPara {
					inText = true
				}
			case "tab":
				if inPara {
					curPara.WriteByte('\t')
				}
			case "br", "cr":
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
					rows = append(rows, strings.Join(curRow, " | "))
				}
			}
			depth--
		}
	}
	return strings.Join(rows, "\n"), nil
}

func ocrDOCXMedia(ctx context.Context, source string, zr *zip.Reader, ocr alchemy.OCR, mixedMedia bool) (Result, error) {
	var media []*zip.File
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "word/media/") && mediaTypeForImage(f.Name) != "" {
			media = append(media, f)
		}
	}
	if len(media) == 0 {
		return Result{}, nil
	}
	sort.Slice(media, func(i, j int) bool { return media[i].Name < media[j].Name })

	prefix := "document has no text layer"
	if mixedMedia {
		prefix = "document has embedded images"
	}

	var res Result
	var parts []string
	calls := 0
	for _, mf := range media {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}
		if ocr == nil {
			res.Unread = append(res.Unread, alchemy.Unread{
				Source:  source,
				Locator: mf.Name,
				Reason:  prefix + " and no OCR model was supplied",
			})
			continue
		}
		imgBytes, err := readZipBytes(ctx, mf, maxDOCXImageBytes)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
				return Result{}, err
			}
			res.Unread = append(res.Unread, alchemy.Unread{
				Source:  source,
				Locator: mf.Name,
				Reason:  prefix + " and its image could not be read: " + err.Error(),
			})
			continue
		}
		calls++
		text, err := ocr.Recognize(ctx, imgBytes, mediaTypeForImage(mf.Name))
		if err != nil {
			res.Unread = append(res.Unread, alchemy.Unread{
				Source:  source,
				Locator: mf.Name,
				Reason:  prefix + " and OCR failed: " + err.Error(),
			})
			continue
		}
		if strings.TrimSpace(text) == "" {
			if !mixedMedia {
				res.Unread = append(res.Unread, alchemy.Unread{
					Source:  source,
					Locator: mf.Name,
					Reason:  prefix + " and OCR returned no text",
				})
			}
			continue
		}
		parts = append(parts, text)
	}
	if calls > 0 {
		res.ModelCalls = append(res.ModelCalls, alchemy.ModelCall{
			Model: ocr.Name(), Stage: "ocr", Calls: calls,
		})
	}
	res.Text = strings.Join(parts, "\n\n")
	return res, nil
}

func readZipBytes(ctx context.Context, zf *zip.File, limit int64) ([]byte, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	data, err := io.ReadAll(cancellable{ctx: ctx, r: io.LimitReader(rc, limit+1)})
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("image exceeds %d byte limit", limit)
	}
	return data, nil
}

func mediaTypeForImage(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return ""
	}
}
