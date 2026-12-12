package gateway

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/ontology"
)

type extendOntologyRequest struct {
	Ontology  string             `json:"ontology"`
	Part      string             `json:"part"`
	By        string             `json:"by"`
	NewID     string             `json:"new_id"`
	Proposals []alchemy.Proposal `json:"proposals"`
}

type extendOntologyResponse struct {
	ID       string   `json:"id"`
	Added    []string `json:"added"`
	Ontology string   `json:"ontology"`
}

func (v *viewer) extendOntology(w http.ResponseWriter, r *http.Request) {
	if _, ok := v.authorize(r); !ok {
		v.refuse(w, r)
		return
	}
	var req extendOntologyRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		http.Error(w, "invalid JSON request: "+err.Error(), http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Ontology) == "" {
		http.Error(w, "ontology JSON is required", http.StatusBadRequest)
		return
	}
	if len(req.Proposals) == 0 {
		http.Error(w, "select at least one proposal to promote", http.StatusBadRequest)
		return
	}

	o, err := ontology.Load(strings.NewReader(req.Ontology))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	part := ontology.Part(strings.TrimSpace(req.Part))
	if part == "" {
		parts := o.Parts()
		if len(parts) > 0 {
			part = parts[0]
		} else {
			part = ontology.PartProse
		}
	}
	by := strings.TrimSpace(req.By)
	if by == "" {
		by = "reviewer"
	}

	next, added, err := o.Extend(part, req.Proposals, by, strings.TrimSpace(req.NewID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	docBytes, err := next.Document()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(extendOntologyResponse{
		ID:       next.ID,
		Added:    added,
		Ontology: string(docBytes),
	})
}
