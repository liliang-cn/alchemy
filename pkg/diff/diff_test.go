package diff_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/diff"
)

func TestCompareIdenticalResults(t *testing.T) {
	base := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "e1", Type: "Person", Name: "Ada", Aliases: nil, Attributes: nil},
		},
		Relations: []alchemy.Relation{
			{From: "e1", To: "e2", Type: "LEADS", Key: "k1", ValidFrom: "2024-01-01"},
		},
	}
	// Empty non-nil Aliases/Attributes must compare equal to nil.
	head := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "e1", Type: "Person", Name: "Ada", Aliases: []string{}, Attributes: map[string]any{}},
		},
		Relations: []alchemy.Relation{
			{From: "e1", To: "e2", Type: "LEADS", Key: "k1", ValidFrom: "2024-01-01"},
		},
	}

	got := diff.Compare("job-1", "job-2", base, head)
	if got.BaseJob != "job-1" || got.HeadJob != "job-2" {
		t.Fatalf("jobs = (%q, %q), want (job-1, job-2)", got.BaseJob, got.HeadJob)
	}
	if got.Summary != (diff.Summary{}) {
		t.Fatalf("Summary = %+v, want zero", got.Summary)
	}
	// Slices should serialize as JSON arrays [], never null.
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(b), ":null") {
		t.Fatalf("diff JSON contains null slices: %s", b)
	}
}

func TestCompareEntitiesAndDeterministicOrder(t *testing.T) {
	base := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "e3", Type: "Service", Name: "Legacy"},
			{ID: "e2", Type: "Person", Name: "Bob", Aliases: []string{"Bobby"}, Attributes: map[string]any{"role": "eng"}},
			{ID: "e1", Type: "Service", Name: "OldName", Attributes: map[string]any{"tier": float64(1)}},
			{ID: "e0", Type: "Node", Name: "RemovedFirst"},
		},
	}
	head := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "e5", Type: "Service", Name: "AddedSecond"},
			{ID: "e4", Type: "Service", Name: "AddedFirst"},
			{ID: "e2", Type: "Engineer", Name: "Robert", Aliases: []string{"Bob", "Rob"}, Attributes: map[string]any{"role": "staff"}},
			{ID: "e1", Type: "Service", Name: "OldName", Attributes: map[string]any{"tier": float64(2)}},
		},
	}

	got := diff.Compare("", "", base, head)

	if got.Summary != (diff.Summary{
		AddedEntities:   2,
		RemovedEntities: 2,
		ChangedEntities: 2,
	}) {
		t.Fatalf("Summary = %+v", got.Summary)
	}

	if got.AddedEntities[0].ID != "e4" || got.AddedEntities[1].ID != "e5" {
		t.Fatalf("AddedEntities order = %v, want [e4, e5]", []string{got.AddedEntities[0].ID, got.AddedEntities[1].ID})
	}
	if got.RemovedEntities[0].ID != "e0" || got.RemovedEntities[1].ID != "e3" {
		t.Fatalf("RemovedEntities order = %v, want [e0, e3]", []string{got.RemovedEntities[0].ID, got.RemovedEntities[1].ID})
	}
	if got.ChangedEntities[0].ID != "e1" || got.ChangedEntities[1].ID != "e2" {
		t.Fatalf("ChangedEntities order = %v, want [e1, e2]", []string{got.ChangedEntities[0].ID, got.ChangedEntities[1].ID})
	}

	// e1: only attributes changed
	c1 := got.ChangedEntities[0]
	if !reflect.DeepEqual(c1.Fields, []string{"attributes"}) {
		t.Errorf("e1.Fields = %v, want [attributes]", c1.Fields)
	}
	if len(c1.Changes) != 1 || c1.Changes[0].Field != "attributes" {
		t.Errorf("e1.Changes = %+v", c1.Changes)
	}

	// e2: type, name, aliases, attributes all changed
	c2 := got.ChangedEntities[1]
	wantFields := []string{
		`type "Person" -> "Engineer"`,
		`name "Bob" -> "Robert"`,
		"aliases",
		"attributes",
	}
	if !reflect.DeepEqual(c2.Fields, wantFields) {
		t.Errorf("e2.Fields = %v, want %v", c2.Fields, wantFields)
	}
	if c2.Type != "Engineer" || c2.Name != "Robert" {
		t.Errorf("e2 header = (%q, %q), want (Engineer, Robert)", c2.Type, c2.Name)
	}
	if len(c2.Changes) != 4 {
		t.Fatalf("len(e2.Changes) = %d, want 4", len(c2.Changes))
	}
	if c2.Changes[0] != (diff.FieldChange{Field: "type", Before: "Person", After: "Engineer"}) {
		t.Errorf("e2 type change = %+v", c2.Changes[0])
	}
	if c2.Changes[1] != (diff.FieldChange{Field: "name", Before: "Bob", After: "Robert"}) {
		t.Errorf("e2 name change = %+v", c2.Changes[1])
	}
	if c2.Changes[2].Field != "aliases" || !reflect.DeepEqual(c2.Changes[2].Before, []string{"Bobby"}) || !reflect.DeepEqual(c2.Changes[2].After, []string{"Bob", "Rob"}) {
		t.Errorf("e2 aliases change = %+v", c2.Changes[2])
	}
	if c2.Changes[3].Field != "attributes" {
		t.Errorf("e2 attributes change = %+v", c2.Changes[3])
	}
}

func TestCompareRelationsIdentityIncludesKeyAndValidity(t *testing.T) {
	base := alchemy.Result{
		Relations: []alchemy.Relation{
			// Unchanged parallel edge (Key="fk_1")
			{From: "t1", To: "t2", Type: "REFERENCES", Key: "fk_1"},
			// Removed parallel edge (Key="fk_2")
			{From: "t1", To: "t2", Type: "REFERENCES", Key: "fk_2"},
			// Relation whose ValidTo changes -> removed old, added new
			{From: "p1", To: "c1", Type: "CTO_OF", ValidFrom: "2020-01-01"},
		},
	}
	head := alchemy.Result{
		Relations: []alchemy.Relation{
			{From: "t1", To: "t2", Type: "REFERENCES", Key: "fk_1"},
			{From: "t1", To: "t2", Type: "REFERENCES", Key: "fk_3"},
			{From: "p1", To: "c1", Type: "CTO_OF", ValidFrom: "2020-01-01", ValidTo: "2025-06-01"},
		},
	}

	got := diff.Compare("b", "h", base, head)
	if got.Summary.AddedRelations != 2 || got.Summary.RemovedRelations != 2 {
		t.Fatalf("Summary = %+v, want +2/-2 relations", got.Summary)
	}

	// Sorted deterministically by (Type, From, To, Key, ValidFrom, ValidTo): CTO_OF before REFERENCES.
	if got.AddedRelations[0].Type != "CTO_OF" || got.AddedRelations[0].ValidTo != "2025-06-01" {
		t.Errorf("AddedRelations[0] = %+v", got.AddedRelations[0])
	}
	if got.AddedRelations[1].Type != "REFERENCES" || got.AddedRelations[1].Key != "fk_3" {
		t.Errorf("AddedRelations[1] = %+v", got.AddedRelations[1])
	}
	if got.RemovedRelations[0].Type != "CTO_OF" || got.RemovedRelations[0].ValidTo != "" {
		t.Errorf("RemovedRelations[0] = %+v", got.RemovedRelations[0])
	}
	if got.RemovedRelations[1].Type != "REFERENCES" || got.RemovedRelations[1].Key != "fk_2" {
		t.Errorf("RemovedRelations[1] = %+v", got.RemovedRelations[1])
	}
}
