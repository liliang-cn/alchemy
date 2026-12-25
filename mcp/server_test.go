package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liliang-cn/alchemy/mcp"
	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/diff"
	"github.com/liliang-cn/alchemy/pkg/recall"
)

// A real client over a real transport against a fake store: the point of these
// is the protocol, not the database.
func connect(t *testing.T, load string) *sdk.ClientSession {
	t.Helper()
	server, _ := mcp.Serve(&store{}, load)
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func callTool(t *testing.T, cs *sdk.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	var b strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			b.WriteString(tc.Text)
		}
	}
	return b.String(), res.IsError
}

// Every question pkg/recall answers is offered, under the tool layer's own name
// and description. Writing the descriptions again in this package is how one
// tool comes to say two different things to two clients, and the description is
// the part that has repeatedly been the defect.
func TestTheEightQuestionsAreOffered(t *testing.T) {
	cs := connect(t, "ld-1")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	got := map[string]*sdk.Tool{}
	for _, tool := range res.Tools {
		got[tool.Name] = tool
	}
	for _, want := range []string{
		"graph_find", "graph_types", "graph_of_type", "graph_describe",
		"graph_claims", "graph_contributors", "graph_cite", "graph_open_questions",
		"graph_diff",
	} {
		tool, ok := got[want]
		if !ok {
			t.Errorf("%s is not offered", want)
			continue
		}
		if tool.Description == "" {
			t.Errorf("%s has no description; the description is what the model reads", want)
		}
		// Declared read-only, so a client may collapse a repeated call. A client
		// that has to guess assumes it may not, and the cost of not saying so
		// was measured at twenty-five calls for thirteen distinct questions.
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("%s is not declared read-only", want)
		}
	}
	if len(res.Tools) != 9 {
		t.Errorf("%d tools offered, want 9", len(res.Tools))
	}
}

// Two of the eight are reached with no argument at all: graph_open_questions
// asks for everything that way, and graph_cite is handed a marker with no chunk.
func TestAToolWithNoArgumentsIsCallable(t *testing.T) {
	cs := connect(t, "ld-1")
	out, isErr := callTool(t, cs, "graph_open_questions", nil)
	if isErr {
		t.Fatalf("graph_open_questions with no arguments failed: %s", out)
	}
	if !strings.Contains(out, "Nadia") {
		t.Errorf("with no argument the tool answered %q; it must return every open question", out)
	}
}

// What the graph says about its own limits is an ANSWER, not an error.
//
// The tool layer turns a citation that does not resolve, a chunkless claim and
// a name nothing matches into prose written for the model to read — those were
// measured decisions, and marking them isError would put them in the same
// category as a store being down. isError is reserved for what the model cannot
// act on, and the split is already in the tool layer: it renders those three
// and lets a real failure through as an error.
func TestWhatTheGraphCannotAnswerIsStillAnAnswer(t *testing.T) {
	cs := connect(t, "ld-1")

	out, isErr := callTool(t, cs, "graph_cite", map[string]any{"source": "profile.pdf", "chunk": "99"})
	if isErr {
		t.Errorf("an unresolvable citation was reported as a tool failure: %q", out)
	}
	if !strings.Contains(out, "do not treat it as evidence") {
		t.Errorf("the model was not told why: %q", out)
	}

	// The other outcome, which says the opposite about how far to trust the
	// claim and must not read as a refusal.
	out, isErr = callTool(t, cs, "graph_cite", map[string]any{"source": "team.json"})
	if isErr {
		t.Errorf("a chunkless claim was reported as a tool failure: %q", out)
	}
	if !strings.Contains(out, "nothing to quote") || strings.Contains(out, "do not treat it as evidence") {
		t.Errorf("a chunkless claim answered %q", out)
	}
}

// A real failure — the load is not in the store — does come back as an error
// result, with the reason in it. The model is told, rather than handed an empty
// answer it would read as "the graph does not say".
func TestAStoreLevelFailureIsReportedAsOne(t *testing.T) {
	cs := connect(t, "ld-does-not-exist")
	out, isErr := callTool(t, cs, "graph_cite", map[string]any{"source": "profile.pdf", "chunk": "14"})
	if !isErr {
		t.Errorf("citing against an absent load was not reported as a failure: %q", out)
	}
	if !strings.Contains(out, "finished load") {
		t.Errorf("the failure does not say what was wrong: %q", out)
	}
}

