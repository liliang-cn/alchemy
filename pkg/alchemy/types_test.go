package alchemy

import (
	"encoding/json"
	"strings"
	"testing"
)

// A graph's counts split on this one question, so the answer belongs to the
// Producer rather than to each stage that has to ask it.
func TestDeterministicSaysWhetherAnythingWasInferred(t *testing.T) {
	for _, tc := range []struct {
		producer Producer
		want     bool
	}{
		{ProducerDDL, true},
		{ProducerGraphImport, true},
		{ProducerTabular, false},
		{ProducerLLMExtract, false},
	} {
		if got := tc.producer.Deterministic(); got != tc.want {
			t.Errorf("%q.Deterministic() = %v, want %v", tc.producer, got, tc.want)
		}
	}
}

// An unknown producer must not count as deterministic. A new producer added
// without a decision here would otherwise arrive claiming a machine read it.
func TestAnUnknownProducerIsNotDeterministic(t *testing.T) {
	if Producer("something-new").Deterministic() {
		t.Error(`Producer("something-new").Deterministic() = true; want false`)
	}
}

// Provenance must stay comparable (review.Ref embeds it as a map key), and
// unset optional fields must omit from JSON so existing digests do not drift.
func TestProvenanceQuoteComparableAndOmitEmpty(t *testing.T) {
	p1 := Provenance{Source: "doc.md", Chunk: 0, Producer: ProducerLLMExtract}
	p2 := Provenance{Source: "doc.md", Chunk: 0, Producer: ProducerLLMExtract, Quote: "Alice leads Ravel."}

	seen := map[Provenance]bool{p1: true, p2: true}
	if len(seen) != 2 {
		t.Fatalf("expected 2 distinct map entries, got %d", len(seen))
	}

	b1, err := json.Marshal(p1)
	if err != nil {
		t.Fatalf("marshal p1: %v", err)
	}
	if strings.Contains(string(b1), `"quote"`) {
		t.Fatalf("empty Quote must be omitted from JSON: %s", b1)
	}

	b2, err := json.Marshal(p2)
	if err != nil {
		t.Fatalf("marshal p2: %v", err)
	}
	if !strings.Contains(string(b2), `"quote":"Alice leads Ravel."`) {
		t.Fatalf("expected quote in JSON: %s", b2)
	}
}

func TestRelationValidityAndChunkLocatorAndKnownEntity(t *testing.T) {
	rEmpty := Relation{From: "a", To: "b", Type: "LEADS"}
	rDated := Relation{From: "a", To: "b", Type: "LEADS", ValidFrom: "2024-01-01", ValidTo: "2025-12-31"}
	if rEmpty.Identity() != rDated.Identity() {
		t.Fatal("ValidFrom/ValidTo must not alter Relation.Identity()")
	}
	bEmpty, err := json.Marshal(rEmpty)
	if err != nil {
		t.Fatalf("marshal rEmpty: %v", err)
	}
	if strings.Contains(string(bEmpty), "valid_from") || strings.Contains(string(bEmpty), "valid_to") {
		t.Fatalf("empty validity fields must omit from JSON: %s", bEmpty)
	}
	bDated, err := json.Marshal(rDated)
	if err != nil {
		t.Fatalf("marshal rDated: %v", err)
	}
	var gotRel Relation
	if err := json.Unmarshal(bDated, &gotRel); err != nil {
		t.Fatalf("unmarshal rDated: %v", err)
	}
	if gotRel.ValidFrom != "2024-01-01" || gotRel.ValidTo != "2025-12-31" {
		t.Fatalf("round-trip validity = (%q, %q)", gotRel.ValidFrom, gotRel.ValidTo)
	}

	cEmpty := Chunk{Index: 0, Text: "hi", Source: "a.pdf", Strategy: "fixed"}
	bChunkEmpty, _ := json.Marshal(cEmpty)
	if strings.Contains(string(bChunkEmpty), `"locator"`) {
		t.Fatalf("empty Locator must omit from JSON: %s", bChunkEmpty)
	}
	cLoc := Chunk{Index: 1, Text: "hi", Source: "a.pdf", Strategy: "page", Locator: "page 3"}
	bChunkLoc, _ := json.Marshal(cLoc)
	if !strings.Contains(string(bChunkLoc), `"locator":"page 3"`) {
		t.Fatalf("expected locator in JSON: %s", bChunkLoc)
	}

	ke := KnownEntity{Type: "Person", Name: "Ada Lovelace", Aliases: []string{"Ada"}}
	bKE, err := json.Marshal(ke)
	if err != nil {
		t.Fatalf("marshal KnownEntity: %v", err)
	}
	if strings.Contains(string(bKE), `"id"`) {
		t.Fatalf("empty KnownEntity.ID must omit from JSON: %s", bKE)
	}
	var gotKE KnownEntity
	if err := json.Unmarshal(bKE, &gotKE); err != nil {
		t.Fatalf("unmarshal KnownEntity: %v", err)
	}
	if gotKE.Type != "Person" || gotKE.Name != "Ada Lovelace" || len(gotKE.Aliases) != 1 || gotKE.Aliases[0] != "Ada" {
		t.Fatalf("round-trip KnownEntity = %+v", gotKE)
	}

	if ViolationUnverifiedQuote != "unverified_quote" {
		t.Fatalf("ViolationUnverifiedQuote = %q, want %q", ViolationUnverifiedQuote, "unverified_quote")
	}
}
