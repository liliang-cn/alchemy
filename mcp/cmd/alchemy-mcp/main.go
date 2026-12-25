// Command alchemy-mcp serves one Alchemy knowledge graph to any MCP client
// over stdio (Claude Code, Cursor, Codex, Antigravity) or Streamable HTTP
// (-http, for remote/containerized agent harnesses).
//
// Three source modes (zero-DB or store-backed):
//
//	alchemy-mcp -file graph.json
//	alchemy-mcp -alchemy-http http://127.0.0.1:7432 -job <job-id>
//	alchemy-mcp -store cortexdb -uri graph.db -load <load-id>
//
// Credentials come from the environment (or -token-file) and never from a flag:
//
//	ALCHEMY_TOKEN / ALCHEMY_TOKEN_FILE       -alchemy-http bearer token
//	ALCHEMY_MCP_USER, ALCHEMY_MCP_PASSWORD   neo4j
//	ALCHEMY_MCP_DSN                          pgvector  (-uri is ignored)
//	ALCHEMY_MCP_TOKEN                        dgraph, when the alpha has ACL on
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liliang-cn/alchemy/mcp"
	"github.com/liliang-cn/alchemy/mcp/stores"
	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/recall"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func main() {
	fs := flag.NewFlagSet("alchemy-mcp", flag.ContinueOnError)
	filePath := fs.String("file", "", "serve a local alchemy.Result JSON file directly (zero DB)")
	alchemyHTTP := fs.String("alchemy-http", os.Getenv("ALCHEMY_HTTP"), "live alchemy HTTP base URL (with -job, zero DB)")
	jobID := fs.String("job", "", "finished job ID on -alchemy-http")
	tokenFile := fs.String("token-file", os.Getenv("ALCHEMY_TOKEN_FILE"), "file containing bearer token for -alchemy-http")
	store := fs.String("store", "", "which store holds the graph: "+strings.Join(stores.Names, ", "))
	uri := fs.String("uri", "", "how to reach it (bolt/neo4j URL, Qdrant or SPARQL base URL, CortexDB file path)")
	collection := fs.String("collection", "", "the Qdrant collection (qdrant only)")
	load := fs.String("load", "", "the load to answer from; required with -store")
	httpAddr := fs.String("http", "", "serve Streamable HTTP MCP on this address instead of stdio (e.g. 127.0.0.1:47320)")

	if err := fs.Parse(os.Args[1:]); err != nil {
		os.Exit(2)
	}

	ctx := context.Background()
	var (
		reader  recall.Reader
		loadID  string
		closeIt = func() {}
		err     error
	)

	switch {
	case *filePath != "":
		res, err := readResultFile(*filePath)
		if err != nil {
			fail(err.Error())
		}
		loadID = *load
		if loadID == "" {
			if res.Job != "" {
				loadID = res.Job
			} else {
				loadID = "local"
			}
		}
		reader = recall.FromResult(loadID, res)
	case *jobID != "":
		base := *alchemyHTTP
		if base == "" {
			base = "http://127.0.0.1:7432"
		}
		res, err := fetchJobResult(ctx, base, *jobID, *tokenFile)
		if err != nil {
			fail(err.Error())
		}
		loadID = *jobID
		reader = recall.FromResult(loadID, res)
	case *store != "":
		if *load == "" {
			fs.Usage()
			fail("-load is required with -store; a server with no load would be answering from whichever import it happened to find")
		}
		reader, closeIt, err = stores.Open(ctx, stores.Target{Name: *store, URI: *uri, Collection: *collection})
		if err != nil {
			fail(err.Error())
		}
		loadID = *load
	default:
		fs.Usage()
		fail("specify one source: -file <graph.json>, -alchemy-http <url> -job <id>, or -store <name> -uri <uri> -load <id>")
	}
	defer closeIt()

	server, _ := mcp.ServeWithOptions(reader, loadID, mcp.Options{
		AlchemyHTTP: *alchemyHTTP,
		TokenFile:   *tokenFile,
	})
	if *httpAddr != "" {
		handler := sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return server }, nil)
		mux := http.NewServeMux()
		mux.Handle("/mcp", handler)
		mux.Handle("/", handler)
		fmt.Fprintf(os.Stderr, "alchemy-mcp listening on http://%s/mcp (load=%s)\n", *httpAddr, loadID)
		if err := http.ListenAndServe(*httpAddr, mux); err != nil {
			fail(err.Error())
		}
		return
	}

	// stdio transport: nothing is logged to stdout because stdout carries MCP JSON-RPC.
	if err := server.Run(ctx, &sdk.StdioTransport{}); err != nil {
		fail(err.Error())
	}
}

func readResultFile(path string) (alchemy.Result, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("reading %s: %w", path, err)
	}
	res, err := decodeResult(b)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("parsing %s: %w", path, err)
	}
	return res, nil
}

func fetchJobResult(ctx context.Context, base, jobID, tokenFile string) (alchemy.Result, error) {
	tok := strings.TrimSpace(os.Getenv("ALCHEMY_TOKEN"))
	if tokenFile != "" {
		b, err := os.ReadFile(tokenFile)
		if err != nil {
			return alchemy.Result{}, fmt.Errorf("reading token file: %w", err)
		}
		tok = strings.TrimSpace(string(b))
	}
	u := strings.TrimRight(base, "/") + "/v1/jobs/" + url.PathEscape(jobID) + "/result"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return alchemy.Result{}, err
	}
	if tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("fetching %s: %w", u, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("reading response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return alchemy.Result{}, fmt.Errorf("%s returned HTTP %d: %s", u, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	res, err := decodeResult(body)
	if err != nil {
		return alchemy.Result{}, fmt.Errorf("decoding job %s result: %w", jobID, err)
	}
	return res, nil
}

func decodeResult(body []byte) (alchemy.Result, error) {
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

func fail(msg string) {
	// stderr, never stdout: stdout is the protocol.
	fmt.Fprintln(os.Stderr, "alchemy-mcp: "+msg)
	os.Exit(1)
}