// A client that helpfully sends a JSON number must not silently lose it.
//
// Every schema here declares strings, because that is what a model reliably
// produces. A limit arriving as the number 2 would reach the tool layer as a
// float64, be read as the empty string, and fall back to the default — so a
// request for two entities would quietly return two hundred.
func TestANumericArgumentSurvivesAsTheNumberItWas(t *testing.T) {
	cs := connect(t, "ld-1")
	out, isErr := callTool(t, cs, "graph_of_type", map[string]any{"type": "Person", "limit": 2})
	if isErr {
		t.Fatalf("graph_of_type failed: %s", out)
	}
	if n := strings.Count(out, "id=person:"); n != 2 {
		t.Errorf("a limit sent as the JSON number 2 returned %d entities: %q", n, out)
	}
	if !strings.Contains(out, "shown") {
		t.Errorf("the truncated page does not say it is one: %q", out)
	}
}

// The load is the operator's choice, fixed when the server starts. A model
// choosing it per call would be choosing which import to answer from, with
// nothing in the question to tell it — which is the bug the load parameter
// exists to prevent, moved one layer out.
func TestTheLoadIsNotSomethingTheModelCanChoose(t *testing.T) {
	cs := connect(t, "ld-1")
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	for _, tool := range res.Tools {
		b, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("schema of %s: %v", tool.Name, err)
		}
		if strings.Contains(string(b), "load") {
			t.Errorf("%s takes a load argument: %s", tool.Name, b)
		}
	}
	// A server pointed at a load the store does not hold answers nothing,
	// rather than answering from the one it does hold.
	other := connect(t, "ld-does-not-exist")
	if out, _ := callTool(t, other, "graph_find", map[string]any{"name": "Mira"}); strings.Contains(out, "person:mira") {
		t.Errorf("a server scoped to an absent load answered from another one: %q", out)
	}
}

// store is the smallest reader that exercises the protocol.
type store struct{}

func (s *store) people() []recall.Node {
	return []recall.Node{
		{ID: "person:ada", Type: "Person", Name: "Ada"},
		{ID: "person:mira", Type: "Person", Name: "Mira"},
		{ID: "person:nadia", Type: "Person", Name: "Nadia"},
	}
}

func (s *store) Find(_ context.Context, load, name string, limit int) (recall.Found, error) {
	if load != "ld-1" {
		return recall.Found{Nodes: []recall.Node{}}, nil
	}
	var hits []recall.Node
	for _, n := range s.people() {
		if strings.Contains(strings.ToLower(n.Name), strings.ToLower(name)) {
			hits = append(hits, n)
		}
	}
	return pageOf(hits, limit), nil
}

func (s *store) OfType(_ context.Context, load, typ string, limit int) (recall.Found, error) {
	if load != "ld-1" || typ != "Person" {
		return recall.Found{Nodes: []recall.Node{}}, nil
	}
	return pageOf(s.people(), limit), nil
}

func pageOf(hits []recall.Node, limit int) recall.Found {
	found := recall.Found{Total: len(hits), Nodes: hits}
	if found.Nodes == nil {
		found.Nodes = []recall.Node{}
	}
	if len(hits) > limit {
		found.Nodes = hits[:limit]
	}
	return found
}

func (s *store) Types(_ context.Context, load string) ([]recall.TypeCount, error) {
	if load != "ld-1" {
		return nil, nil
	}
	return []recall.TypeCount{{Type: "Person", Count: 3}}, nil
}

func (s *store) Claims(context.Context, string, string) ([]recall.Claim, error) { return nil, nil }

func (s *store) Describe(context.Context, string, string) (recall.Description, error) {
	return recall.Description{}, nil
}

func (s *store) Contributions(context.Context, string, string) (recall.Contributions, error) {
	return recall.Contributions{}, nil
}

