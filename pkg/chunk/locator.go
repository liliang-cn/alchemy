package chunk

import (
	"sort"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// PageSpan maps a half-open byte range [Start, End) of source text to a
// human-readable locator such as "page 2" or "sheet Summary".
type PageSpan struct {
	Locator string
	Start   int
	End     int
}

// ApplyLocators stamps Chunk.Locator on each chunk whose [Start, End) byte
// span overlaps one or more PageSpans (e.g. "page 2" or "page 2..page 3").
//
// It returns a new slice without mutating the caller's chunks or spans. Chunks
// that do not overlap any valid span keep their existing Locator.
func ApplyLocators(chunks []alchemy.Chunk, spans []PageSpan) []alchemy.Chunk {
	if len(chunks) == 0 {
		return nil
	}
	out := make([]alchemy.Chunk, len(chunks))
	copy(out, chunks)
	if len(spans) == 0 {
		return out
	}

	valid := make([]PageSpan, 0, len(spans))
	for _, s := range spans {
		if s.Locator == "" || s.End <= s.Start {
			continue
		}
		valid = append(valid, s)
	}
	if len(valid) == 0 {
		return out
	}
	sort.SliceStable(valid, func(i, j int) bool {
		if valid[i].Start != valid[j].Start {
			return valid[i].Start < valid[j].Start
		}
		return valid[i].End < valid[j].End
	})

	for i := range out {
		c := &out[i]
		if c.End <= c.Start {
			continue
		}
		var first, last string
		for _, s := range valid {
			if s.Start >= c.End {
				break
			}
			if c.Start < s.End && s.Start < c.End {
				if first == "" {
					first = s.Locator
				}
				last = s.Locator
			}
		}
		if first == "" {
			continue
		}
		if first == last {
			c.Locator = first
		} else {
			c.Locator = first + ".." + last
		}
	}
	return out
}
