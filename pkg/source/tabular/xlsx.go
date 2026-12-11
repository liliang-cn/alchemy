package tabular

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strconv"
	"strings"
)

// maxXLSXXMLBytes caps a single decompressed XML member inside an .xlsx
// archive so a zip bomb cannot exhaust memory.
const maxXLSXXMLBytes = 256 << 20

// isZIPPrefix reports whether br starts with a ZIP local file header
// ("PK\x03\x04"), which identifies OOXML spreadsheets (.xlsx) by content
// rather than extension.
func isZIPPrefix(br *bufio.Reader) bool {
	head, err := br.Peek(4)
	if err != nil && len(head) < 4 {
		return false
	}
	return len(head) >= 4 && head[0] == 'P' && head[1] == 'K' && head[2] == 0x03 && head[3] == 0x04
}

type xlsxSource struct {
	dec     *xml.Decoder
	shared  []string
	width   int
	lastRow int
	done    bool
}

func (x *xlsxSource) setWidth(n int) { x.width = n }

type xlsxSheet struct {
	name   string
	relID  string
	target string
}

// openXLSX spools the workbook to a temp file, resolves the requested
// worksheet (or the first sheet when sheet is empty), loads the shared string
// table if present, and returns a streaming rowSource over the worksheet XML.
func openXLSX(ctx context.Context, r io.Reader, sheet string) (*xlsxSource, func(), error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	f, size, err := spoolXLSX(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	removeFile := func() {
		f.Close()
		os.Remove(f.Name())
	}

	zr, err := zip.NewReader(f, size)
	if err != nil {
		removeFile()
		return nil, nil, fmt.Errorf("malformed xlsx archive: %w", err)
	}

	targetPath, err := resolveXLSXSheet(zr, sheet)
	if err != nil {
		removeFile()
		return nil, nil, err
	}
	sheetFile := findXLSXFile(zr, targetPath)
	if sheetFile == nil {
		removeFile()
		return nil, nil, fmt.Errorf("xlsx worksheet %q is missing from archive", targetPath)
	}

	shared, err := readSharedStrings(ctx, findXLSXFile(zr, "xl/sharedStrings.xml"))
	if err != nil {
		removeFile()
		return nil, nil, err
	}

	rc, err := sheetFile.Open()
	if err != nil {
		removeFile()
		return nil, nil, fmt.Errorf("opening worksheet %q: %w", targetPath, err)
	}

	src := &xlsxSource{
		dec:    xml.NewDecoder(cancellableReader{ctx: ctx, r: io.LimitReader(rc, maxXLSXXMLBytes)}),
		shared: shared,
	}
	cleanup := func() {
		rc.Close()
		removeFile()
	}
	return src, cleanup, nil
}

func (x *xlsxSource) readRow() (record, error) {
	if x.done {
		return record{}, io.EOF
	}
	for {
		tok, err := x.dec.Token()
		if err == io.EOF {
			x.done = true
			return record{}, io.EOF
		}
		if err != nil {
			return record{}, fmt.Errorf("parsing xlsx worksheet: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "row" {
			continue
		}
		rec, empty, err := x.parseRow(start)
		if err != nil {
			return record{}, err
		}
		if empty {
			// Skip formatting-only rows with no cell values.
			continue
		}
		// Excel omits trailing empty cells in a row; pad up to the header width
		// once known so a blank trailing column is not reported as malformed.
		if x.width > 0 && len(rec.fields) < x.width {
			padded := make([]string, x.width)
			copy(padded, rec.fields)
			rec.fields = padded
		}
		return rec, nil
	}
}

func (x *xlsxSource) parseRow(start xml.StartElement) (record, bool, error) {
	rowNum := x.lastRow + 1
	if rAttr := attrLocal(start.Attr, "r"); rAttr != "" {
		if n, err := strconv.Atoi(rAttr); err == nil && n > 0 {
			rowNum = n
		}
	}
	x.lastRow = rowNum

	var cells []string
	nextCol := 0
	hasValue := false

	for {
		tok, err := x.dec.Token()
		if err != nil {
			return record{}, false, fmt.Errorf("parsing xlsx row %d: %w", rowNum, err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "c" {
				if err := x.dec.Skip(); err != nil {
					return record{}, false, err
				}
				continue
			}
			col := nextCol
			if ref := attrLocal(t.Attr, "r"); ref != "" {
				if idx, ok := colIndexFromRef(ref); ok {
					col = idx
				}
			}
			cellType := attrLocal(t.Attr, "t")
			val, err := x.parseCell(cellType)
			if err != nil {
				return record{}, false, fmt.Errorf("row %d: %w", rowNum, err)
			}
			if col >= len(cells) {
				grown := make([]string, col+1)
				copy(grown, cells)
				cells = grown
			}
			cells[col] = val
			if val != "" {
				hasValue = true
			}
			nextCol = col + 1

		case xml.EndElement:
			if t.Name.Local == "row" {
				return record{fields: cells, line: rowNum}, !hasValue, nil
			}
		}
	}
}

func (x *xlsxSource) parseCell(cellType string) (string, error) {
	var rawVal strings.Builder
	var inline strings.Builder
	inV := false
	inIS := false
	inT := false
	inPhonetic := false
	depth := 1

	for depth > 0 {
		tok, err := x.dec.Token()
		if err != nil {
			return "", fmt.Errorf("parsing xlsx cell: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch t.Name.Local {
			case "v":
				inV = true
			case "is":
				inIS = true
			case "rPh":
				inPhonetic = true
			case "t":
				if inIS && !inPhonetic {
					inT = true
				}
			}
		case xml.CharData:
			if inV {
				rawVal.Write(t)
			} else if inT {
				inline.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "v":
				inV = false
			case "is":
				inIS = false
			case "rPh":
				inPhonetic = false
			case "t":
				inT = false
			}
			depth--
		}
	}

	switch cellType {
	case "inlineStr":
		return inline.String(), nil
	case "s":
		s := strings.TrimSpace(rawVal.String())
		if s == "" {
			return "", nil
		}
		idx, err := strconv.Atoi(s)
		if err != nil || idx < 0 || idx >= len(x.shared) {
			return "", fmt.Errorf("shared string index %q is out of range (table has %d entries)", s, len(x.shared))
		}
		return x.shared[idx], nil
	case "b":
		switch strings.TrimSpace(rawVal.String()) {
		case "1":
			return "true", nil
		case "0":
			return "false", nil
		default:
			return rawVal.String(), nil
		}
	default:
		return rawVal.String(), nil
	}
}

func resolveXLSXSheet(zr *zip.Reader, want string) (string, error) {
	wbFile := findXLSXFile(zr, "xl/workbook.xml")
	if wbFile == nil {
		return "", fmt.Errorf("zip archive is not an xlsx workbook (missing xl/workbook.xml)")
	}
	sheets, err := parseWorkbookSheets(wbFile)
	if err != nil {
		return "", err
	}
	if len(sheets) == 0 {
		return "", fmt.Errorf("xlsx workbook declares no sheets")
	}
	rels, err := parseWorkbookRels(findXLSXFile(zr, "xl/_rels/workbook.xml.rels"))
	if err != nil {
		return "", err
	}
	for i := range sheets {
		if target, ok := rels[sheets[i].relID]; ok {
			sheets[i].target = normalizeXLSXPath(target)
		}
	}

	var chosen xlsxSheet
	if want == "" {
		chosen = sheets[0]
	} else {
		found := false
		names := make([]string, 0, len(sheets))
		for _, s := range sheets {
			names = append(names, s.name)
			if s.name == want {
				chosen = s
				found = true
				break
			}
		}
		if !found {
			return "", fmt.Errorf("sheet %q not found in xlsx workbook (available: %s)", want, strings.Join(names, ", "))
		}
	}
	if chosen.target == "" {
		return "", fmt.Errorf("xlsx sheet %q has no relationship target in xl/_rels/workbook.xml.rels", chosen.name)
	}
	return chosen.target, nil
}

func parseWorkbookSheets(zf *zip.File) ([]xlsxSheet, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("opening xl/workbook.xml: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxXLSXXMLBytes))
	var sheets []xlsxSheet
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return sheets, nil
		}
		if err != nil {
			return nil, fmt.Errorf("parsing xl/workbook.xml: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "sheet" {
			continue
		}
		sheets = append(sheets, xlsxSheet{
			name:  attrLocal(start.Attr, "name"),
			relID: attrLocal(start.Attr, "id"),
		})
	}
}

func parseWorkbookRels(zf *zip.File) (map[string]string, error) {
	out := map[string]string{}
	if zf == nil {
		return out, nil
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("opening xl/_rels/workbook.xml.rels: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(io.LimitReader(rc, maxXLSXXMLBytes))
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("parsing xl/_rels/workbook.xml.rels: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "Relationship" {
			continue
		}
		id := attrLocal(start.Attr, "Id")
		target := attrLocal(start.Attr, "Target")
		if id != "" && target != "" {
			out[id] = target
		}
	}
}

func readSharedStrings(ctx context.Context, zf *zip.File) ([]string, error) {
	if zf == nil {
		return nil, nil
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("opening xl/sharedStrings.xml: %w", err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(cancellableReader{ctx: ctx, r: io.LimitReader(rc, maxXLSXXMLBytes)})
	var out []string
	var cur strings.Builder
	inSI := false
	inT := false
	inPhonetic := false

	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, fmt.Errorf("parsing xl/sharedStrings.xml: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "si":
				inSI = true
				cur.Reset()
			case "rPh":
				inPhonetic = true
			case "t":
				if inSI && !inPhonetic {
					inT = true
				}
			}
		case xml.CharData:
			if inT {
				cur.Write(t)
			}
		case xml.EndElement:
			switch t.Name.Local {
			case "t":
				inT = false
			case "rPh":
				inPhonetic = false
			case "si":
				if inSI {
					out = append(out, cur.String())
					inSI = false
				}
			}
		}
	}
}

func findXLSXFile(zr *zip.Reader, name string) *zip.File {
	for _, f := range zr.File {
		if f.Name == name {
			return f
		}
	}
	return nil
}

func normalizeXLSXPath(target string) string {
	t := strings.TrimPrefix(strings.ReplaceAll(target, "\\", "/"), "/")
	if strings.HasPrefix(t, "xl/") {
		return path.Clean(t)
	}
	return path.Clean("xl/" + t)
}

func attrLocal(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// colIndexFromRef parses the column letters of an A1-style cell reference
// ("A1" -> 0, "Z2" -> 25, "AA10" -> 26).
func colIndexFromRef(ref string) (int, bool) {
	col := 0
	seen := false
	for i := 0; i < len(ref); i++ {
		c := ref[i]
		if c >= 'A' && c <= 'Z' {
			col = col*26 + int(c-'A'+1)
			seen = true
		} else if c >= 'a' && c <= 'z' {
			col = col*26 + int(c-'a'+1)
			seen = true
		} else {
			break
		}
	}
	if !seen {
		return 0, false
	}
	return col - 1, true
}

func spoolXLSX(ctx context.Context, r io.Reader) (*os.File, int64, error) {
	f, err := os.CreateTemp("", "alchemy-tabular-*.xlsx")
	if err != nil {
		return nil, 0, err
	}
	n, err := io.Copy(f, cancellableReader{ctx: ctx, r: r})
	if err != nil {
		f.Close()
		os.Remove(f.Name())
		if ctxErr := ctx.Err(); ctxErr != nil && errors.Is(err, ctxErr) {
			return nil, 0, ctxErr
		}
		return nil, 0, err
	}
	return f, n, nil
}

type cancellableReader struct {
	ctx context.Context
	r   io.Reader
}

func (c cancellableReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
