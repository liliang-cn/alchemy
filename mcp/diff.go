package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/diff"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
)

func registerDiffTool(s *sdk.Server, opts Options) {
	s.AddTool(&sdk.Tool{
		Name: "graph_diff",
		Description: "Compare two Alchemy graph snapshots and return added, removed, and changed entities " +
			"and relations. Pass base_file or base_job_id for the baseline, and head_file or head_job_id " +
			"for the new snapshot. Optional format: 'text' (default) or 'json'.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"base_file":   map[string]any{"type": "string"},
				"head_file":   map[string]any{"type": "string"},
				"base_job_id": map[string]any{"type": "string"},
				"head_job_id": map[string]any{"type": "string"},
				"format":      map[string]any{"type": "string"},
			},
		},
		Annotations: &sdk.ToolAnnotations{
			ReadOnlyHint:   true,
			IdempotentHint: true,
			OpenWorldHint:  boolPtr(false),
		},
	}, diffHandler(opts))
}

func diffHandler(opts Options) sdk.ToolHandler {
	return func(ctx context.Context, req *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		args := map[string]any{}
		if raw := req.Params.Arguments; len(raw) > 0 {
			if err := unmarshalArgs(raw, &args); err != nil {
				return text(fmt.Sprintf("could not read the arguments: %v", err), true), nil
			}
		}
		baseFile, _ := args["base_file"].(string)
		headFile, _ := args["head_file"].(string)
		baseJobID, _ := args["base_job_id"].(string)
		headJobID, _ := args["head_job_id"].(string)
		format, _ := args["format"].(string)

		baseRes, baseName, err := resolveDiffSide(ctx, baseFile, baseJobID, "base", opts)
		if err != nil {
			return text(err.Error(), true), nil
		}
		headRes, headName, err := resolveDiffSide(ctx, headFile, headJobID, "head", opts)
		if err != nil {
			return text(err.Error(), true), nil
		}

		delta := diff.Compare(baseName, headName, baseRes, headRes)
		switch strings.ToLower(strings.TrimSpace(format)) {
		case "json":
			b, err := json.MarshalIndent(delta, "", "  ")
			if err != nil {
				return text(err.Error(), true), nil
			}
			return text(string(b), false), nil
		case "", "text":
			return text(formatDiffText(delta), false), nil
		default:
			return text(fmt.Sprintf("unknown format %q (want 'text' or 'json')", format), true), nil
		}
	}
}

func resolveDiffSide(ctx context.Context, filePath, jobID, side string, opts Options) (alchemy.Result, string, error) {
	filePath = strings.TrimSpace(filePath)
	jobID = strings.TrimSpace(jobID)
	if filePath != "" && jobID != "" {
		return alchemy.Result{}, "", fmt.Errorf("graph_diff: specify either %s_file or %s_job_id, not both", side, side)
	}
	if filePath != "" {
		res, err := readResultFile(filePath)
		if err != nil {
			return alchemy.Result{}, "", err
		}
		label := res.Job
		if label == "" {
			label = filePath
		}
		return res, label, nil
	}
	if jobID != "" {
		res, err := fetchJobResult(ctx, jobID, opts)
		if err != nil {
			return alchemy.Result{}, "", err
		}
		return res, jobID, nil
	}
	return alchemy.Result{}, "", fmt.Errorf("graph_diff: missing %s snapshot (pass %s_file or %s_job_id)", side, side, side)
}

func formatDiffText(delta *diff.Result) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Entities:  +%d added, -%d removed, ~%d changed\n",
		delta.Summary.AddedEntities, delta.Summary.RemovedEntities, delta.Summary.ChangedEntities)
	fmt.Fprintf(&b, "Relations: +%d added, -%d removed\n",
		delta.Summary.AddedRelations, delta.Summary.RemovedRelations)
	for _, e := range delta.AddedEntities {
		fmt.Fprintf(&b, "  + entity %s (%s) %q\n", e.ID, e.Type, e.Name)
	}
	for _, e := range delta.RemovedEntities {
		fmt.Fprintf(&b, "  - entity %s (%s) %q\n", e.ID, e.Type, e.Name)
	}
	for _, c := range delta.ChangedEntities {
		fmt.Fprintf(&b, "  ~ entity %s (%s): %s\n", c.ID, c.Type, strings.Join(c.Fields, ", "))
	}
	for _, r := range delta.AddedRelations {
		fmt.Fprintf(&b, "  + relation %s -[%s]-> %s%s\n", r.From, r.Type, r.To, formatValidWindow(r.ValidFrom, r.ValidTo))
	}
	for _, r := range delta.RemovedRelations {
		fmt.Fprintf(&b, "  - relation %s -[%s]-> %s%s\n", r.From, r.Type, r.To, formatValidWindow(r.ValidFrom, r.ValidTo))
	}
	return b.String()
}

func formatValidWindow(validFrom, validTo string) string {
	switch {
	case validFrom != "" && validTo != "":
		return fmt.Sprintf(" (valid_from %s, valid_to %s)", validFrom, validTo)
	case validFrom != "":
		return fmt.Sprintf(" (valid_from %s)", validFrom)
	case validTo != "":
		return fmt.Sprintf(" (valid_to %s)", validTo)
	default:
		return ""
	}
}

func readResultFile(path string) (alchemy.Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("graph_diff: reading %s: %w", path, err)
	}
	res, err := decodeResultJSON(b)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("graph_diff: parsing %s: %w", path, err)
	}
	return res, nil
}

func fetchJobResult(ctx context.Context, jobID string, opts Options) (alchemy.Result, error) {
	base := strings.TrimSpace(opts.AlchemyHTTP)
	if base == "" {
		base = strings.TrimSpace(os.Getenv("ALCHEMY_HTTP"))
	}
	if base == "" {
		return alchemy.Result{}, errors.New("graph_diff: job diff requires AlchemyHTTP server URL (-alchemy-http or ALCHEMY_HTTP)")
	}
	tok := strings.TrimSpace(opts.Token)
	if tok == "" && opts.TokenFile != "" {
		b, err := os.ReadFile(opts.TokenFile)
		if err != nil {
			return alchemy.Result{}, fmt.Errorf("graph_diff: reading token file: %w", err)
		}
		tok = strings.TrimSpace(string(b))
	}
	if tok == "" {
		tok = strings.TrimSpace(os.Getenv("ALCHEMY_TOKEN"))
	}
	u := strings.TrimRight(base, "/") + "/v1/jobs/" + url.PathEscape(jobID) + "/result"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("graph_diff: %w", err)
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("graph_diff: fetching %s: %w", u, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("graph_diff: reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return alchemy.Result{}, fmt.Errorf("graph_diff: %s returned HTTP %d: %s", u, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	res, err := decodeResultJSON(body)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("graph_diff: decoding job %s result: %w", jobID, err)
	}
	return res, nil
}

func decodeResultJSON(body []byte) (alchemy.Result, error) {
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
