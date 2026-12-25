package verify_test

import (
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/ontology"
	"github.com/liliang-cn/alchemy/pkg/verify"
)

func TestInheritedAttributesFromSupers(t *testing.T) {
	v := ontology.Vocabulary{
		Entities: []ontology.EntityType{
			{Name: "Asset", Attributes: []string{"serial_no"}},
			{Name: "Machine", Supers: []string{"Asset"}, Attributes: []string{"power"}},
			{Name: "Press", Supers: []string{"Machine"}, Attributes: []string{"tonnage"}},
			{Name: "Sensor", Supers: []string{"Machine"}}, // inherits power + serial_no
			{Name: "UnconstrainedParent"},
			{Name: "UnconstrainedChild", Supers: []string{"UnconstrainedParent"}},
		},
	}

	got := verify.Check(verify.Input{
		Vocabulary: v,
		OntologyID: "factory@1",
		Entities: []alchemy.Entity{
			{
				ID:   "press:1",
				Type: "Press",
				Name: "Press 1",
				Attributes: map[string]any{
					"tonnage":   500,
					"power":     "120kW",
					"serial_no": "SN-01",
					"mystery":   "nope",
				},
				Provenance: fromPDF,
			},
			{
				ID:         "sensor:1",
				Type:       "Sensor",
				Name:       "Temp Sensor",
				Attributes: map[string]any{"power": "5W", "bogus": true},
				Provenance: fromPDF,
			},
			{
				ID:         "u:1",
				Type:       "UnconstrainedChild",
				Name:       "Anything",
				Attributes: map[string]any{"whatever": "allowed"},
				Provenance: fromPDF,
			},
		},
	})

	if len(got.Violations) != 2 {
		t.Fatalf("violations = %+v, want exactly 2 (mystery on Press, bogus on Sensor)", got.Violations)
	}
	if got.Violations[0].Kind != alchemy.ViolationUnknownAttribute || got.Violations[0].Subject != "press:1" {
		t.Errorf("violation 0 = %+v", got.Violations[0])
	}
	for _, want := range []string{"mystery", "tonnage", "power", "serial_no"} {
		if !strings.Contains(got.Violations[0].Detail, want) {
			t.Errorf("detail %q should mention %q", got.Violations[0].Detail, want)
		}
	}
	if got.Violations[1].Kind != alchemy.ViolationUnknownAttribute || got.Violations[1].Subject != "sensor:1" {
		t.Errorf("violation 1 = %+v", got.Violations[1])
	}
	if !strings.Contains(got.Violations[1].Detail, "bogus") {
		t.Errorf("detail %q should mention bogus", got.Violations[1].Detail)
	}
}

func TestCJKDuplicateDetectionAndGuards(t *testing.T) {
	v := ontology.Vocabulary{
		Entities: []ontology.EntityType{{Name: "Equipment"}},
	}

	t.Run("leading and trailing CJK affixes", func(t *testing.T) {
		got := verify.Check(verify.Input{
			Vocabulary: v,
			OntologyID: "factory@1",
			Entities: []alchemy.Entity{
				entity("Equipment", "热锻压机", 0),
				entity("Equipment", "1号热锻压机", 1),
				entity("Equipment", "热锻压机设备", 2),
			},
		})
		if len(got.Duplicates) != 2 {
			t.Fatalf("duplicates = %+v, want 2", got.Duplicates)
		}
		if got.Duplicates[0].Signal != alchemy.DuplicateNameAffix {
			t.Errorf("signal 0 = %q, want %q", got.Duplicates[0].Signal, alchemy.DuplicateNameAffix)
		}
		if !strings.Contains(got.Duplicates[0].Detail, `the leading "1号"`) {
			t.Errorf("detail 0 = %q, want leading 1号", got.Duplicates[0].Detail)
		}
		if !strings.Contains(got.Duplicates[1].Detail, `the trailing "设备"`) {
			t.Errorf("detail 1 = %q, want trailing 设备", got.Duplicates[1].Detail)
		}
	})

	t.Run("numbered peer and ASCII boundary guards", func(t *testing.T) {
		got := verify.Check(verify.Input{
			Vocabulary: v,
			OntologyID: "factory@1",
			Entities: []alchemy.Entity{
				entity("Equipment", "1号压机", 0),
				entity("Equipment", "2号压机", 1),
				entity("Equipment", "压机1", 2),
				entity("Equipment", "压机10", 3),
				entity("Equipment", "10号压机", 4),
				entity("Equipment", "0号压机", 5),
				entity("Equipment", "cnc压机", 6),
				entity("Equipment", "nc压机", 7),
				entity("Equipment", "机", 8), // 1 rune: too short to be a CJK stem
			},
		})
		if len(got.Duplicates) != 0 {
			t.Fatalf("duplicates = %+v, want none", got.Duplicates)
		}
	})
}

