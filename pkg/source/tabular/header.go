package tabular

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// bom is the UTF-8 byte-order mark some exporters write. It is an encoding
// artefact rather than data: left in place it renames the first column to
// "\ufeffid", which then matches no mapping — a mapping made wrong by
// punctuation. Removing it loses nothing, so nothing is reported.
const bom = "\ufeff"

// maxAutoHeaderScan bounds how many leading non-empty rows AutoHeader inspects
// before choosing a header row, preserving bounded memory (§8.4).
const maxAutoHeaderScan = 15

// errEmptySource reports a table or worksheet with zero non-empty rows.
var errEmptySource = errors.New("the source has no header row")

func stripBOM(br *bufio.Reader) {
	if head, _ := br.Peek(len(bom)); string(head) == bom {
		_, _ = br.Discard(len(bom))
	}
}

// readHeader reads and checks the first record.
func readHeader(source string, src rowSource) ([]string, []alchemy.Violation, error) {
	head, _, vs, err := readHeaderWithOptions(source, src, 0, false, false)
	return head, vs, err
}

// readHeaderWithOptions locates and validates the header row according to
// headerRow and autoHeader. Any non-empty rows buffered past the chosen header
// during AutoHeader scanning are returned in pending so the caller replays them
// before streaming further from src.
func readHeaderWithOptions(source string, src rowSource, headerRow int, autoHeader bool, padXLSX bool) ([]string, []record, []alchemy.Violation, error) {
	if headerRow < 0 {
		return nil, nil, nil, fmt.Errorf("invalid HeaderRow %d: must be >= 0", headerRow)
	}
	if headerRow > 0 {
		seenAny := false
		for {
			rec, err := src.readRow()
			if err == io.EOF {
				if !seenAny {
					return nil, nil, nil, errEmptySource
				}
				return nil, nil, nil, fmt.Errorf("the source has no header row at line %d", headerRow)
			}
			if err != nil {
				return nil, nil, nil, err
			}
			seenAny = true
			if rec.line < headerRow {
				continue
			}
			head, vs, err := validateHeader(source, rec.fields)
			return head, nil, vs, err
		}
	}

	if !autoHeader {
		rec, err := src.readRow()
		if err == io.EOF {
			// "EOF" is a true description of an empty source and a useless one.
			return nil, nil, nil, errEmptySource
		}
		if err != nil {
			return nil, nil, nil, err
		}
		head, vs, err := validateHeader(source, rec.fields)
		return head, nil, vs, err
	}

	// AutoHeader: inspect up to maxAutoHeaderScan non-empty rows and pick the
	// first row that looks like a multi-column header rather than a 1-cell
	// title banner.
	var buf []record
	for len(buf) < maxAutoHeaderScan {
		rec, err := src.readRow()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, nil, err
		}
		// Copy fields because csv.Reader reuses the slice between Read calls.
		buf = append(buf, record{
			fields: append([]string(nil), rec.fields...),
			line:   rec.line,
		})
	}
	if len(buf) == 0 {
		return nil, nil, nil, errEmptySource
	}

	idx := pickAutoHeader(buf)
	head, vs, err := validateHeader(source, buf[idx].fields)
	if err != nil {
		return nil, nil, nil, err
	}
	pending := buf[idx+1:]
	if padXLSX && len(head) > 0 {
		for i := range pending {
			if len(pending[i].fields) < len(head) {
				padded := make([]string, len(head))
				copy(padded, pending[i].fields)
				pending[i].fields = padded
			}
		}
	}
	return head, pending, vs, nil
}

