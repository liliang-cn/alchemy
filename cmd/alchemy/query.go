package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/liliang-cn/alchemy/pkg/agenttool"
	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/recall"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

// runQuery executes one of the eight agenttool graph queries against a local
// alchemy.Result JSON file or a live alchemy HTTP server job.
func runQuery(args []string, getenv func(string) string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("alchemy query", flag.ContinueOnError)
	fs.SetOutput(stderr)

	filePath := fs.String("file", "", "path to alchemy.Result JSON file")
	httpBase := fs.String("http", getenv("ALCHEMY_HTTP"), "alchemy HTTP base URL (e.g. http://127.0.0.1:7432)")
	jobID := fs.String("job", "", "job ID on -http server")
	tokenFile := fs.String("token-file", getenv("ALCHEMY_TOKEN_FILE"), "file holding bearer token for -http")
	argsJSON := fs.String("args", "", "optional JSON object of tool arguments (for harness tool-call forwarding)")

	if err := parseInterspersed(fs, args); err != nil {
		return err
	}
	pos := fs.Args()

	// Support shorthand: `alchemy query graph.json <op> [args...]`
	if *filePath == "" && *jobID == "" && len(pos) >= 2 && strings.HasSuffix(strings.ToLower(pos[0]), ".json") {
		*filePath = pos[0]
		pos = pos[1:]
	}
	if len(pos) == 0 {
		return errors.New("alchemy query: usage: alchemy query [-file graph.json | -http URL -job ID] <types|find|of-type|describe|claims|contributors|cite|open-questions|prompt> [args...]")
	}

	op := strings.ToLower(strings.TrimSpace(pos[0]))
	if op == "prompt" {
		_, err := fmt.Fprintln(stdout, agenttool.Prompt)
		return err
	}

	res, load, err := loadQueryResult(*filePath, *httpBase, *jobID, *tokenFile, getenv)
	if err != nil {
		return err
	}

	g := &agenttool.Graph{Reader: recall.FromResult(load, res), Load: load}
	toolName, toolArgs, err := resolveQueryCall(op, pos[1:], *argsJSON)
	if err != nil {
		return err
	}
	for _, t := range g.Tools() {
		if t.Name != toolName {
			continue
		}
		out, err := t.Do(context.Background(), toolArgs)
		if err != nil {
			return fmt.Errorf("alchemy query: %w", err)
		}
		s := fmt.Sprint(out)
		if !strings.HasSuffix(s, "\n") {
			s += "\n"
		}
		_, err = io.WriteString(stdout, s)
		return err
	}
	return fmt.Errorf("alchemy query: unknown operation %q", op)
}

// runTools prints Alchemy's eight agent tool definitions and grounding system
// prompt in OpenAI, Anthropic, or raw JSON Schema format for any LLM harness.
func runTools(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("alchemy tools", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "openai", "schema format: openai, anthropic, or raw")
	if err := parseInterspersed(fs, args); err != nil {
		return err
	}

	g := &agenttool.Graph{}
	tools := g.Tools()
	var formatted []any
	switch strings.ToLower(strings.TrimSpace(*format)) {
	case "openai":
		for _, t := range tools {
			formatted = append(formatted, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        t.Name,
					"description": t.Description,
					"parameters":  t.Schema,
				},
			})
		}
	case "anthropic":
		for _, t := range tools {
			formatted = append(formatted, map[string]any{
				"name":         t.Name,
				"description":  t.Description,
				"input_schema": t.Schema,
			})
		}
	case "raw":
		for _, t := range tools {
			formatted = append(formatted, map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"schema":      t.Schema,
				"read_only":   t.ReadOnly(),
			})
		}
	default:
		return fmt.Errorf("alchemy tools: unknown -format %q (want openai, anthropic, or raw)", *format)
	}

	payload := map[string]any{
		"system_prompt": agenttool.Prompt,
		"tools":         formatted,
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	_, err = stdout.Write(append(b, '\n'))
	return err
}

