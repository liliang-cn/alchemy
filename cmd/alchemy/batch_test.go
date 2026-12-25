package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/extract"
)

func TestRunLocalDirectoryBatchSkipsHiddenAndNonGraphJSON(t *testing.T) {
	corpus := t.TempDir()
	// Supported DDL in root
	if err := os.WriteFile(filepath.Join(corpus, "schema.sql"), []byte(`
		CREATE TABLE users (id BIGINT PRIMARY KEY);
		CREATE TABLE orders (id BIGINT PRIMARY KEY, user_id BIGINT REFERENCES users(id));
	`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Supported graph JSON in nested subdirectory
	subDir := filepath.Join(corpus, "topology")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "services.json"), []byte(`{
		"nodes": [
			{"id": "svc:api", "type": "Service", "name": "API Gateway"}
		],
		"edges": []
	}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Non-graph JSON should be ignored during directory walk
	if err := os.WriteFile(filepath.Join(corpus, "package.json"), []byte(`{"name":"demo","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// Unsupported extension should be ignored
	if err := os.WriteFile(filepath.Join(corpus, "notes.bin"), []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	// Hidden file and hidden directory should be skipped
	if err := os.WriteFile(filepath.Join(corpus, ".hidden.sql"), []byte(`CREATE TABLE ghost (id INT PRIMARY KEY);`), 0o644); err != nil {
		t.Fatal(err)
	}
	hiddenDir := filepath.Join(corpus, ".git")
	if err := os.MkdirAll(hiddenDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hiddenDir, "ignored.sql"), []byte(`CREATE TABLE secret (id INT PRIMARY KEY);`), 0o644); err != nil {
		t.Fatal(err)
	}

	outPath := filepath.Join(corpus, "graph-out.json")
	var stdout, stderr bytes.Buffer
	if err := runLocal([]string{corpus, "-out", outPath}, env(nil), &stdout, &stderr); err != nil {
		t.Fatalf("runLocal dir: %v\nstderr: %s", err, stderr.String())
	}

	res, err := loadResultFile(outPath)
	if err != nil {
		t.Fatalf("loadResultFile: %v", err)
	}
	if len(res.Entities) != 3 || len(res.Relations) != 1 {
		t.Fatalf("got %d entities / %d relations, want 3/1: %+v", len(res.Entities), len(res.Relations), res.Entities)
	}
	for _, e := range res.Entities {
		if e.Name == "ghost" || e.Name == "secret" {
			t.Errorf("hidden file entity %q should have been skipped", e.Name)
		}
	}
}

func TestRunLocalManifestIncrementalReuseAndBaseExtraction(t *testing.T) {
	dir := t.TempDir()
	corpus := filepath.Join(dir, "docs")
	if err := os.MkdirAll(corpus, 0o755); err != nil {
		t.Fatal(err)
	}
	docA := filepath.Join(corpus, "a.md")
	docB := filepath.Join(corpus, "b.md")
	if err := os.WriteFile(docA, []byte("Alice works on Ledger."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(docB, []byte("Bob works on Beacon."), 0o644); err != nil {
		t.Fatal(err)
	}

	ontoPath := filepath.Join(dir, "onto.json")
	if err := os.WriteFile(ontoPath, []byte(`{
		"id": "org@1",
		"parts": {
			"prose": {
				"entities": [
					{"name": "Person"},
					{"name": "Product"}
				],
				"relations": [
					{"name": "WORKS_ON", "from": ["Person"], "to": ["Product"]}
				]
			}
		}
	}`), 0o644); err != nil {
		t.Fatal(err)
	}

	var llmCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		llmCalls.Add(1)
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		prompt := ""
		for _, m := range req.Messages {
			prompt += m.Content + "\n"
		}
		var payload string
		switch {
		case strings.Contains(prompt, "Alice"):
			payload = `{"entities":[{"type":"Person","name":"Alice"},{"type":"Product","name":"Ledger"}],"relations":[{"from":"Alice","to":"Ledger","type":"WORKS_ON","confidence":0.95}]}`
		case strings.Contains(prompt, "Carol"):
			payload = `{"entities":[{"type":"Person","name":"Carol"},{"type":"Product","name":"Beacon"}],"relations":[{"from":"Carol","to":"Beacon","type":"WORKS_ON","confidence":0.95}]}`
		default:
			payload = `{"entities":[{"type":"Person","name":"Bob"},{"type":"Product","name":"Beacon"}],"relations":[{"from":"Bob","to":"Beacon","type":"WORKS_ON","confidence":0.95}]}`
		}
		resp := map[string]any{
			"id": "chatcmpl-test",
			"choices": []map[string]any{{
				"index": 0,
				"message": map[string]any{
					"role":    "assistant",
					"content": payload,
				},
				"finish_reason": "stop",
			}},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	manifestPath := filepath.Join(dir, "manifest.json")
	outPath := filepath.Join(dir, "out.json")
	baseArgs := []string{
		corpus,
		"-ontology", ontoPath,
		"-llm-endpoint", srv.URL,
		"-llm-model", "test-model",
		"-manifest", manifestPath,
		"-out", outPath,
	}

	// Run 1: extracts both a.md and b.md (2 LLM calls) and writes manifest.
	var stdout, stderr bytes.Buffer
	if err := runLocal(baseArgs, env(nil), &stdout, &stderr); err != nil {
		t.Fatalf("run 1: %v\nstderr: %s", err, stderr.String())
	}
	if got := llmCalls.Load(); got != 2 {
		t.Fatalf("run 1 LLM calls = %d, want 2", got)
	}
	m, err := loadManifest(manifestPath)
	if err != nil || m == nil {
		t.Fatalf("loadManifest: m=%+v err=%v", m, err)
	}
	if len(m.Files) != 2 || m.Files["a.md"] == "" || m.Files["b.md"] == "" {
		t.Fatalf("manifest files = %+v, want a.md and b.md hashes", m.Files)
	}

	// Run 2: nothing changed -> reuses previous result directly with 0 LLM calls.
	stdout.Reset()
	stderr.Reset()
	if err := runLocal(baseArgs, env(nil), &stdout, &stderr); err != nil {
		t.Fatalf("run 2: %v\nstderr: %s", err, stderr.String())
	}
	if got := llmCalls.Load(); got != 2 {
		t.Fatalf("run 2 should make 0 additional LLM calls, total=%d", got)
	}
	if !strings.Contains(stderr.String(), "reused from manifest") {
		t.Errorf("run 2 stderr = %q, want reuse note", stderr.String())
	}

	// Run 3: modify only b.md -> passes Base, reuses a.md chunk, makes only 1 LLM call.
	if err := os.WriteFile(docB, []byte("Carol works on Beacon."), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if err := runLocal(baseArgs, env(nil), &stdout, &stderr); err != nil {
		t.Fatalf("run 3: %v\nstderr: %s", err, stderr.String())
	}
	if got := llmCalls.Load(); got != 3 {
		t.Fatalf("run 3 should make 1 additional LLM call (only b.md), total=%d", got)
	}
	if !strings.Contains(stderr.String(), "1 unchanged, 1 changed/added") {
		t.Errorf("run 3 stderr = %q, want incremental manifest note", stderr.String())
	}

	res, err := loadResultFile(outPath)
	if err != nil {
		t.Fatalf("loadResultFile after run 3: %v", err)
	}
	if res.PromptVersion != extract.PromptVersion {
		t.Errorf("prompt version = %q, want %q", res.PromptVersion, extract.PromptVersion)
	}
	names := map[string]bool{}
	for _, e := range res.Entities {
		names[e.Name] = true
	}
	if !names["Alice"] || !names["Carol"] || names["Bob"] {
		t.Errorf("entities after incremental run = %v, want Alice + Carol (not Bob)", names)
	}

	// Another model with nothing else changed reads both files itself, and is
	// then the one whose result is kept.
	other := append([]string(nil), baseArgs...)
	other[slices.Index(other, "test-model")] = "other-model"
	for i, want := range []int32{5, 5} {
		if err := runLocal(other, env(nil), &stdout, &stderr); err != nil {
			t.Fatalf("other model, run %d: %v", i+1, err)
		}
		if got := llmCalls.Load(); got != want {
			t.Errorf("other model, run %d: total LLM calls = %d, want %d", i+1, got, want)
		}
	}
}