func (s *store) Cite(_ context.Context, load, source string, index int) (recall.Citation, error) {
	if load != "ld-1" {
		return recall.Citation{}, fmt.Errorf("%w: %q is not a finished load in this store", recall.ErrNoLoad, load)
	}
	if index < 0 {
		return recall.Citation{}, recall.ErrNoChunk
	}
	if source == "profile.pdf" && index == 14 {
		return recall.Citation{Source: source, Index: 14, Start: 0, End: 5, Text: "Mira."}, nil
	}
	return recall.Citation{}, recall.ErrNoCitation
}

func (s *store) Unanswered(_ context.Context, load, about string) ([]recall.Question, error) {
	if load != "ld-1" {
		return nil, nil
	}
	q := recall.Question{
		Signal: alchemy.DuplicateNameAffix, Subject: "Nadia ~ Nadia Okonkwo",
		Detail: "one name is the other with a word added",
		Left:   "Nadia", Right: "Nadia Okonkwo",
	}
	if about == "" || strings.Contains(strings.ToLower(q.Subject), strings.ToLower(about)) {
		return []recall.Question{q}, nil
	}
	return nil, nil
}

func TestGroundingRulesPromptAndServeResult(t *testing.T) {
	res := alchemy.Result{
		Job: "job-mem",
		Entities: []alchemy.Entity{
			{ID: "svc:alchemy", Type: "Service", Name: "alchemy-svc", Provenance: alchemy.Provenance{Source: "topo.json", Chunk: -1, Producer: alchemy.ProducerGraphImport}},
		},
	}
	server, _ := mcp.ServeResult(res, "")
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	out, isErr := callTool(t, cs, "graph_find", map[string]any{"name": "alchemy"})
	if isErr || !strings.Contains(out, "alchemy-svc") {
		t.Fatalf("ServeResult graph_find = %q, isErr=%v", out, isErr)
	}

	pr, err := cs.GetPrompt(ctx, &sdk.GetPromptParams{Name: "alchemy_grounding_rules"})
	if err != nil {
		t.Fatalf("GetPrompt: %v", err)
	}
	if len(pr.Messages) != 1 {
		t.Fatalf("prompt messages = %d, want 1", len(pr.Messages))
	}
	tc, ok := pr.Messages[0].Content.(*sdk.TextContent)
	if !ok || !strings.Contains(tc.Text, "[source#chunk]") {
		t.Fatalf("unexpected prompt content: %#v", pr.Messages[0].Content)
	}
}

func TestGraphClaimsAndCiteSurfaceEvidenceFieldsOverMCP(t *testing.T) {
	res := alchemy.Result{
		Job: "job-ev",
		Entities: []alchemy.Entity{
			{ID: "p1", Type: "Person", Name: "Alice", Provenance: alchemy.Provenance{Source: "bio.pdf", Chunk: 0, Producer: alchemy.ProducerLLMExtract}},
			{ID: "o1", Type: "Org", Name: "Halcyon", Provenance: alchemy.Provenance{Source: "bio.pdf", Chunk: 0, Producer: alchemy.ProducerLLMExtract}},
		},
		Relations: []alchemy.Relation{
			{
				From: "p1", To: "o1", Type: "WORKS_FOR",
				ValidFrom: "2024-01-01", ValidTo: "2026-01-01",
				Provenance: alchemy.Provenance{
					Source: "bio.pdf", Chunk: 0, Producer: alchemy.ProducerLLMExtract,
					Quote: "Alice worked at Halcyon from 2024 to 2026.",
				},
			},
		},
		Chunks: []alchemy.Chunk{
			{Index: 0, Source: "bio.pdf", Locator: "page 2", Start: 10, End: 52, Text: "Alice worked at Halcyon from 2024 to 2026."},
		},
	}
	server, _ := mcp.ServeResult(res, "")
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	claimsOut, isErr := callTool(t, cs, "graph_claims", map[string]any{"id": "p1"})
	if isErr {
		t.Fatalf("graph_claims error: %s", claimsOut)
	}
	for _, want := range []string{"valid_from 2024-01-01", "valid_to 2026-01-01", `quote="Alice worked at Halcyon from 2024 to 2026."`} {
		if !strings.Contains(claimsOut, want) {
			t.Errorf("graph_claims missing %q: %s", want, claimsOut)
		}
	}

	citeOut, isErr := callTool(t, cs, "graph_cite", map[string]any{"source": "bio.pdf", "chunk": 0})
	if isErr {
		t.Fatalf("graph_cite error: %s", citeOut)
	}
	if !strings.Contains(citeOut, "page 2") {
		t.Errorf("graph_cite missing locator: %s", citeOut)
	}
}

