package recall

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// FromResult builds an immutable, concurrency-safe in-memory Reader over one
// alchemy.Result under load.
//
// This lets any Go agent, CLI harness, or zero-DB MCP server ask the eight
// recall questions directly against a local JSON graph or a live job result
// without provisioning a graph database first.
func FromResult(load string, res alchemy.Result) Reader {
	if load == "" {
		if res.Job != "" {
			load = res.Job
		} else {
			load = "local"
		}
	}
	entities := make(map[string]alchemy.Entity, len(res.Entities))
	ordered := make([]alchemy.Entity, 0, len(res.Entities))
	for _, e := range res.Entities {
		if _, dup := entities[e.ID]; dup {
			continue
		}
		entities[e.ID] = e
		ordered = append(ordered, e)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].Name != ordered[j].Name {
			return ordered[i].Name < ordered[j].Name
		}
		return ordered[i].ID < ordered[j].ID
	})

	chunks := make(map[chunkKey]alchemy.Chunk, len(res.Chunks))
	for _, c := range res.Chunks {
		chunks[chunkKey{source: c.Source, index: c.Index}] = c
	}

	rels := append([]alchemy.Relation(nil), res.Relations...)
	dups := append([]alchemy.Duplicate(nil), res.Duplicates...)

	return &resultReader{
		load:     load,
		entities: entities,
		ordered:  ordered,
		rels:     rels,
		chunks:   chunks,
		dups:     dups,
	}
}

type chunkKey struct {
	source string
	index  int
}

type resultReader struct {
	load     string
	entities map[string]alchemy.Entity
	ordered  []alchemy.Entity
	rels     []alchemy.Relation
	chunks   map[chunkKey]alchemy.Chunk
	dups     []alchemy.Duplicate
}

func (r *resultReader) Find(_ context.Context, load, name string, limit int) (Found, error) {
	if limit <= 0 {
		return Found{}, fmt.Errorf("recall: limit must be positive, got %d", limit)
	}
	if load != r.load {
		return Found{}, nil
	}
	needle := strings.ToLower(name)
	var all []Node
	for _, e := range r.ordered {
		if needle == "" || strings.Contains(strings.ToLower(e.Name), needle) {
			all = append(all, Node{ID: e.ID, Type: e.Type, Name: e.Name})
		}
	}
	total := len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	return Found{Nodes: all, Total: total}, nil
}

func (r *resultReader) Claims(_ context.Context, load, id string) ([]Claim, error) {
	if load != r.load {
		return nil, nil
	}
	nameOf := func(eid string) string {
		if e, ok := r.entities[eid]; ok && e.Name != "" {
			return e.Name
		}
		return eid
	}
	var out []Claim
	for _, rel := range r.rels {
		if rel.From != id && rel.To != id {
			continue
		}
		c := NewClaim(
			Endpoint{ID: rel.From, Name: nameOf(rel.From)},
			Endpoint{ID: rel.To, Name: nameOf(rel.To)},
			rel.Type,
			rel.Provenance,
		)
		c.ValidFrom = rel.ValidFrom
		c.ValidTo = rel.ValidTo
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		if out[i].To != out[j].To {
			return out[i].To < out[j].To
		}
		if out[i].From != out[j].From {
			return out[i].From < out[j].From
		}
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		return out[i].Chunk < out[j].Chunk
	})
	return out, nil
}

func (r *resultReader) Cite(_ context.Context, load, source string, index int) (Citation, error) {
	if load != r.load {
		return Citation{}, ErrNoLoad
	}
	if index < 0 {
		return Citation{}, ErrNoChunk
	}
	c, ok := r.chunks[chunkKey{source: source, index: index}]
	if !ok {
		return Citation{}, ErrNoCitation
	}
	return Citation{
		Source:  c.Source,
		Index:   c.Index,
		Start:   c.Start,
		End:     c.End,
		Locator: c.Locator,
		Text:    c.Text,
	}, nil
}