func TestKnownEntitiesGroundingDuplicates(t *testing.T) {
	v := ontology.Vocabulary{
		Entities: []ontology.EntityType{{Name: "Organization"}, {Name: "Equipment"}},
	}
	known := []alchemy.KnownEntity{
		{ID: "org:northgate", Type: "Organization", Name: "Northgate", Aliases: []string{"NG", "Northgate Labs"}},
		{ID: "org:acme", Type: "Organization", Name: "Acme"},
		{ID: "org:same", Type: "Organization", Name: "SameCo"},
		{ID: "eq:press", Type: "Equipment", Name: "热锻压机"},
		{ID: "eq:furnace-full", Type: "Equipment", Name: "连续加热炉"},
	}

	got := verify.Check(verify.Input{
		Vocabulary:    v,
		OntologyID:    "factory@1",
		KnownEntities: known,
		Entities: []alchemy.Entity{
			// Exact same ID as known -> no duplicate.
			{ID: "org:same", Type: "Organization", Name: "SameCo", Provenance: prose(0)},
			// Folded name matches known alias -> DuplicateAlias.
			entity("Organization", "NG", 1),
			// Folded alias matches known name -> DuplicateAlias.
			{ID: "organization:apex", Type: "Organization", Name: "Apex", Aliases: []string{"Acme"}, Provenance: prose(2)},
			// Same folded name with different ID -> DuplicateNameAcrossProducers.
			entity("Organization", "Northgate", 3),
			// Extracted is CJK affix extension of known -> DuplicateNameAffix.
			entity("Equipment", "1号热锻压机", 4),
			// Known is CJK affix extension of extracted -> DuplicateNameAffix.
			entity("Equipment", "加热炉", 5),
		},
	})

	wantSignals := map[string]alchemy.DuplicateSignal{
		"org:northgate ~ organization:ng":        alchemy.DuplicateAlias,
		"org:acme ~ organization:apex":           alchemy.DuplicateAlias,
		"org:northgate ~ organization:northgate": alchemy.DuplicateNameAcrossProducers,
		"eq:press ~ equipment:1号热锻压机":           alchemy.DuplicateNameAffix,
		"equipment:加热炉 ~ eq:furnace-full":       alchemy.DuplicateNameAffix,
	}
	if len(got.Duplicates) != len(wantSignals) {
		t.Fatalf("duplicates (%d) = %+v, want %d", len(got.Duplicates), got.Duplicates, len(wantSignals))
	}
	for _, d := range got.Duplicates {
		want, ok := wantSignals[d.Subject]
		if !ok {
			t.Errorf("unexpected duplicate subject %q (signal %q)", d.Subject, d.Signal)
			continue
		}
		if d.Signal != want {
			t.Errorf("subject %q signal = %q, want %q", d.Subject, d.Signal, want)
		}
		if d.Left.ID == "org:northgate" || d.Left.ID == "org:acme" || d.Left.ID == "eq:press" {
			if d.Left.Provenance.Producer != alchemy.ProducerGraphImport || d.Left.Provenance.Source != "known_entities" {
				t.Errorf("known Left provenance = %+v, want graph-import / known_entities", d.Left.Provenance)
			}
		}
	}
}

