package model

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

func TestResponseFormatOptionValidation(t *testing.T) {
	for _, valid := range []string{"auto", "json_schema", "json_object"} {
		if _, err := NewLLM(Endpoint{
			Name:    "m",
			BaseURL: "https://gateway.example/v1",
			Options: map[string]string{"response_format": valid},
		}); err != nil {
			t.Errorf("NewLLM rejected valid response_format %q: %v", valid, err)
		}
	}
	if _, err := NewLLM(Endpoint{
		Name:    "m",
		BaseURL: "https://gateway.example/v1",
		Options: map[string]string{"response_format": "xml"},
	}); err == nil {
		t.Fatal("NewLLM accepted invalid response_format")
	}
	if _, err := NewOCR(Endpoint{
		Name:    "m",
		BaseURL: "https://gateway.example/v1",
		Options: map[string]string{"response_format": "json_schema"},
	}); err == nil {
		t.Fatal("NewOCR accepted LLM-only response_format option")
	}
}

func TestFormatForHonorsPolicyAndFallbackState(t *testing.T) {
	schema := &alchemy.JSONSchema{
		Name:   "alchemy_extraction",
		Schema: map[string]any{"type": "object"},
	}

	autoLLM := &llm{responseFormat: rfAuto}
	rf, used := autoLLM.formatFor(alchemy.LLMRequest{JSON: true, JSONSchema: schema})
	if !used || rf.Type != rfJSONSchema || rf.JSONSchema == nil || rf.JSONSchema.Name != "alchemy_extraction" {
		t.Fatalf("auto mode formatFor = (%+v, %v), want json_schema", rf, used)
	}

	autoLLM.noJSONSchema.Store(true)
	rf, used = autoLLM.formatFor(alchemy.LLMRequest{JSON: true, JSONSchema: schema})
	if used || rf.Type != rfJSONObject || rf.JSONSchema != nil {
		t.Fatalf("auto mode after fallback = (%+v, %v), want json_object", rf, used)
	}

	objLLM := &llm{responseFormat: rfJSONObject}
	rf, used = objLLM.formatFor(alchemy.LLMRequest{JSON: true, JSONSchema: schema})
	if used || rf.Type != rfJSONObject || rf.JSONSchema != nil {
		t.Fatalf("json_object mode = (%+v, %v), want json_object", rf, used)
	}
}

func TestIsJSONSchemaRejection(t *testing.T) {
	if !isJSONSchemaRejection(&APIError{Status: http.StatusBadRequest, Body: `invalid response_format: json_schema unsupported`}) {
		t.Error("expected 400 mentioning json_schema to trigger fallback")
	}
	if isJSONSchemaRejection(&APIError{Status: http.StatusBadRequest, Body: `unknown model foo`}) {
		t.Error("unrelated 400 must not trigger fallback")
	}
	if isJSONSchemaRejection(&APIError{Status: http.StatusInternalServerError, Body: `json_schema`}) {
		t.Error("500 must not trigger fallback")
	}
}

func TestCompleteSendsJSONSchemaAndFallsBackInAutoMode(t *testing.T) {
	var calls atomic.Int32
	var seenTypes []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		_ = json.Unmarshal(body, &req)
		rf, _ := req["response_format"].(map[string]any)
		typ, _ := rf["type"].(string)
		seenTypes = append(seenTypes, typ)
		if typ == "json_schema" {
			w.WriteHeader(http.StatusBadRequest)
			io.WriteString(w, `{"error":"response_format type json_schema is not supported"}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, oneChoice)
	}))
	t.Cleanup(srv.Close)

	l, err := NewLLM(Endpoint{Name: "m", BaseURL: srv.URL})
	if err != nil {
		t.Fatalf("NewLLM: %v", err)
	}
	req := alchemy.LLMRequest{
		Prompt: "x",
		JSON:   true,
		JSONSchema: &alchemy.JSONSchema{
			Name:   "alchemy_extraction",
			Schema: map[string]any{"type": "object"},
		},
	}

	// First call tries json_schema, gets 400, falls back to json_object.
	resp, err := l.Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if resp.Text != "the answer" {
		t.Fatalf("Text = %q", resp.Text)
	}
	// Second call remembers noJSONSchema and goes straight to json_object.
	if _, err := l.Complete(context.Background(), req); err != nil {
		t.Fatalf("second Complete: %v", err)
	}
	if got := strings.Join(seenTypes, ","); got != "json_schema,json_object,json_object" {
		t.Fatalf("response_format sequence = %q, want json_schema,json_object,json_object", got)
	}
}
