package extract

import (
	"fmt"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/ontology"
)

// baseIndex indexes a prior alchemy.Result by chunk text so unchanged chunks
// can be reused directly without calling the LLM.
type baseIndex struct {
	exactByText   map[string]int
	trimmedByText map[string]int
	entities      map[int][]alchemy.Entity
	relations     map[int][]alchemy.Relation
	entityTypes   map[string]string
	ontologies    map[string]bool
	models        map[string]bool
}

func newBaseIndex(res *alchemy.Result) *baseIndex {
	if res == nil || len(res.Chunks) == 0 {
		return nil
	}
	// Answers to another prompt are answers to another question. A result from
	// before the version was recorded does not say, and is taken as it is.
	if res.PromptVersion != "" && res.PromptVersion != PromptVersion {
		return nil
	}
	unread := make(map[string]bool, len(res.Unread))
	for _, u := range res.Unread {
		unread[u.Source+"\x00"+u.Locator] = true
	}

	idx := &baseIndex{
		exactByText:   make(map[string]int, len(res.Chunks)),
		trimmedByText: make(map[string]int, len(res.Chunks)),
		entities:      make(map[int][]alchemy.Entity),
		relations:     make(map[int][]alchemy.Relation),
		entityTypes:   make(map[string]string, len(res.Entities)),
		ontologies:    make(map[string]bool),
		models:        make(map[string]bool),
	}
	// The records alone cannot say who read a base in which nothing was found.
	for _, c := range res.ModelCalls {
		if c.Stage == stage && c.Model != "" {
			idx.models[c.Model] = true
		}
	}
	for _, c := range res.Chunks {
		loc := fmt.Sprintf("chunk %d (bytes %d-%d)", c.Index, c.Start, c.End)
		if unread[c.Source+"\x00"+loc] {
			continue
		}
		if _, seen := idx.exactByText[c.Text]; !seen {
			idx.exactByText[c.Text] = c.Index
		}
		trimmed := strings.TrimSpace(c.Text)
		if trimmed != "" {
			if _, seen := idx.trimmedByText[trimmed]; !seen {
				idx.trimmedByText[trimmed] = c.Index
			}
		}
	}
	for _, e := range res.Entities {
		if _, seen := idx.entityTypes[e.ID]; !seen {
			idx.entityTypes[e.ID] = e.Type
		}
		if e.Provenance.Ontology != "" {
			idx.ontologies[e.Provenance.Ontology] = true
		}
		if e.Provenance.Model != "" {
			idx.models[e.Provenance.Model] = true
		}
		if e.Provenance.Chunk >= 0 {
			idx.entities[e.Provenance.Chunk] = append(idx.entities[e.Provenance.Chunk], e)
		}
	}
	for _, r := range res.Relations {
		if r.Provenance.Ontology != "" {
			idx.ontologies[r.Provenance.Ontology] = true
		}
		if r.Provenance.Model != "" {
			idx.models[r.Provenance.Model] = true
		}
		if r.Provenance.Chunk >= 0 {
			idx.relations[r.Provenance.Chunk] = append(idx.relations[r.Provenance.Chunk], r)
		}
	}
	return idx
}

// reuse answers a chunk from the base. An answer is only reused for the model
// that gave it: a caller who names another model is asking for its reading,
// and would otherwise get the old one with nothing saying so. A base that does
// not name its model is taken at its word, as it is for the ontology.
func (b *baseIndex) reuse(c alchemy.Chunk, opts Options) (chunkOutcome, bool) {
	baseIdx, ok := b.exactByText[c.Text]
	if !ok {
		baseIdx, ok = b.trimmedByText[strings.TrimSpace(c.Text)]
		if !ok {
			return chunkOutcome{}, false
		}
	}
	baseEnts := b.entities[baseIdx]
	baseRels := b.relations[baseIdx]

	model := opts.LLM.Name()
	for _, e := range baseEnts {
		if m := e.Provenance.Model; m != "" && m != model {
			return chunkOutcome{}, false
		}
	}
	for _, r := range baseRels {
		if m := r.Provenance.Model; m != "" && m != model {
			return chunkOutcome{}, false
		}
	}

	if len(baseEnts) == 0 && len(baseRels) == 0 {
		if len(b.models) > 0 && !b.models[model] {
			return chunkOutcome{}, false
		}
		// An empty base chunk is reusable when the base result shares this
		// ontology (or recorded none) or when cross-ontology reuse is enabled.
		if !opts.ReuseAcrossOntology && len(b.ontologies) > 0 && !b.ontologies[opts.OntologyID] {
			return chunkOutcome{}, false
		}
		return chunkOutcome{chunk: c}, true
	}

	sameOntology := true
	for _, e := range baseEnts {
		if e.Provenance.Ontology != opts.OntologyID {
			sameOntology = false
			break
		}
	}
	if sameOntology {
		for _, r := range baseRels {
			if r.Provenance.Ontology != opts.OntologyID {
				sameOntology = false
				break
			}
		}
	}
	if !sameOntology {
		if !opts.ReuseAcrossOntology || !b.validInVocab(baseEnts, baseRels, opts.Vocabulary) {
			return chunkOutcome{}, false
		}
	}

	out := chunkOutcome{chunk: c}
	if len(baseEnts) > 0 {
		out.entities = make([]alchemy.Entity, len(baseEnts))
		for i, e := range baseEnts {
			cp := e
			cp.Attributes = copyAttributes(e.Attributes)
			if len(e.Aliases) > 0 {
				cp.Aliases = append([]string(nil), e.Aliases...)
			}
			cp.Provenance.Source = c.Source
			cp.Provenance.Chunk = c.Index
			out.entities[i] = cp
		}
	}
	if len(baseRels) > 0 {
		out.relations = make([]alchemy.Relation, len(baseRels))
		for i, r := range baseRels {
			cp := r
			cp.Attributes = copyAttributes(r.Attributes)
			cp.Provenance.Source = c.Source
			cp.Provenance.Chunk = c.Index
			out.relations[i] = cp
		}
	}
	return out, true
}

func (b *baseIndex) validInVocab(ents []alchemy.Entity, rels []alchemy.Relation, v ontology.Vocabulary) bool {
	for _, e := range ents {
		canon, ok := v.CanonicalEntity(e.Type)
		if !ok {
			return false
		}
		if len(e.Attributes) > 0 {
			eff := v.EffectiveAttributes(canon)
			if len(eff) > 0 {
				allowed := make(map[string]bool, len(eff))
				for _, a := range eff {
					allowed[foldKey(a)] = true
				}
				for k := range e.Attributes {
					if alchemy.ReservedAttribute(k) {
						continue
					}
					if !allowed[foldKey(k)] {
						return false
					}
				}
			}
		}
	}
	for _, r := range rels {
		if _, ok := v.CanonicalRelation(r.Type); !ok {
			return false
		}
		fromType := b.resolveEntityType(r.From, v)
		toType := b.resolveEntityType(r.To, v)
		if fromType != "" && toType != "" {
			if ok, _ := v.AllowsRelation(r.Type, fromType, toType); !ok {
				return false
			}
		}
	}
	return true
}

func (b *baseIndex) resolveEntityType(id string, v ontology.Vocabulary) string {
	if t, ok := b.entityTypes[id]; ok {
		return t
	}
	if prefix, _, ok := strings.Cut(id, idSeparator); ok && prefix != "" {
		if canon, ok := v.CanonicalEntity(prefix); ok {
			return canon
		}
	}
	return ""
}