func TestTemporalCardinalityDisjointAndOverlapping(t *testing.T) {
	t.Run("disjoint date intervals do not conflict", func(t *testing.T) {
		got := northgate(t, people("person:ada", "person:bruno"), []alchemy.Relation{
			{From: "person:ada", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2024-01-01", ValidTo: "2024-12-31", Provenance: fromPDF},
			{From: "person:bruno", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2025-01-01", Provenance: fromCorrection},
		})
		if cs := cardinalities(got.Conflicts); len(cs) != 0 {
			t.Fatalf("disjoint intervals produced cardinality conflicts: %+v", cs)
		}
	})

	t.Run("disjoint year and month intervals do not conflict", func(t *testing.T) {
		got := northgate(t, people("person:ada", "person:bruno", "person:dana"), []alchemy.Relation{
			{From: "person:ada", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2020", ValidTo: "2022", Provenance: fromPDF},
			{From: "person:bruno", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2023-01", ValidTo: "2023-06", Provenance: fromCorrection},
			{From: "person:dana", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2023-07-01T00:00:00Z", Provenance: fromOtherPDF},
		})
		if cs := cardinalities(got.Conflicts); len(cs) != 0 {
			t.Fatalf("disjoint periods produced cardinality conflicts: %+v", cs)
		}
	})

	t.Run("overlapping temporal intervals conflict against the overlapping period", func(t *testing.T) {
		got := northgate(t, people("person:ada", "person:bruno", "person:dana"), []alchemy.Relation{
			{From: "person:ada", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2020-01-01", ValidTo: "2021-12-31", Provenance: fromPDF},
			{From: "person:bruno", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2022-01-01", ValidTo: "2024-06", Provenance: fromCorrection},
			{From: "person:dana", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2024-06-15", ValidTo: "2025-12-31", Provenance: fromOtherPDF},
		})
		cs := cardinalities(got.Conflicts)
		if len(cs) != 1 {
			t.Fatalf("cardinality conflicts = %+v, want exactly 1 (dana overlapping bruno)", cs)
		}
		if cs[0].Left.About.From != "person:bruno" || cs[0].Right.About.From != "person:dana" {
			t.Errorf("conflict paired %s with %s, want bruno with dana", cs[0].Left.About.From, cs[0].Right.About.From)
		}
	})

	t.Run("timeless relation still conflicts with dated relation", func(t *testing.T) {
		got := northgate(t, people("person:ada", "person:bruno"), []alchemy.Relation{
			{From: "person:ada", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", ValidFrom: "2024-01-01", ValidTo: "2024-12-31", Provenance: fromPDF},
			{From: "person:bruno", To: "org:northgate", Type: "CHIEF_TECHNOLOGY_OFFICER_OF", Provenance: fromCorrection},
		})
		if cs := cardinalities(got.Conflicts); len(cs) != 1 {
			t.Fatalf("cardinality conflicts = %+v, want 1", cs)
		}
	})
}

func TestDeterministicQuoteVerification(t *testing.T) {
	chunks := []alchemy.Chunk{
		{Index: 0, Source: "spec.md", Text: "The   Hot Forging Press\noperates at 1200 tons and links to Furnace A."},
	}
	v := ontology.Vocabulary{
		Entities:  []ontology.EntityType{{Name: "Equipment"}},
		Relations: []ontology.RelationType{{Name: "FEEDS", From: []string{"Equipment"}, To: []string{"Equipment"}}},
	}

	got := verify.Check(verify.Input{
		Vocabulary: v,
		OntologyID: "factory@1",
		Chunks:     chunks,
		Entities: []alchemy.Entity{
			{
				ID: "equipment:press", Type: "Equipment", Name: "Hot Forging Press",
				Provenance: alchemy.Provenance{
					Source: "spec.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract,
					// Differs in case and whitespace — should verify cleanly.
					Quote: "hot forging press operates at 1200 tons",
				},
			},
			{
				ID: "equipment:furnace", Type: "Equipment", Name: "Furnace A",
				Provenance: alchemy.Provenance{
					Source: "spec.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract,
					// Fabricated quote — must emit ViolationUnverifiedQuote.
					Quote: "Furnace A runs at 9000 degrees",
				},
			},
			{
				ID: "equipment:noquote", Type: "Equipment", Name: "No Quote",
				Provenance: alchemy.Provenance{Source: "spec.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract},
			},
		},
		Relations: []alchemy.Relation{
			{
				From: "equipment:press", To: "equipment:furnace", Type: "FEEDS",
				Provenance: alchemy.Provenance{
					Source: "spec.md", Chunk: 0, Producer: alchemy.ProducerLLMExtract,
					Quote: "totally invented relation quote",
				},
			},
		},
	})

	if len(got.Violations) != 2 {
		t.Fatalf("violations = %+v, want 2 unverified_quote violations", got.Violations)
	}
	if got.Violations[0].Kind != alchemy.ViolationUnverifiedQuote || got.Violations[0].Subject != "equipment:furnace" || got.Violations[0].About.Kind != alchemy.RefEntity {
		t.Errorf("violation 0 = %+v", got.Violations[0])
	}
	if got.Violations[1].Kind != alchemy.ViolationUnverifiedQuote || got.Violations[1].Subject != "equipment:press -[FEEDS]-> equipment:furnace" || got.Violations[1].About.Kind != alchemy.RefRelation {
		t.Errorf("violation 1 = %+v", got.Violations[1])
	}
	if len(got.Proposals) != 0 {
		t.Errorf("unverified_quote must not generate ontology proposals, got %+v", got.Proposals)
	}
}