func TestGraphDiffComparesFilesAndJobs(t *testing.T) {
	v1 := alchemy.Result{
		Job: "job-1",
		Entities: []alchemy.Entity{
			{ID: "e1", Type: "Service", Name: "Gateway", Attributes: map[string]any{"port": "80"}},
			{ID: "e2", Type: "Service", Name: "Legacy"},
		},
		Relations: []alchemy.Relation{
			{From: "e1", To: "e2", Type: "CALLS"},
		},
	}
	v2 := alchemy.Result{
		Job: "job-2",
		Entities: []alchemy.Entity{
			{ID: "e1", Type: "Service", Name: "Edge Gateway", Attributes: map[string]any{"port": "443"}},
			{ID: "e3", Type: "Database", Name: "Postgres"},
		},
		Relations: []alchemy.Relation{
			{From: "e1", To: "e3", Type: "STORES_IN", ValidFrom: "2026-01-01"},
		},
	}

	dir := t.TempDir()
	basePath := filepath.Join(dir, "base.json")
	headPath := filepath.Join(dir, "head.json")
	b1, _ := json.Marshal(v1)
	b2, _ := json.Marshal(v2)
	if err := os.WriteFile(basePath, b1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(headPath, b2, 0o644); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer secret-tok" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/jobs/job-1/result":
			w.Write(b1)
		case "/v1/jobs/job-2/result":
			w.Write(b2)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	server, _ := mcp.ServeWithOptions(&store{}, "ld-1", mcp.Options{
		AlchemyHTTP: srv.URL,
		Token:       "secret-tok",
		HTTPClient:  srv.Client(),
	})
	ct, st := sdk.NewInMemoryTransports()
	ctx := context.Background()
	if _, err := server.Connect(ctx, st, nil); err != nil {
		t.Fatalf("server connect: %v", err)
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "0"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	// File diff (text format)
	out, isErr := callTool(t, cs, "graph_diff", map[string]any{
		"base_file": basePath,
		"head_file": headPath,
	})
	if isErr {
		t.Fatalf("graph_diff files error: %s", out)
	}
	for _, want := range []string{"+1 added, -1 removed, ~1 changed", "+ entity e3", "- entity e2", "~ entity e1", "+ relation e1 -[STORES_IN]-> e3", "valid_from 2026-01-01"} {
		if !strings.Contains(out, want) {
			t.Errorf("graph_diff text output missing %q:\n%s", want, out)
		}
	}

	// Job diff (JSON format)
	jsonOut, isErr := callTool(t, cs, "graph_diff", map[string]any{
		"base_job_id": "job-1",
		"head_job_id": "job-2",
		"format":      "json",
	})
	if isErr {
		t.Fatalf("graph_diff jobs error: %s", jsonOut)
	}
	var got diff.Result
	if err := json.Unmarshal([]byte(jsonOut), &got); err != nil {
		t.Fatalf("graph_diff JSON unmarshal: %v\n%s", err, jsonOut)
	}
	if got.Summary.AddedEntities != 1 || got.Summary.RemovedEntities != 1 || got.Summary.ChangedEntities != 1 {
		t.Errorf("unexpected summary: %+v", got.Summary)
	}

	// Missing arguments return tool error
	errOut, isErr := callTool(t, cs, "graph_diff", map[string]any{})
	if !isErr || !strings.Contains(errOut, "missing base snapshot") {
		t.Errorf("expected error for missing args, got isErr=%v out=%q", isErr, errOut)
	}
}
