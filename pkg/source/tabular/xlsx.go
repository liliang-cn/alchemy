package tabular

import (
	"archive/zip"
	"bufio"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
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

type mergeRange struct {
	startRow int
	endRow   int
	startCol int
	endCol   int
	val      string
}

type xlsxSource struct {
	dec     *xml.Decoder
	shared  []string
	merges  []mergeRange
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

type xlsxWorkbook struct {
	zr     *zip.Reader
	shared []string
	sheets []xlsxSheet
	multi  bool
}

// openXLSXWorkbook spools the workbook once, loads its shared string table, and
// resolves all requested worksheets in workbook order.
func openXLSXWorkbook(ctx context.Context, r io.Reader, sheet string) (*xlsxWorkbook, func(), error) {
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

	sheets, multi, err := resolveXLSXSheets(zr, sheet)
	if err != nil {
		removeFile()
		return nil, nil, err
	}

	shared, err := readSharedStrings(ctx, findXLSXFile(zr, "xl/sharedStrings.xml"))
	if err != nil {
		removeFile()
		return nil, nil, err
	}

	return &xlsxWorkbook{
		zr:     zr,
		shared: shared,
		sheets: sheets,
		multi:  multi,
	}, removeFile, nil
}

// openSheet opens one resolved worksheet for streaming row reads. When
// fillMerged is true, it first scans the worksheet for <mergeCells> ranges so
// top-left values can be propagated as rows stream past.
func (wb *xlsxWorkbook) openSheet(ctx context.Context, sheet xlsxSheet, fillMerged bool) (*xlsxSource, func(), error) {
	sheetFile := findXLSXFile(wb.zr, sheet.target)
	if sheetFile == nil {
		return nil, nil, fmt.Errorf("xlsx worksheet %q is missing from archive", sheet.target)
	}

	var merges []mergeRange
	if fillMerged {
		var err error
		merges, err = readSheetMerges(ctx, sheetFile)
		if err != nil {
			return nil, nil, err
		}
	}

	rc, err := sheetFile.Open()
	if err != nil {
		return nil, nil, fmt.Errorf("opening worksheet %q: %w", sheet.target, err)
	}
	src := &xlsxSource{
		dec:    xml.NewDecoder(cancellableReader{ctx: ctx, r: io.LimitReader(rc, maxXLSXXMLBytes)}),
		shared: wb.shared,
		merges: merges,
	}
	return src, func() { rc.Close() }, nil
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
				if len(x.merges) > 0 {
					cells, hasValue = x.applyMerges(rowNum, cells, hasValue)
				}
				return record{fields: cells, line: rowNum}, !hasValue, nil
			}
		}
	}
}

// applyMerges captures top-left values on each merge's start row and propagates
// them across all rows and columns covered by that merge range.
func (x *xlsxSource) applyMerges(rowNum int, cells []string, hasValue bool) ([]string, bool) {
	for i := range x.merges {
		m := &x.merges[i]
		if rowNum > m.endRow {
			m.val = ""
			continue
		}
		if rowNum < m.startRow {
			continue
		}
		if rowNum == m.startRow && m.startCol < len(cells) {
			m.val = cells[m.startCol]
		}
		if m.val == "" {
			continue
		}
		if m.endCol >= len(cells) {
			grown := make([]string, m.endCol+1)
			copy(grown, cells)
			cells = grown
		}
		for col := m.startCol; col <= m.endCol; col++ {
			if cells[col] == "" {
				cells[col] = m.val
				hasValue = true
			}
		}
	}
	return cells, hasValue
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

func resolveXLSXSheets(zr *zip.Reader, want string) ([]xlsxSheet, bool, error) {
	wbFile := findXLSXFile(zr, "xl/workbook.xml")
	if wbFile == nil {
		return nil, false, fmt.Errorf("zip archive is not an xlsx workbook (missing xl/workbook.xml)")
	}
	sheets, err := parseWorkbookSheets(wbFile)
	if err != nil {
		return nil, false, err
	}
	if len(sheets) == 0 {
		return nil, false, fmt.Errorf("xlsx workbook declares no sheets")
	}
	rels, err := parseWorkbookRels(findXLSXFile(zr, "xl/_rels/workbook.xml.rels"))
	if err != nil {
		return nil, false, err
	}
	for i := range sheets {
		if target, ok := rels[sheets[i].relID]; ok {
			sheets[i].target = normalizeXLSXPath(target)
		}
	}

	names := make([]string, 0, len(sheets))
	byName := make(map[string]xlsxSheet, len(sheets))
	for _, s := range sheets {
		names = append(names, s.name)
		byName[s.name] = s
	}

	trimmed := strings.TrimSpace(want)
	var chosen []xlsxSheet
	multi := false

	switch {
	case trimmed == "":
		chosen = []xlsxSheet{sheets[0]}
	case trimmed == "*":
		multi = true
		chosen = sheets
	case strings.Contains(trimmed, ","):
		multi = true
		wanted := map[string]bool{}
		for _, part := range strings.Split(trimmed, ",") {
			name := strings.TrimSpace(part)
			if name == "" {
				continue
			}
			if _, ok := byName[name]; !ok {
				return nil, false, fmt.Errorf("sheet %q not found in xlsx workbook (available: %s)", name, strings.Join(names, ", "))
			}
			wanted[name] = true
		}
		if len(wanted) == 0 {
			return nil, false, fmt.Errorf("sheet selector %q names no worksheets", want)
		}
		// Preserve workbook order.
		for _, s := range sheets {
			if wanted[s.name] {
				chosen = append(chosen, s)
			}
		}
	default:
		s, ok := byName[want]
		if !ok {
			return nil, false, fmt.Errorf("sheet %q not found in xlsx workbook (available: %s)", want, strings.Join(names, ", "))
		}
		chosen = []xlsxSheet{s}
	}

	for _, s := range chosen {
		if s.target == "" {
			return nil, false, fmt.Errorf("xlsx sheet %q has no relationship target in xl/_rels/workbook.xml.rels", s.name)
		}
	}
	return chosen, multi, nil
}
