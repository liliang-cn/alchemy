package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"sort"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
	"google.golang.org/grpc/status"
)

type diffFieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before,omitempty"`
	After  any    `json:"after,omitempty"`
}

type diffEntityChange struct {
	ID      string            `json:"id"`
	Type    string            `json:"type"`
	Name    string            `json:"name"`
	Changes []diffFieldChange `json:"changes"`
}

type diffSummary struct {
	AddedEntities    int `json:"added_entities"`
	RemovedEntities  int `json:"removed_entities"`
	ChangedEntities  int `json:"changed_entities"`
	AddedRelations   int `json:"added_relations"`
	RemovedRelations int `json:"removed_relations"`
}

type diffResponse struct {
	BaseJob          string             `json:"base_job"`
	HeadJob          string             `json:"head_job"`
	Summary          diffSummary        `json:"summary"`
	Names            map[string]string  `json:"names"`
	AddedEntities    []alchemy.Entity   `json:"added_entities"`
	RemovedEntities  []alchemy.Entity   `json:"removed_entities"`
	ChangedEntities  []diffEntityChange `json:"changed_entities"`
	AddedRelations   []alchemy.Relation `json:"added_relations"`
	RemovedRelations []alchemy.Relation `json:"removed_relations"`
}

func (v *viewer) diff(w http.ResponseWriter, r *http.Request) {
	ctx, ok := v.authorize(r)
	if !ok {
		v.refuse(w, r)
		return
	}
	baseID := r.URL.Query().Get("base")
	headID := r.URL.Query().Get("head")
	if baseID == "" || headID == "" {
		http.Error(w, "base and head job IDs are required", http.StatusBadRequest)
		return
	}

	baseRes, err := v.streamFullResult(ctx, baseID)
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}
	headRes, err := v.streamFullResult(ctx, headID)
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}

	out := computeGraphDiff(baseID, headID, baseRes, headRes)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(out)
}

func (v *viewer) streamFullResult(ctx context.Context, id string) (alchemy.Result, error) {
	st, err := v.client.StreamResult(ctx, &alchemyv1.GetResultRequest{JobId: id})
	if err != nil {
		return alchemy.Result{}, err
	}
	var pages []*alchemyv1.ResultPage
	for {
		p, err := st.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return alchemy.Result{}, err
		}
		pages = append(pages, p)
	}
	return wire.Pages(pages)
}

func computeGraphDiff(baseID, headID string, base, head alchemy.Result) diffResponse {
	names := make(map[string]string, len(base.Entities)+len(head.Entities))
	oldEnt := make(map[string]alchemy.Entity, len(base.Entities))
	for _, e := range base.Entities {
		oldEnt[e.ID] = e
		names[e.ID] = e.Name
	}
	newEnt := make(map[string]alchemy.Entity, len(head.Entities))
	for _, e := range head.Entities {
		newEnt[e.ID] = e
		names[e.ID] = e.Name
	}

	resp := diffResponse{
		BaseJob:          baseID,
		HeadJob:          headID,
		Names:            names,
		AddedEntities:    []alchemy.Entity{},
		RemovedEntities:  []alchemy.Entity{},
		ChangedEntities:  []diffEntityChange{},
		AddedRelations:   []alchemy.Relation{},
		RemovedRelations: []alchemy.Relation{},
	}

	for id, ne := range newEnt {
		oe, ok := oldEnt[id]
		if !ok {
			resp.AddedEntities = append(resp.AddedEntities, ne)
			continue
		}
		var changes []diffFieldChange
		if oe.Type != ne.Type {
			changes = append(changes, diffFieldChange{Field: "type", Before: oe.Type, After: ne.Type})
		}
		if oe.Name != ne.Name {
			changes = append(changes, diffFieldChange{Field: "name", Before: oe.Name, After: ne.Name})
		}
		for _, k := range unionAttrKeys(oe.Attributes, ne.Attributes) {
			ov, oOK := oe.Attributes[k]
			nv, nOK := ne.Attributes[k]
			if oOK != nOK || !reflect.DeepEqual(ov, nv) {
				changes = append(changes, diffFieldChange{Field: "attr." + k, Before: ov, After: nv})
			}
		}
		if len(changes) > 0 {
			resp.ChangedEntities = append(resp.ChangedEntities, diffEntityChange{
				ID:      id,
				Type:    ne.Type,
				Name:    ne.Name,
				Changes: changes,
			})
		}
	}
	for id, oe := range oldEnt {
		if _, ok := newEnt[id]; !ok {
			resp.RemovedEntities = append(resp.RemovedEntities, oe)
		}
	}

	relKey := func(r alchemy.Relation) string {
		return fmt.Sprintf("%s\x00%s\x00%s\x00%s", r.From, r.Type, r.To, r.Key)
	}
	oldRel := make(map[string]alchemy.Relation, len(base.Relations))
	for _, r := range base.Relations {
		oldRel[relKey(r)] = r
	}
	newRel := make(map[string]alchemy.Relation, len(head.Relations))
	for _, r := range head.Relations {
		newRel[relKey(r)] = r
	}
	for k, nr := range newRel {
		if _, ok := oldRel[k]; !ok {
			resp.AddedRelations = append(resp.AddedRelations, nr)
		}
	}
	for k, or := range oldRel {
		if _, ok := newRel[k]; !ok {
			resp.RemovedRelations = append(resp.RemovedRelations, or)
		}
	}

	sort.Slice(resp.AddedEntities, func(i, j int) bool { return resp.AddedEntities[i].ID < resp.AddedEntities[j].ID })
	sort.Slice(resp.RemovedEntities, func(i, j int) bool { return resp.RemovedEntities[i].ID < resp.RemovedEntities[j].ID })
	sort.Slice(resp.ChangedEntities, func(i, j int) bool { return resp.ChangedEntities[i].ID < resp.ChangedEntities[j].ID })
	sort.Slice(resp.AddedRelations, func(i, j int) bool { return relKey(resp.AddedRelations[i]) < relKey(resp.AddedRelations[j]) })
	sort.Slice(resp.RemovedRelations, func(i, j int) bool { return relKey(resp.RemovedRelations[i]) < relKey(resp.RemovedRelations[j]) })

	resp.Summary = diffSummary{
		AddedEntities:    len(resp.AddedEntities),
		RemovedEntities:  len(resp.RemovedEntities),
		ChangedEntities:  len(resp.ChangedEntities),
		AddedRelations:   len(resp.AddedRelations),
		RemovedRelations: len(resp.RemovedRelations),
	}
	return resp
}

func unionAttrKeys(a, b map[string]any) []string {
	set := make(map[string]struct{}, len(a)+len(b))
	for k := range a {
		set[k] = struct{}{}
	}
	for k := range b {
		set[k] = struct{}{}
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
