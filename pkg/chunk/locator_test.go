package chunk_test

import (
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/chunk"
)

func TestApplyLocatorsSingleAndMultiPageOverlap(t *testing.T) {
	spans := []chunk.PageSpan{
		{Locator: "page 1", Start: 0, End: 100},
		{Locator: "page 2", Start: 100, End: 200},
		{Locator: "page 3", Start: 200, End: 300},
	}
	chunks := []alchemy.Chunk{
		{Index: 0, Start: 0, End: 80},
		{Index: 1, Start: 80, End: 150},
		{Index: 2, Start: 150, End: 200},
		{Index: 3, Start: 50, End: 250},
		{Index: 4, Start: 300, End: 350, Locator: "existing"},
	}

	got := chunk.ApplyLocators(chunks, spans)
	want := []string{"page 1", "page 1..page 2", "page 2", "page 1..page 3", "existing"}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Locator != want[i] {
			t.Errorf("chunk %d locator = %q, want %q", i, got[i].Locator, want[i])
		}
	}
	// Must not mutate input chunks.
	if chunks[0].Locator != "" {
		t.Errorf("input chunk 0 was mutated to %q", chunks[0].Locator)
	}
}

func TestApplyLocatorsUnsortedAndDegenerateSpans(t *testing.T) {
	spans := []chunk.PageSpan{
		{Locator: "page 3", Start: 200, End: 300},
		{Locator: "", Start: 0, End: 300},
		{Locator: "bad", Start: 150, End: 150},
		{Locator: "page 2", Start: 100, End: 200},
	}
	chunks := []alchemy.Chunk{
		{Index: 0, Start: 120, End: 220},
		{Index: 1, Start: 100, End: 100},
	}
	got := chunk.ApplyLocators(chunks, spans)
	if got[0].Locator != "page 2..page 3" {
		t.Errorf("chunk 0 locator = %q, want %q", got[0].Locator, "page 2..page 3")
	}
	if got[1].Locator != "" {
		t.Errorf("empty chunk locator = %q, want empty", got[1].Locator)
	}
	if chunk.ApplyLocators(nil, spans) != nil {
		t.Error("nil chunks should return nil")
	}
}
