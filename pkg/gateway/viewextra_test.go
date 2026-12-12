package gateway_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/gateway"
	"github.com/liliang-cn/alchemy/pkg/service"
)

func TestUIDiffComparesTwoFinishedJobs(t *testing.T) {
	calls := 0
	f := serve(t, harness{run: func(_ context.Context, _ string, _ service.JobSpec, _ chan<- service.Event, _ service.Inbox) (alchemy.Result, error) {
		calls++
		if calls == 1 {
			return alchemy.Result{
				Entities:  []alchemy.Entity{{ID: "s1", Type: "Service", Name: "API", Attributes: map[string]any{"port": "80"}}},
				Relations: []alchemy.Relation{{From: "s1", To: "s1", Type: "SELF"}},
				Counts:    alchemy.Counts{Entities: 1, Relations: 1},
			}, nil
		}
		return alchemy.Result{
			Entities: []alchemy.Entity{
				{ID: "s1", Type: "Service", Name: "Gateway API", Attributes: map[string]any{"port": "443"}},
				{ID: "db1", Type: "Database", Name: "Postgres"},
			},
			Relations: []alchemy.Relation{{From: "s1", To: "db1", Type: "STORES_IN"}},
			Counts:    alchemy.Counts{Entities: 2, Relations: 1},
		}, nil
	}})

	j1 := f.aDDLJob(t)
	j2 := f.aDDLJob(t)

	resp := f.do(t, http.MethodGet, gateway.ViewPrefix+"diff?base="+j1+"&head="+j2, testToken, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got struct {
		Summary struct {
			AddedEntities    int `json:"added_entities"`
			ChangedEntities  int `json:"changed_entities"`
			AddedRelations   int `json:"added_relations"`
			RemovedRelations int `json:"removed_relations"`
		} `json:"summary"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	if got.Summary.AddedEntities != 1 || got.Summary.ChangedEntities != 1 ||
		got.Summary.AddedRelations != 1 || got.Summary.RemovedRelations != 1 {
		t.Fatalf("unexpected diff summary: %+v", got.Summary)
	}
}

func TestUIOntologyExtendPromotesProposal(t *testing.T) {
	f := serve(t, harness{})

	body := `{
		"ontology": "{\"id\":\"team@1\",\"parts\":{\"prose\":{\"entities\":[{\"name\":\"Person\"}]}}}",
		"part": "prose",
		"by": "alice",
		"proposals": [{"kind":"entity","type":"Cluster","records":3}]
	}`
	resp := f.do(t, http.MethodPost, gateway.ViewPrefix+"ontology/extend", testToken, strings.NewReader(body), "Content-Type", "application/json")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var got struct {
		ID       string   `json:"id"`
		Added    []string `json:"added"`
		Ontology string   `json:"ontology"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&got); err != nil {
		t.Fatalf("decode extend response: %v", err)
	}
	if got.ID != "team@2" || len(got.Added) != 1 || got.Added[0] != "Cluster" {
		t.Fatalf("unexpected extend response: %+v", got)
	}
	if !strings.Contains(got.Ontology, "Cluster") {
		t.Fatalf("extended ontology missing Cluster: %s", got.Ontology)
	}
}
