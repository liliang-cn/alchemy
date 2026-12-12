package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

func TestRunQueryLocalFileAndHarnessArgs(t *testing.T) {
	dir := t.TempDir()
	resPath := filepath.Join(dir, "graph.json")
	res := alchemy.Result{
		Job: "job-test",
		Entities: []alchemy.Entity{
			{ID: "svc:api", Type: "Service", Name: "api-gateway", Provenance: alchemy.Provenance{Source: "arch.json", Chunk: -1, Producer: alchemy.ProducerGraphImport}},
			{ID: "db:pg", Type: "Database", Name: "postgres-main", Provenance: alchemy.Provenance{Source: "arch.json", Chunk: -1, Producer: alchemy.ProducerGraphImport}},
		},
		Relations: []alchemy.Relation{
			{From: "svc:api", To: "db:pg", Type: "STORES_IN", Provenance: alchemy.Provenance{Source: "arch.json", Chunk: -1, Producer: alchemy.ProducerGraphImport}},
		},
	}
	b, _ := json.Marshal(res)
	if err := os.WriteFile(resPath, b, 0o644); err != nil {
		t.Fatal(err)
	}

	var out, errBuf bytes.Buffer
	if err := runQuery([]string{resPath, "types"}, func(string) string { return "" }, &out, &errBuf); err != nil {
		t.Fatalf("runQuery types: %v", err)
	}
	if !strings.Contains(out.String(), "Service  1") || !strings.Contains(out.String(), "Database  1") {
		t.Fatalf("unexpected types output:\n%s", out.String())
	}

	out.Reset()
	if err := runQuery([]string{"-file", resPath, "-args", `{"id":"svc:api"}`, "graph_claims"}, func(string) string { return "" }, &out, &errBuf); err != nil {
		t.Fatalf("runQuery graph_claims: %v", err)
	}
	if !strings.Contains(out.String(), "api-gateway -[STORES_IN]-> postgres-main") {
		t.Fatalf("unexpected claims output:\n%s", out.String())
	}
}

func TestRunQueryLiveHTTPJob(t *testing.T) {
	res := alchemy.Result{
		Job: "job-http",
		Entities: []alchemy.Entity{
			{ID: "person:alice", Type: "Person", Name: "Alice Chen"},
		},
	}
	raw, _ := json.Marshal(res)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/v1/jobs/job-http/result" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(raw)
	}))
	defer srv.Close()

	var out, errBuf bytes.Buffer
	getenv := func(k string) string {
		if k == "ALCHEMY_TOKEN" {
			return "secret-tok"
		}
		return ""
	}
	if err := runQuery([]string{"-http", srv.URL, "-job", "job-http", "find", "alice"}, getenv, &out, &errBuf); err != nil {
		t.Fatalf("runQuery live http: %v", err)
	}
	if !strings.Contains(out.String(), "Alice Chen") {
		t.Fatalf("unexpected find output:\n%s", out.String())
	}
}

func TestRunToolsFormats(t *testing.T) {
	for _, format := range []string{"openai", "anthropic", "raw"} {
		var out, errBuf bytes.Buffer
		if err := runTools([]string{"-format", format}, &out, &errBuf); err != nil {
			t.Fatalf("runTools(%s): %v", format, err)
		}
		var doc struct {
			SystemPrompt string           `json:"system_prompt"`
			Tools        []map[string]any `json:"tools"`
		}
		if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
			t.Fatalf("unmarshal %s: %v", format, err)
		}
		if doc.SystemPrompt == "" || len(doc.Tools) != 8 {
			t.Fatalf("format %s: prompt=%d tools=%d", format, len(doc.SystemPrompt), len(doc.Tools))
		}
	}
}
