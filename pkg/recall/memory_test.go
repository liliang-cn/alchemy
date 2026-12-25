package recall_test

import (
	"context"
	"errors"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/recall"
)

func TestFromResultCoversAllEightPrimitives(t *testing.T) {
	res := alchemy.Result{
		Job: "job-1",
		Entities: []alchemy.Entity{
			{
				ID:         "person:alice",
				Type:       "Person",
				Name:       "Alice Chen",
				Aliases:    []string{"Alice"},
				Attributes: map[string]any{"role": "Principal Architect"},
				Provenance: alchemy.Provenance{Source: "team.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract},
			},
			{
				ID:         "svc:alchemy",
				Type:       "Service",
				Name:       "alchemy-svc",
				Provenance: alchemy.Provenance{Source: "topo.json", Chunk: -1, Producer: alchemy.ProducerGraphImport},
			},
		},
		Relations: []alchemy.Relation{
			{
				From:       "person:alice",
				To:         "svc:alchemy",
				Type:       "OWNS",
				ValidFrom:  "2024-01-01",
				ValidTo:    "2026-12-31",
				Provenance: alchemy.Provenance{Source: "topo.json", Chunk: -1, Producer: alchemy.ProducerGraphImport, Quote: "Alice Chen owns alchemy-svc."},
			},
		},
		Chunks: []alchemy.Chunk{
			{Index: 0, Source: "team.md", Locator: "page 1", Text: "Alice Chen leads Core Storage.", Start: 0, End: 30},
		},
		Duplicates: []alchemy.Duplicate{
			{
				Signal:  alchemy.DuplicateNameAffix,
				Subject: "Alice ~ Alice Chen",
				Detail:  "Possible same person across team.md and memo.md",
				Left:    alchemy.DuplicateSide{ID: "person:a1", Name: "Alice"},
				Right:   alchemy.DuplicateSide{ID: "person:alice", Name: "Alice Chen"},
			},
		},
	}

	ctx := context.Background()
	r := recall.FromResult("demo", res)

	types, err := r.Types(ctx, "demo")
	if err != nil || len(types) != 2 || types[0].Type != "Person" || types[1].Type != "Service" {
		t.Fatalf("Types = %+v, err=%v", types, err)
	}

	found, err := r.Find(ctx, "demo", "alice", 10)
	if err != nil || found.Total != 1 || len(found.Nodes) != 1 || found.Nodes[0].ID != "person:alice" {
		t.Fatalf("Find = %+v, err=%v", found, err)
	}

	ofType, err := r.OfType(ctx, "demo", "Service", 10)
	if err != nil || ofType.Total != 1 || ofType.Nodes[0].ID != "svc:alchemy" {
		t.Fatalf("OfType = %+v, err=%v", ofType, err)
	}

	desc, err := r.Describe(ctx, "demo", "person:alice")
	if err != nil || desc.Name != "Alice Chen" || desc.Attributes["role"] != "Principal Architect" {
		t.Fatalf("Describe = %+v, err=%v", desc, err)
	}

	claims, err := r.Claims(ctx, "demo", "person:alice")
	if err != nil || len(claims) != 1 || !claims[0].Stated || claims[0].To != "alchemy-svc" {
		t.Fatalf("Claims = %+v, err=%v", claims, err)
	}
	if claims[0].Quote != "Alice Chen owns alchemy-svc." || claims[0].ValidFrom != "2024-01-01" || claims[0].ValidTo != "2026-12-31" {
		t.Fatalf("Claims metadata = %+v, want quote and temporal bounds", claims[0])
	}

	contrib, err := r.Contributions(ctx, "demo", "person:alice")
	if err != nil || !contrib.Joined() || len(contrib.Contributors) != 2 {
		t.Fatalf("Contributions = %+v, err=%v", contrib, err)
	}

	cit, err := r.Cite(ctx, "demo", "team.md", 0)
	if err != nil || cit.Text != "Alice Chen leads Core Storage." || cit.Locator != "page 1" {
		t.Fatalf("Cite = %+v, err=%v", cit, err)
	}
	if _, err := r.Cite(ctx, "demo", "topo.json", -1); !errors.Is(err, recall.ErrNoChunk) {
		t.Fatalf("Cite(-1) err = %v, want ErrNoChunk", err)
	}
	if _, err := r.Cite(ctx, "demo", "team.md", 99); !errors.Is(err, recall.ErrNoCitation) {
		t.Fatalf("Cite(99) err = %v, want ErrNoCitation", err)
	}
	if _, err := r.Cite(ctx, "wrong-load", "team.md", 0); !errors.Is(err, recall.ErrNoLoad) {
		t.Fatalf("Cite(wrong-load) err = %v, want ErrNoLoad", err)
	}

	qs, err := r.Unanswered(ctx, "demo", "alice")
	if err != nil || len(qs) != 1 || qs[0].Subject != "Alice ~ Alice Chen" {
		t.Fatalf("Unanswered = %+v, err=%v", qs, err)
	}
}