func loadQueryResult(filePath, httpBase, jobID, tokenFile string, getenv func(string) string) (alchemy.Result, string, error) {
	if filePath != "" {
		res, err := loadResultFile(filePath)
		if err != nil {
			return alchemy.Result{}, "", err
		}
		load := res.Job
		if load == "" {
			load = "local"
		}
		return res, load, nil
	}
	if jobID == "" {
		return alchemy.Result{}, "", errors.New("alchemy query: pass -file <graph.json> or -http <url> -job <id>")
	}
	if httpBase == "" {
		httpBase = "http://127.0.0.1:7432"
	}
	tok, err := optionalKey(tokenFile, getenv("ALCHEMY_TOKEN"))
	if err != nil {
		return alchemy.Result{}, "", err
	}
	u := strings.TrimRight(httpBase, "/") + "/v1/jobs/" + url.PathEscape(jobID) + "/result"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, u, nil)
	if err != nil {
		return alchemy.Result{}, "", fmt.Errorf("alchemy query: %w", err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return alchemy.Result{}, "", fmt.Errorf("alchemy query: fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return alchemy.Result{}, "", fmt.Errorf("alchemy query: read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return alchemy.Result{}, "", fmt.Errorf("alchemy query: %s returned HTTP %d: %s", u, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	res, err := decodeResultJSON(body)
	if err != nil {
		return alchemy.Result{}, "", fmt.Errorf("alchemy query: decode job %s result: %w", jobID, err)
	}
	return res, jobID, nil
}

// decodeResultJSON accepts native Go alchemy.Result JSON (from `alchemy run`),
// REST gateway protojson (`/v1/jobs/{id}/result`), and Web UI exported JSON
// envelopes (`{"result": ...}`), preserving exact deterministic producer types.
func decodeResultJSON(body []byte) (alchemy.Result, error) {
	// Unwrap {"result": ...} envelope if present (e.g. Web UI export or gRPC-gateway wrapper).
	var env struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(body, &env); err == nil && len(env.Result) > 0 && string(env.Result) != "null" {
		body = env.Result
		var encoded string
		if err := json.Unmarshal(body, &encoded); err == nil && len(encoded) > 0 {
			body = []byte(encoded)
		}
	}

	// Try protojson first so REST gateway enum names (e.g. PRODUCER_GRAPH_IMPORT)
	// convert via wire.ResultFromProto instead of degrading to non-deterministic strings.
	var pb alchemyv1.Result
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(body, &pb); err == nil {
		return wire.ResultFromProto(&pb), nil
	}

	var res alchemy.Result
	if err := json.Unmarshal(body, &res); err != nil {
		return alchemy.Result{}, err
	}
	return res, nil
}

func resolveQueryCall(op string, pos []string, argsJSON string) (string, map[string]any, error) {
	aliases := map[string]string{
		"types":                "graph_types",
		"graph_types":          "graph_types",
		"find":                 "graph_find",
		"graph_find":           "graph_find",
		"of-type":              "graph_of_type",
		"of_type":              "graph_of_type",
		"graph_of_type":        "graph_of_type",
		"describe":             "graph_describe",
		"graph_describe":       "graph_describe",
		"claims":               "graph_claims",
		"graph_claims":         "graph_claims",
		"contributors":         "graph_contributors",
		"graph_contributors":   "graph_contributors",
		"cite":                 "graph_cite",
		"graph_cite":           "graph_cite",
		"open-questions":       "graph_open_questions",
		"open_questions":       "graph_open_questions",
		"graph_open_questions": "graph_open_questions",
	}
	toolName, ok := aliases[op]
	if !ok {
		return "", nil, fmt.Errorf("alchemy query: unknown operation %q (want types, find, of-type, describe, claims, contributors, cite, open-questions, or prompt)", op)
	}
	if argsJSON != "" {
		var m map[string]any
		if err := json.Unmarshal([]byte(argsJSON), &m); err != nil {
			return "", nil, fmt.Errorf("alchemy query: invalid -args JSON: %w", err)
		}
		return toolName, m, nil
	}

	a := map[string]any{}
	switch toolName {
	case "graph_types":
	case "graph_find":
		if len(pos) < 1 {
			return "", nil, errors.New("alchemy query find: requires <text>")
		}
		a["name"] = strings.Join(pos, " ")
	case "graph_of_type":
		if len(pos) < 1 {
			return "", nil, errors.New("alchemy query of-type: requires <type> [limit]")
		}
		a["type"] = pos[0]
		if len(pos) >= 2 {
			a["limit"] = pos[1]
		}
	case "graph_describe", "graph_claims", "graph_contributors":
		if len(pos) < 1 {
			return "", nil, fmt.Errorf("alchemy query %s: requires <entity-id>", op)
		}
		a["id"] = pos[0]
	case "graph_cite":
		if len(pos) < 1 {
			return "", nil, errors.New("alchemy query cite: requires <source> [chunk]")
		}
		a["source"] = pos[0]
		if len(pos) >= 2 {
			a["chunk"] = pos[1]
		}
	case "graph_open_questions":
		if len(pos) >= 1 {
			a["about"] = strings.Join(pos, " ")
		}
	}
	return toolName, a, nil
}
