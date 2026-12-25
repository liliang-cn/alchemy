package tabular

import (
	"archive/zip"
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

// readSheetMerges scans a worksheet XML for <mergeCell ref="A2:A4"/> entries.
// Because OOXML places <mergeCells> after </sheetData>, scanning once before
// streaming rows keeps row reading streaming without buffering the sheet.
func readSheetMerges(ctx context.Context, zf *zip.File) ([]mergeRange, error) {
	rc, err := zf.Open()
	if err != nil {
		return nil, fmt.Errorf("opening worksheet %q for merged cells: %w", zf.Name, err)
	}
	defer rc.Close()

	dec := xml.NewDecoder(cancellableReader{ctx: ctx, r: io.LimitReader(rc, maxXLSXXMLBytes)})
	var merges []mergeRange
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return merges, nil
		}
		if err != nil {
			return nil, fmt.Errorf("parsing worksheet %q merged cells: %w", zf.Name, err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "mergeCell" {
			continue
		}
		if mr, ok := parseMergeRef(attrLocal(start.Attr, "ref")); ok {
			merges = append(merges, mr)
		}
	}
}

func parseMergeRef(ref string) (mergeRange, bool) {
	parts := strings.Split(strings.TrimSpace(ref), ":")
	if len(parts) != 2 {
		return mergeRange{}, false
	}
	c1, r1, ok1 := parseCellRef(parts[0])
	c2, r2, ok2 := parseCellRef(parts[1])
	if !ok1 || !ok2 {
		return mergeRange{}, false
	}
	if r1 > r2 {
		r1, r2 = r2, r1
	}
	if c1 > c2 {
		c1, c2 = c2, c1
	}
	return mergeRange{
		startRow: r1,
		endRow:   r2,
		startCol: c1,
		endCol:   c2,
	}, true
}

func parseCellRef(ref string) (col, row int, ok bool) {
	s := strings.ReplaceAll(strings.TrimSpace(ref), "$", "")
	i := 0
	for i < len(s) && ((s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= 'a' && s[i] <= 'z')) {
		i++
	}
	if i == 0 || i == len(s) {
		return 0, 0, false
	}
	col, ok = colIndexFromRef(s[:i])
	if !ok {
		return 0, 0, false
	}
	r, err := strconv.Atoi(s[i:])
	if err != nil || r <= 0 {
		return 0, 0, false
	}
	return col, r, true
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
