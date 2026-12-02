package gateway

import (
	"testing"

	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
)

// The page shows a record beside the passage it was read from, so the chunks
// it is sent are exactly the ones its drawn records cite: none missing, and
// none that would make the page's size the corpus's size.
func TestTheViewIsSentOnlyTheChunksItsRecordsCite(t *testing.T) {
	res := &alchemyv1.Result{
		Entities:  []*alchemyv1.Entity{{Id: "a", Provenance: &alchemyv1.Provenance{Chunk: 2}}},
		Relations: []*alchemyv1.Relation{{From: "a", To: "a", Provenance: &alchemyv1.Provenance{Chunk: 0}}},
	}
	chunks := []*alchemyv1.Chunk{{Index: 0, Text: "zero"}, {Index: 1, Text: "one"}, {Index: 2, Text: "two"}}

	got := citedChunks(chunks, res)

	if len(got) != 2 || got[0].GetText() != "zero" || got[1].GetText() != "two" {
		t.Fatalf("cited = %v, want chunks 0 and 2", got)
	}
}