// validateHeader checks one candidate header record.
//
// Two failures are treated differently on purpose. A duplicated name makes
// every mapping that refers to it undecidable — "id" would mean whichever "id"
// came first, which is §2.1's failure exactly — so the table is refused. An
// empty name makes a column unreferenceable rather than ambiguous: no mapping
// can name it, nothing else in the table is affected, so the column is left out
// and the caller is told which one.
func validateHeader(source string, fields []string) ([]string, []alchemy.Violation, error) {
	head := make([]string, len(fields))
	for i, h := range fields {
		head[i] = strings.TrimSpace(strings.TrimPrefix(h, bom))
	}
	var vs []alchemy.Violation
	prov := alchemy.Provenance{Source: source, Chunk: -1, Producer: alchemy.ProducerTabular}
	seen := map[string]int{}
	for i, h := range head {
		if h == "" {
			vs = append(vs, violation(ViolationUnnamedColumn,
				fmt.Sprintf("%s column %d", source, i+1),
				fmt.Sprintf("column %d of the header has no name, so no mapping can refer to it; its values are left out", i+1),
				prov))
			continue
		}
		if first, dup := seen[h]; dup {
			return nil, nil, fmt.Errorf("the header names %q twice, at columns %d and %d; any mapping naming it would be decided by column order", h, first+1, i+1)
		}
		seen[h] = i
	}
	return head, vs, nil
}

// pickAutoHeader selects the first row in buf that looks like a multi-column
// header (at least 2 distinct, mostly non-numeric column labels) rather than a
// 1-cell title banner, a merged banner row, or a 2-cell key/value metadata row.
// Falls back to index 0 when no row qualifies (e.g. a 1-column table).
func pickAutoHeader(buf []record) int {
	maxCols := 0
	for _, r := range buf {
		if n := countNonEmptyCells(r.fields); n > maxCols {
			maxCols = n
		}
	}

	// Pass 1: strict check requiring width proportional to the table's maxCols.
	for i, r := range buf {
		if isHeaderCandidate(r.fields, maxCols, true) {
			return i
		}
	}
	// Pass 2: relaxed width check (still requires >= 2 distinct non-numeric labels).
	for i, r := range buf {
		if isHeaderCandidate(r.fields, maxCols, false) {
			return i
		}
	}
	return 0
}

func countNonEmptyCells(fields []string) int {
	n := 0
	for _, f := range fields {
		if strings.TrimSpace(strings.TrimPrefix(f, bom)) != "" {
			n++
		}
	}
	return n
}

func isHeaderCandidate(fields []string, maxCols int, checkWidth bool) bool {
	seen := map[string]bool{}
	nonEmpty := 0
	numeric := 0
	firstNonEmpty := ""
	for _, raw := range fields {
		s := strings.TrimSpace(strings.TrimPrefix(raw, bom))
		if s == "" {
			continue
		}
		if firstNonEmpty == "" {
			firstNonEmpty = s
		}
		if seen[s] {
			// Duplicate cell text (e.g. a merged title banner repeated across
			// columns) cannot be a valid header.
			return false
		}
		seen[s] = true
		nonEmpty++
		if looksNumeric(s) {
			numeric++
		}
	}
	if nonEmpty < 2 {
		return false
	}
	// Reject a 2-cell key/value metadata banner ("Project:", "Apollo") when
	// wider rows exist below it.
	if nonEmpty == 2 && maxCols > 2 && (strings.HasSuffix(firstNonEmpty, ":") || strings.HasSuffix(firstNonEmpty, "：")) {
		return false
	}
	if checkWidth && maxCols >= 3 && nonEmpty*2 < maxCols {
		return false
	}
	// Reject rows that are predominantly numeric values rather than labels.
	if numeric*2 > nonEmpty {
		return false
	}
	return true
}

func looksNumeric(s string) bool {
	cleaned := strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	cleaned = strings.TrimPrefix(cleaned, "$")
	cleaned = strings.TrimSuffix(cleaned, "%")
	if cleaned == "" {
		return false
	}
	_, err := strconv.ParseFloat(cleaned, 64)
	return err == nil
}

// columnIndex maps a name to its position. Unnamed columns are absent from it,
// which is how they stay out of the graph.
func columnIndex(head []string) map[string]int {
	index := map[string]int{}
	for i, h := range head {
		if h != "" {
			index[h] = i
		}
	}
	return index
}

// named is the header without its unnamed columns, for what the model is shown.
func named(head []string) []string {
	var out []string
	for _, h := range head {
		if h != "" {
			out = append(out, h)
		}
	}
	return out
}
