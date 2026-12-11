package extract

import (
	"context"
	"sync"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/ontology"
)

type captureSchemaLLM struct {
	mu   sync.Mutex
	reqs []alchemy.LLMRequest
}

func (c *captureSchemaLLM) Name() string { return "capture-llm" }

func (c *captureSchemaLLM) Complete(_ context.Context, req alchemy.LLMRequest) (alchemy.LLMResponse, error) {
	c.mu.Lock()
	c.reqs = append(c.reqs, req)
	c.mu.Unlock()
	return alchemy.LLMResponse{Text: `{"entities":[],"relations":[],"guesses":[]}`}, nil
}

func TestExtractSuppliesJSONSchemaOnLLMRequest(t *testing.T) {
	llm := &captureSchemaLLM{}
	chunks := []alchemy.Chunk{{Index: 0, Source: "doc.md", Text: "Alice owns Ravel."}}
	opts := Options{
		LLM:        llm,
		OntologyID: "team@1",
		Vocabulary: ontology.Vocabulary{
			Entities:  []ontology.EntityType{{Name: "Person"}, {Name: "Service"}},
			Relations: []ontology.RelationType{{Name: "OWNS", From: []string{"Person"}, To: []string{"Service"}}},
		},
	}

	if _, err := Extract(context.Background(), chunks, opts); err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if len(llm.reqs) != 1 {
		t.Fatalf("calls = %d, want 1", len(llm.reqs))
	}
	req := llm.reqs[0]
	if !req.JSON {
		t.Error("expected req.JSON = true")
	}
	if req.JSONSchema == nil {
		t.Fatal("expected req.JSONSchema to be populated")
	}
	if req.JSONSchema.Name != "alchemy_extraction" {
		t.Errorf("JSONSchema.Name = %q, want alchemy_extraction", req.JSONSchema.Name)
	}
	if req.JSONSchema.Schema == nil {
		t.Error("JSONSchema.Schema is nil")
	}
}
