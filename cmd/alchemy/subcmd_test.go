package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/diff"
)

func TestRunLocalCompilesDDLWithoutServer(t *testing.T) {
	dir := t.TempDir()
	sqlPath := filepath.Join(dir, "shop.sql")
	if err := os.WriteFile(sqlPath, []byte(`
		CREATE TABLE users (id BIGINT PRIMARY KEY);
		CREATE TABLE orders (id BIGINT PRIMARY KEY, user_id BIGINT REFERENCES users(id));
	`), 0o644); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if err := runLocal([]string{sqlPath}, env(nil), &stdout, &stderr); err != nil {
		t.Fatalf("runLocal: %v", err)
	}

	var res alchemy.Result
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		t.Fatalf("stdout is not valid Result JSON: %v", err)
	}
	if len(res.Entities) != 2 || len(res.Relations) != 1 {
		t.Fatalf("got %d entities / %d relations, want 2/1", len(res.Entities), len(res.Relations))
	}
	if !strings.Contains(stderr.String(), "2 entities, 1 relations") {
		t.Errorf("stderr = %q, want summary line", stderr.String())
	}
}

func TestRunDiffReportsAddedRemovedAndChangedRecords(t *testing.T) {
	dir := t.TempDir()
	oldPath := filepath.Join(dir, "v1.json")
	newPath := filepath.Join(dir, "v2.json")

	v1 := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "e1", Type: "Service", Name: "Gateway", Attributes: map[string]any{"port": "80"}},
			{ID: "e2", Type: "Service", Name: "Legacy"},
		},
		Relations: []alchemy.Relation{
			{From: "e1", To: "e2", Type: "CALLS"},
		},
	}
	v2 := alchemy.Result{
		Entities: []alchemy.Entity{
			{ID: "e1", Type: "Service", Name: "Edge Gateway", Attributes: map[string]any{"port": "443"}},
			{ID: "e3", Type: "Database", Name: "Postgres"},
		},
		Relations: []alchemy.Relation{
			{From: "e1", To: "e3", Type: "STORES_IN"},
		},
	}

	b1, _ := json.Marshal(v1)
	b2, _ := json.Marshal(v2)
	_ = os.WriteFile(oldPath, b1, 0o644)
	_ = os.WriteFile(newPath, b2, 0o644)

	var stdout, stderr bytes.Buffer
	if err := runDiff([]string{"-json", oldPath, newPath}, &stdout, &stderr); err != nil {
		t.Fatalf("runDiff: %v", err)
	}

	var got diff.Result
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("diff JSON: %v", err)
	}
	if len(got.AddedEntities) != 1 || got.AddedEntities[0].ID != "e3" {
		t.Errorf("added entities = %+v", got.AddedEntities)
	}
	if len(got.RemovedEntities) != 1 || got.RemovedEntities[0].ID != "e2" {
		t.Errorf("removed entities = %+v", got.RemovedEntities)
	}
	if len(got.ChangedEntities) != 1 || got.ChangedEntities[0].ID != "e1" {
		t.Errorf("changed entities = %+v", got.ChangedEntities)
	}
	if len(got.AddedRelations) != 1 || got.AddedRelations[0].Type != "STORES_IN" {
		t.Errorf("added relations = %+v", got.AddedRelations)
	}
	if len(got.RemovedRelations) != 1 || got.RemovedRelations[0].Type != "CALLS" {
		t.Errorf("removed relations = %+v", got.RemovedRelations)
	}
}
