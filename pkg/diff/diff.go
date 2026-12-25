// Package diff compares two alchemy.Result snapshots and produces a
// deterministic delta of added, removed, and changed entities and relations.
package diff

import (
	"fmt"
	"reflect"
	"sort"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// FieldChange records one changed field on an entity between base and head.
type FieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

// EntityChange records all changes on one entity whose ID appears in both
// base and head results.
type EntityChange struct {
	ID      string        `json:"id"`
	Type    string        `json:"type"`
	Name    string        `json:"name"`
	Fields  []string      `json:"fields"`
	Changes []FieldChange `json:"changes"`
}

// Summary counts entity and relation changes between base and head.
type Summary struct {
	AddedEntities    int `json:"added_entities"`
	RemovedEntities  int `json:"removed_entities"`
	ChangedEntities  int `json:"changed_entities"`
	AddedRelations   int `json:"added_relations"`
	RemovedRelations int `json:"removed_relations"`
}

// Result is the deterministic entity and relation delta between two
// alchemy.Result snapshots.
type Result struct {
	BaseJob          string             `json:"base_job,omitempty"`
	HeadJob          string             `json:"head_job,omitempty"`
	Summary          Summary            `json:"summary"`
	AddedEntities    []alchemy.Entity   `json:"added_entities"`
	RemovedEntities  []alchemy.Entity   `json:"removed_entities"`
	ChangedEntities  []EntityChange     `json:"changed_entities"`
	AddedRelations   []alchemy.Relation `json:"added_relations"`
	RemovedRelations []alchemy.Relation `json:"removed_relations"`
}

type relKey struct {
	Type      string
	From      string
	To        string
	Key       string
	ValidFrom string
	ValidTo   string
}

func keyOf(r alchemy.Relation) relKey {
	return relKey{
		Type:      r.Type,
		From:      r.From,
		To:        r.To,
		Key:       r.Key,
		ValidFrom: r.ValidFrom,
		ValidTo:   r.ValidTo,
	}
}

func lessRelKey(a, b relKey) bool {
	if a.Type != b.Type {
		return a.Type < b.Type
	}
	if a.From != b.From {
		return a.From < b.From
	}
	if a.To != b.To {
		return a.To < b.To
	}
	if a.Key != b.Key {
		return a.Key < b.Key
	}
	if a.ValidFrom != b.ValidFrom {
		return a.ValidFrom < b.ValidFrom
	}
	return a.ValidTo < b.ValidTo
}

func equalStrings(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func equalAttrs(a, b map[string]any) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

// Compare computes the deterministic delta from base to head. Entities are
// matched by ID and compared across type, name, aliases, and attributes.
// Relations are matched by (Type, From, To, Key, ValidFrom, ValidTo).
func Compare(baseJob, headJob string, base, head alchemy.Result) *Result {
	baseEnts := make(map[string]alchemy.Entity, len(base.Entities))
	for _, e := range base.Entities {
		baseEnts[e.ID] = e
	}
	headEnts := make(map[string]alchemy.Entity, len(head.Entities))
	for _, e := range head.Entities {
		headEnts[e.ID] = e
	}

	out := &Result{
		BaseJob:          baseJob,
		HeadJob:          headJob,
		AddedEntities:    []alchemy.Entity{},
		RemovedEntities:  []alchemy.Entity{},
		ChangedEntities:  []EntityChange{},
		AddedRelations:   []alchemy.Relation{},
		RemovedRelations: []alchemy.Relation{},
	}

	for id, he := range headEnts {
		be, ok := baseEnts[id]
		if !ok {
			out.AddedEntities = append(out.AddedEntities, he)
			continue
		}
		var fields []string
		var changes []FieldChange
		if be.Type != he.Type {
			fields = append(fields, fmt.Sprintf("type %q -> %q", be.Type, he.Type))
			changes = append(changes, FieldChange{Field: "type", Before: be.Type, After: he.Type})
		}
		if be.Name != he.Name {
			fields = append(fields, fmt.Sprintf("name %q -> %q", be.Name, he.Name))
			changes = append(changes, FieldChange{Field: "name", Before: be.Name, After: he.Name})
		}
		if !equalStrings(be.Aliases, he.Aliases) {
			fields = append(fields, "aliases")
			changes = append(changes, FieldChange{Field: "aliases", Before: be.Aliases, After: he.Aliases})
		}
		if !equalAttrs(be.Attributes, he.Attributes) {
			fields = append(fields, "attributes")
			changes = append(changes, FieldChange{Field: "attributes", Before: be.Attributes, After: he.Attributes})
		}
		if len(changes) > 0 {
			out.ChangedEntities = append(out.ChangedEntities, EntityChange{
				ID:      id,
				Type:    he.Type,
				Name:    he.Name,
				Fields:  fields,
				Changes: changes,
			})
		}
	}
	for id, be := range baseEnts {
		if _, ok := headEnts[id]; !ok {
			out.RemovedEntities = append(out.RemovedEntities, be)
		}
	}

	baseRels := make(map[relKey]alchemy.Relation, len(base.Relations))
	for _, r := range base.Relations {
		baseRels[keyOf(r)] = r
	}
	headRels := make(map[relKey]alchemy.Relation, len(head.Relations))
	for _, r := range head.Relations {
		headRels[keyOf(r)] = r
	}
	for k, hr := range headRels {
		if _, ok := baseRels[k]; !ok {
			out.AddedRelations = append(out.AddedRelations, hr)
		}
	}
	for k, br := range baseRels {
		if _, ok := headRels[k]; !ok {
			out.RemovedRelations = append(out.RemovedRelations, br)
		}
	}

	sort.Slice(out.AddedEntities, func(i, j int) bool { return out.AddedEntities[i].ID < out.AddedEntities[j].ID })
	sort.Slice(out.RemovedEntities, func(i, j int) bool { return out.RemovedEntities[i].ID < out.RemovedEntities[j].ID })
	sort.Slice(out.ChangedEntities, func(i, j int) bool { return out.ChangedEntities[i].ID < out.ChangedEntities[j].ID })
	sort.Slice(out.AddedRelations, func(i, j int) bool { return lessRelKey(keyOf(out.AddedRelations[i]), keyOf(out.AddedRelations[j])) })
	sort.Slice(out.RemovedRelations, func(i, j int) bool { return lessRelKey(keyOf(out.RemovedRelations[i]), keyOf(out.RemovedRelations[j])) })

	out.Summary = Summary{
		AddedEntities:    len(out.AddedEntities),
		RemovedEntities:  len(out.RemovedEntities),
		ChangedEntities:  len(out.ChangedEntities),
		AddedRelations:   len(out.AddedRelations),
		RemovedRelations: len(out.RemovedRelations),
	}
	return out
}