func (r *resultReader) Unanswered(_ context.Context, load, about string) ([]Question, error) {
	if load != r.load {
		return nil, nil
	}
	needle := strings.ToLower(about)
	var out []Question
	for _, d := range r.dups {
		if needle != "" &&
			!strings.Contains(strings.ToLower(d.Left.Name), needle) &&
			!strings.Contains(strings.ToLower(d.Right.Name), needle) &&
			!strings.Contains(strings.ToLower(d.Subject), needle) &&
			!strings.Contains(strings.ToLower(d.Detail), needle) {
			continue
		}
		out = append(out, Question{
			Signal:  d.Signal,
			Subject: d.Subject,
			Detail:  d.Detail,
			Left:    d.Left.Name,
			Right:   d.Right.Name,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Subject != out[j].Subject {
			return out[i].Subject < out[j].Subject
		}
		return out[i].Detail < out[j].Detail
	})
	return out, nil
}

func (r *resultReader) Types(_ context.Context, load string) ([]TypeCount, error) {
	if load != r.load {
		return nil, nil
	}
	counts := map[string]int{}
	for _, e := range r.ordered {
		counts[e.Type]++
	}
	out := make([]TypeCount, 0, len(counts))
	for t, n := range counts {
		out = append(out, TypeCount{Type: t, Count: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out, nil
}

func (r *resultReader) OfType(_ context.Context, load, typ string, limit int) (Found, error) {
	if limit <= 0 {
		return Found{}, fmt.Errorf("recall: limit must be positive, got %d", limit)
	}
	if load != r.load {
		return Found{}, nil
	}
	var all []Node
	for _, e := range r.ordered {
		if e.Type == typ {
			all = append(all, Node{ID: e.ID, Type: e.Type, Name: e.Name})
		}
	}
	total := len(all)
	if len(all) > limit {
		all = all[:limit]
	}
	return Found{Nodes: all, Total: total}, nil
}

func (r *resultReader) Describe(_ context.Context, load, id string) (Description, error) {
	if load != r.load {
		return Description{}, ErrNoLoad
	}
	e, ok := r.entities[id]
	if !ok {
		return Description{}, nil
	}
	var attrs map[string]any
	if len(e.Attributes) > 0 {
		attrs = maps.Clone(e.Attributes)
	}
	return Description{
		ID:         e.ID,
		Type:       e.Type,
		Name:       e.Name,
		Aliases:    slices.Clone(e.Aliases),
		Attributes: attrs,
		Provenance: e.Provenance,
	}, nil
}

func (r *resultReader) Contributions(_ context.Context, load, id string) (Contributions, error) {
	if load != r.load {
		return Contributions{}, ErrNoLoad
	}
	e, ok := r.entities[id]
	if !ok {
		return Contributions{}, nil
	}

	type mentionKey struct {
		source   string
		chunk    int
		producer alchemy.Producer
	}
	at := map[mentionKey]int{}
	var out []Contributor
	add := func(p alchemy.Provenance, name string) {
		k := mentionKey{source: p.Source, chunk: p.Chunk, producer: p.Producer}
		if i, seen := at[k]; seen {
			if out[i].Name == "" {
				out[i].Name = name
			}
			return
		}
		at[k] = len(out)
		out = append(out, Contributor{
			Source:   p.Source,
			Chunk:    p.Chunk,
			Producer: p.Producer,
			Stated:   p.Producer.Deterministic(),
			Name:     name,
		})
	}

	add(e.Provenance, e.Name)
	for _, rel := range r.rels {
		if rel.From == id || rel.To == id {
			add(rel.Provenance, "")
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Source != out[j].Source {
			return out[i].Source < out[j].Source
		}
		if out[i].Chunk != out[j].Chunk {
			return out[i].Chunk < out[j].Chunk
		}
		return out[i].Producer < out[j].Producer
	})
	return Contributions{ID: e.ID, Type: e.Type, Contributors: out}, nil
}
