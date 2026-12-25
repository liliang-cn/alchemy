package extract

import (
	"context"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/cache"
	"github.com/liliang-cn/alchemy/pkg/ontology"
)

func TestPromptIncludesQuoteTemporalAndKnownEntitiesWhenPresent(t *testing.T) {
	v := testVocab()
	plain := systemPromptFor(v, nil, nil)
	for _, want := range []string{"quote", "valid_from", "valid_to"} {
		if !strings.Contains(plain, want) {
			t.Errorf("system prompt should mention %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "Known entities already in the graph") {
		t.Errorf("empty KnownEntities must render nothing:\n%s", plain)
	}

	grounded := systemPromptFor(v, nil, []alchemy.KnownEntity{
		{ID: "cluster:superai", Type: "Cluster", Name: "SuperAI", Aliases: []string{"SAI"}},
	})
	for _, want := range []string{"Known entities already in the graph", "[Cluster] SuperAI", "aliases: SAI", "id: cluster:superai"} {
		if !strings.Contains(grounded, want) {
			t.Errorf("grounded prompt should contain %q:\n%s", want, grounded)
		}
	}
}

func TestParseAndAssemblePopulatesAliasesQuoteAndTemporalFields(t *testing.T) {
	llm := &fakeLLM{
		name: "m",
		replies: map[int]string{
			0: `{
				"entities": [
					{"type":"Cluster","name":"SuperAI","aliases":["SAI","SuperAI"],"quote":"SuperAI (SAI) ran on node-a in 2024.","confidence":0.9},
					{"type":"Node","name":"node-a","quote":"ran on node-a"}
				],
				"relations": [
					{"type":"DEPLOYED_ON","from":"SuperAI","from_type":"Cluster","to":"node-a","to_type":"Node",
					 "valid_from":"2024-01-01","valid_to":"2024-12-31","quote":"SuperAI (SAI) ran on node-a in 2024.","confidence":0.85}
				]
			}`,
			1: `{
				"entities": [
					{"type":"Cluster","name":"SuperAI","aliases":["Super AI","sai"]}
				],
				"relations": [
					{"type":"DEPLOYED_ON","from":"SuperAI","from_type":"Cluster","to":"node-a","to_type":"Node",
					 "valid_from":"2025-01-01","quote":"SuperAI returned to node-a in 2025."}
				]
			}`,
		},
	}

	store := cache.NewMemory(16)
	opts := testOptions(llm)
	opts.Cache = store
	chunks := testChunks("SuperAI (SAI) ran on node-a in 2024.", "SuperAI returned to node-a in 2025.")
	got, err := Extract(context.Background(), chunks, opts)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}

	if len(got.Entities) != 2 {
		t.Fatalf("entities = %+v, want 2", got.Entities)
	}
	ent := got.Entities[0]
	if ent.Provenance.Quote != "SuperAI (SAI) ran on node-a in 2024." {
		t.Errorf("entity quote = %q", ent.Provenance.Quote)
	}
	if len(ent.Aliases) != 2 || ent.Aliases[0] != "SAI" || ent.Aliases[1] != "Super AI" {
		t.Errorf("entity aliases = %q, want [SAI, Super AI]", ent.Aliases)
	}

	if len(got.Relations) != 2 {
		t.Fatalf("relations = %+v, want 2 distinct temporal intervals", got.Relations)
	}
	r0, r1 := got.Relations[0], got.Relations[1]
	if r0.ValidFrom != "2024-01-01" || r0.ValidTo != "2024-12-31" || r0.Provenance.Quote != "SuperAI (SAI) ran on node-a in 2024." {
		t.Errorf("rel 0 = %+v", r0)
	}
	if r1.ValidFrom != "2025-01-01" || r1.ValidTo != "" || r1.Provenance.Quote != "SuperAI returned to node-a in 2025." {
		t.Errorf("rel 1 = %+v", r1)
	}

	// Verify cached replay preserves Provenance.Quote too.
	reOpts := testOptions(&refusingLLM{name: "m", t: t})
	reOpts.Cache = store
	cached, err := Extract(context.Background(), chunks, reOpts)
	if err != nil {
		t.Fatalf("cached Extract: %v", err)
	}
	if cached.Entities[0].Provenance.Quote != ent.Provenance.Quote {
		t.Errorf("cached entity quote = %q, want %q", cached.Entities[0].Provenance.Quote, ent.Provenance.Quote)
	}
	if cached.Relations[0].Provenance.Quote != r0.Provenance.Quote {
		t.Errorf("cached relation quote = %q, want %q", cached.Relations[0].Provenance.Quote, r0.Provenance.Quote)
	}
}

func TestIncrementalBaseReuseSkipsUnchangedChunksAndRemapsProvenance(t *testing.T) {
	base := &alchemy.Result{
		Chunks: []alchemy.Chunk{
			{Index: 0, Source: "v1.md", Text: "SuperAI is a cluster.", Strategy: "paragraph"},
			{Index: 1, Source: "v1.md", Text: "node-a is a node.", Strategy: "paragraph"},
		},
		Entities: []alchemy.Entity{
			{
				ID: "cluster:superai", Type: "Cluster", Name: "SuperAI",
				Attributes: map[string]any{"region": "eu"},
				Aliases:    []string{"SAI"},
				Provenance: alchemy.Provenance{Source: "v1.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract, Model: "m", Ontology: "sds@3", Quote: "SuperAI is a cluster."},
			},
			{
				ID: "node:node-a", Type: "Node", Name: "node-a",
				Provenance: alchemy.Provenance{Source: "v1.md", Chunk: 1, Producer: alchemy.ProducerLLMExtract, Model: "m", Ontology: "sds@3"},
			},
		},
		Relations: []alchemy.Relation{
			{
				From: "cluster:superai", To: "node:node-a", Type: "DEPLOYED_ON",
				ValidFrom:  "2024-01-01",
				Provenance: alchemy.Provenance{Source: "v1.md", Chunk: 1, Producer: alchemy.ProducerLLMExtract, Model: "m", Ontology: "sds@3"},
			},
		},
	}

	// New document inserts a new chunk at index 0, keeps chunk 0 at index 1,
	// and modifies the last chunk at index 2.
	chunks := []alchemy.Chunk{
		{Index: 0, Source: "v2.md", Text: "Intro paragraph with node-b.", Strategy: "paragraph"},
		{Index: 1, Source: "v2.md", Text: "SuperAI is a cluster.", Strategy: "paragraph"},
		{Index: 2, Source: "v2.md", Text: "node-a was replaced by node-c.", Strategy: "paragraph"},
	}

	// Only chunks 0 and 2 have replies; calling the LLM for chunk 1 would fail!
	llm := &fakeLLM{
		name: "m",
		replies: map[int]string{
			0: `{"entities":[{"type":"Node","name":"node-b"}],"relations":[]}`,
			2: `{"entities":[{"type":"Node","name":"node-c"}],"relations":[{"type":"DEPLOYED_ON","from":"SuperAI","from_type":"Cluster","to":"node-c","to_type":"Node"}]}`,
		},
	}
	opts := testOptions(llm)
	opts.Base = base

	got, err := Extract(context.Background(), chunks, opts)
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(llm.requests()) != 2 {
		t.Fatalf("LLM called %d times, want 2 (chunk 1 should be reused from Base)", len(llm.requests()))
	}
	if len(got.ModelCalls) != 1 || got.ModelCalls[0].Calls != 2 {
		t.Fatalf("ModelCalls = %+v, want 2 calls", got.ModelCalls)
	}

	var superai *alchemy.Entity
	for i := range got.Entities {
		if got.Entities[i].ID == "cluster:superai" {
			superai = &got.Entities[i]
			break
		}
	}
	if superai == nil {
		t.Fatalf("reused entity cluster:superai missing from %+v", got.Entities)
	}
	if superai.Provenance.Source != "v2.md" || superai.Provenance.Chunk != 1 {
		t.Errorf("reused provenance = %+v, want Source=v2.md Chunk=1", superai.Provenance)
	}
	if superai.Provenance.Quote != "SuperAI is a cluster." {
		t.Errorf("reused quote = %q, want preserved quote", superai.Provenance.Quote)
	}
	// Ensure base slice was not mutated.
	if base.Entities[0].Provenance.Source != "v1.md" || base.Entities[0].Provenance.Chunk != 0 {
		t.Errorf("base entity provenance was mutated: %+v", base.Entities[0].Provenance)
	}
}

// Naming another model asks for its reading. Both chunks are asked about again:
// the one the old model found something in, and the one it found empty.
func TestBaseReuseIsForTheModelThatReadIt(t *testing.T) {
	chunks := []alchemy.Chunk{
		{Index: 0, Source: "v1.md", Text: "SuperAI is a cluster.", Strategy: "paragraph"},
		{Index: 1, Source: "v1.md", Text: "Nothing of note.", Strategy: "paragraph"},
	}
	replies := map[int]string{
		0: `{"entities":[{"type":"Cluster","name":"SuperAI"}],"relations":[]}`,
		1: `{"entities":[],"relations":[]}`,
	}
	first := testOptions(&fakeLLM{name: "old", replies: replies})
	got, err := Extract(context.Background(), chunks, first)
	if err != nil {
		t.Fatal(err)
	}
	base := &alchemy.Result{Chunks: chunks, Entities: got.Entities, Relations: got.Relations, ModelCalls: got.ModelCalls}
	for name, want := range map[string]int{"old": 0, "new": 2} {
		llm := &fakeLLM{name: name, replies: replies}
		opts := testOptions(llm)
		opts.Base = base
		if _, err := Extract(context.Background(), chunks, opts); err != nil {
			t.Fatal(err)
		}
		if n := len(llm.requests()); n != want {
			t.Errorf("%s: %d calls, want %d", name, n, want)
		}
	}
	// The same model, asked with another version of the prompt.
	old := *base
	old.PromptVersion = "extract/1"
	again := testOptions(&fakeLLM{name: "old", replies: replies})
	again.Base = &old
	if _, err := Extract(context.Background(), chunks, again); err != nil {
		t.Fatal(err)
	}
	if n := len(again.LLM.(*fakeLLM).requests()); n != 2 {
		t.Errorf("another prompt's answers were reused: %d calls, want 2", n)
	}
	// A base in which nothing was found still names its model in its calls.
	llm := &fakeLLM{name: "new", replies: map[int]string{0: replies[1]}}
	opts := testOptions(llm)
	opts.Base = &alchemy.Result{Chunks: chunks[1:], ModelCalls: []alchemy.ModelCall{{Model: "old", Stage: stage, Calls: 1}}}
	if _, err := Extract(context.Background(), []alchemy.Chunk{{Index: 0, Source: "v1.md", Text: "Nothing of note.", Strategy: "paragraph"}}, opts); err != nil {
		t.Fatal(err)
	}
	if n := len(llm.requests()); n != 1 {
		t.Errorf("an empty base was reused for another model: %d calls, want 1", n)
	}
}

func TestIncrementalBaseReuseAcrossOntology(t *testing.T) {
	base := &alchemy.Result{
		Chunks: []alchemy.Chunk{
			{Index: 0, Source: "v1.md", Text: "SuperAI is a cluster.", Strategy: "paragraph"},
			{Index: 1, Source: "v1.md", Text: "Legacy widget chunk.", Strategy: "paragraph"},
		},
		Entities: []alchemy.Entity{
			{
				ID: "cluster:superai", Type: "Cluster", Name: "SuperAI",
				Attributes: map[string]any{"region": "eu"},
				Provenance: alchemy.Provenance{Source: "v1.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract, Ontology: "sds@2"},
			},
			{
				ID: "widget:w1", Type: "Widget", Name: "W1",
				Provenance: alchemy.Provenance{Source: "v1.md", Chunk: 1, Producer: alchemy.ProducerLLMExtract, Ontology: "sds@2"},
			},
		},
	}

	v := ontology.Vocabulary{
		Entities: []ontology.EntityType{
			{Name: "Infra", Attributes: []string{"region"}},
			{Name: "Cluster", Supers: []string{"Infra"}},
			{Name: "Node"},
		},
	}
	chunks := []alchemy.Chunk{
		{Index: 0, Source: "v2.md", Text: "SuperAI is a cluster.", Strategy: "paragraph"},
		{Index: 1, Source: "v2.md", Text: "Legacy widget chunk.", Strategy: "paragraph"},
	}

	t.Run("disabled by default when ontology differs", func(t *testing.T) {
		llm := &fakeLLM{
			name: "m",
			replies: map[int]string{
				0: `{"entities":[{"type":"Cluster","name":"SuperAI"}],"relations":[]}`,
				1: `{"entities":[],"relations":[]}`,
			},
		}
		_, err := Extract(context.Background(), chunks, Options{
			LLM: llm, Vocabulary: v, OntologyID: "sds@3", Base: base,
		})
		if err != nil {
			t.Fatalf("Extract: %v", err)
		}
		if len(llm.requests()) != 2 {
			t.Fatalf("calls = %d, want 2 when ReuseAcrossOntology is false", len(llm.requests()))
		}
	})

	t.Run("reuses valid chunks and re-extracts invalid chunks when enabled", func(t *testing.T) {
		llm := &fakeLLM{
			name: "m",
			replies: map[int]string{
				// Only chunk 1 (Widget not in v) should be called!
				1: `{"entities":[{"type":"Node","name":"W1"}],"relations":[]}`,
			},
		}
		got, err := Extract(context.Background(), chunks, Options{
			LLM: llm, Vocabulary: v, OntologyID: "sds@3", Base: base, ReuseAcrossOntology: true,
		})
		if err != nil {
			t.Fatalf("Extract: %v", err)
		}
		if len(llm.requests()) != 1 {
			t.Fatalf("calls = %d, want 1 (chunk 0 valid via inherited attr, chunk 1 invalid Widget)", len(llm.requests()))
		}
		if len(got.Entities) != 2 {
			t.Fatalf("entities = %+v, want 2", got.Entities)
		}
	})
}
