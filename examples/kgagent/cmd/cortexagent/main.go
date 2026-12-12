// Command cortexagent pulls a finished alchemy job into a local CortexDB
// database and runs an agent-go reasoning loop over it using pkg/agenttool.
//
// Example against a local alchemy server and local Ollama:
//
//	cortexagent -alchemy-addr 127.0.0.1:47311 -token-file token \
//	  "If k3s-eu-west-1 goes down, which services, databases and owners are impacted?"
//
// Omit the question to enter an interactive multi-turn session.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/liliang-cn/agent-go/v3/pkg/agent"
	"github.com/liliang-cn/agent-go/v3/pkg/domain"
	"github.com/liliang-cn/agent-go/v3/pkg/providers"

	"github.com/liliang-cn/alchemy/connectors/cortexdb"
	"github.com/liliang-cn/alchemy/pkg/agenttool"
	"github.com/liliang-cn/alchemy/pkg/recall"
	"github.com/liliang-cn/alchemy/pkg/sink"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
)

const reasoningPrompt = agenttool.Prompt + `

For multi-hop reasoning and impact analysis:
- Walk multiple hops with graph_claims when a question spans indirect dependencies (e.g. Cluster <- Service <- Owner, or Service -> Database).
- Call graph_describe and graph_cite on key entities to inspect attributes and source passages before answering.
- State the concrete reasoning path hop by hop, distinguish stated vs inferred claims, and reply in the same language as the user's question.`

type config struct {
	alchemyAddr string
	tokenFile   string
	jobID       string
	dbPath      string
	loadName    string
	baseURL     string
	model       string
	apiKeyFile  string
	question    string
}

func main() {
	if err := run(os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "cortexagent:", err)
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string) error {
	cfg, err := parseFlags(args, getenv)
	if err != nil {
		return err
	}
	ctx := context.Background()

	loader, err := cortexdb.Open(cfg.dbPath, cortexdb.Options{})
	if err != nil {
		return fmt.Errorf("open cortexdb %s: %w", cfg.dbPath, err)
	}
	defer loader.Close()

	loadID := cfg.loadName
	if cfg.alchemyAddr != "" {
		syncedID, err := syncJobIntoCortexDB(ctx, cfg, getenv, loader)
		if err != nil {
			return err
		}
		if loadID == "" {
			loadID = syncedID
		}
	}
	if loadID == "" {
		return errors.New("pass -load when not syncing from -alchemy-addr")
	}

	apiKey, err := resolveAPIKey(cfg.apiKeyFile, getenv)
	if err != nil {
		return err
	}

	provider, err := providers.NewOpenAILLMProvider(&domain.OpenAIProviderConfig{
		APIKey:   apiKey,
		BaseURL:  cfg.baseURL,
		LLMModel: cfg.model,
	})
	if err != nil {
		return fmt.Errorf("build LLM provider: %w", err)
	}

	var reader recall.Reader = loader
	g := &agenttool.Graph{Reader: reader, Load: loadID}

	svc, err := agent.New("cortexagent").
		WithLLM(provider).
		WithSystemPrompt(reasoningPrompt).
		Build()
	if err != nil {
		return fmt.Errorf("build agent: %w", err)
	}
	defer svc.Close()

	for _, t := range g.Tools() {
		svc.AddToolWithMetadata(t.Name, t.Description, t.Schema, t.Do,
			agent.ToolMetadata{ReadOnly: t.ReadOnly(), ConcurrencySafe: true})
	}

	if cfg.question != "" {
		return askOnce(ctx, svc, g, cfg.question)
	}
	return repl(ctx, svc, g)
}

func parseFlags(args []string, getenv func(string) string) (config, error) {
	fs := flag.NewFlagSet("cortexagent", flag.ContinueOnError)
	var cfg config
	fs.StringVar(&cfg.alchemyAddr, "alchemy-addr", envOr(getenv, "ALCHEMY_ADDR", ""), "alchemy gRPC address to pull a job from (empty: read existing -db/-load)")
	fs.StringVar(&cfg.tokenFile, "token-file", getenv("ALCHEMY_TOKEN_FILE"), "file holding the alchemy bearer token")
	fs.StringVar(&cfg.jobID, "job", "", "alchemy job id to load (empty: latest succeeded job)")
	fs.StringVar(&cfg.dbPath, "db", filepath.Join(os.TempDir(), "alchemy-cortexagent.db"), "local CortexDB sqlite path")
	fs.StringVar(&cfg.loadName, "load", "", "load name inside CortexDB (default: job id)")
	fs.StringVar(&cfg.baseURL, "base-url", firstNonEmpty(getenv("OPENAI_BASE_URL"), getenv("CPA_BASE_URL"), "http://127.0.0.1:11434/v1"), "OpenAI-compatible LLM base URL")
	fs.StringVar(&cfg.model, "model", firstNonEmpty(getenv("OPENAI_MODEL"), getenv("CPA_MODEL"), "qwen3.5:9b-mlx"), "LLM model name")
	fs.StringVar(&cfg.apiKeyFile, "api-key-file", getenv("CPA_API_KEY_FILE"), "file holding the LLM API key (never pass secrets on the CLI)")

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}
	if fs.NArg() > 0 {
		cfg.question = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	return cfg, nil
}

func syncJobIntoCortexDB(ctx context.Context, cfg config, getenv func(string) string, loader *cortexdb.Loader) (string, error) {
	token, err := readAlchemyToken(cfg.tokenFile, getenv)
	if err != nil {
		return "", err
	}
	authCtx := metadata.AppendToOutgoingContext(ctx, "authorization", "Bearer "+token)

	cc, err := grpc.NewClient(cfg.alchemyAddr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64<<20)))
	if err != nil {
		return "", fmt.Errorf("dial alchemy %s: %w", cfg.alchemyAddr, err)
	}
	defer cc.Close()
	cli := alchemyv1.NewAlchemyClient(cc)

	jobID := cfg.jobID
	if jobID == "" {
		listed, err := cli.ListJobs(authCtx, &alchemyv1.ListJobsRequest{})
		if err != nil {
			return "", fmt.Errorf("list jobs: %w", err)
		}
		for _, item := range listed.GetJobs() {
			if item.GetJob().GetState() == alchemyv1.JobState_JOB_STATE_SUCCEEDED {
				jobID = item.GetJob().GetId()
				fmt.Fprintf(os.Stderr, "[sync] selected latest succeeded job %s (%s)\n",
					jobID[:min(12, len(jobID))], strings.Join(item.GetSources(), ", "))
				break
			}
		}
		if jobID == "" {
			return "", errors.New("no succeeded job found on alchemy server")
		}
	}

	st, err := cli.StreamResult(authCtx, &alchemyv1.GetResultRequest{JobId: jobID})
	if err != nil {
		return "", fmt.Errorf("stream result for job %s: %w", jobID, err)
	}
	var pages []*alchemyv1.ResultPage
	for {
		p, err := st.Recv()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("recv result page for job %s: %w", jobID, err)
		}
		pages = append(pages, p)
	}
	res, err := wire.Pages(pages)
	if err != nil {
		return "", fmt.Errorf("decode result pages: %w", err)
	}

	loadName := cfg.loadName
	if loadName == "" {
		loadName = jobID
	}
	rep, err := sink.Load(ctx, loader, res, sink.Options{Load: loadName, Replace: true})
	if err != nil {
		return "", fmt.Errorf("load job %s into cortexdb: %w", jobID, err)
	}
	fmt.Fprintf(os.Stderr, "[cortexdb] loaded %q into %s: %d entities, %d relations, %d chunks\n",
		rep.Load, cfg.dbPath, rep.Entities, rep.Relations, rep.Chunks)
	return rep.Load, nil
}

func askOnce(ctx context.Context, svc *agent.Service, g *agenttool.Graph, question string) error {
	before := len(g.Calls())
	fmt.Printf("Q: %s\n\n", question)
	res, err := svc.Run(ctx, question)
	if err != nil {
		return err
	}
	fmt.Println("─── ANSWER ───")
	fmt.Println(res.Text())

	calls := g.Calls()[before:]
	fmt.Printf("\n─── TOOL CALLS (%d) ───\n", len(calls))
	for i, c := range calls {
		fmt.Printf("  %d. %s\n", i+1, c)
	}
	return nil
}

func repl(ctx context.Context, svc *agent.Service, g *agenttool.Graph) error {
	fmt.Println("cortexagent interactive mode (type 'exit' to quit)")
	sc := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\n> ")
		if !sc.Scan() {
			return sc.Err()
		}
		q := strings.TrimSpace(sc.Text())
		if q == "" {
			continue
		}
		if q == "exit" || q == "quit" {
			return nil
		}
		if err := askOnce(ctx, svc, g, q); err != nil {
			fmt.Fprintln(os.Stderr, "ERR:", err)
		}
	}
}

func readAlchemyToken(path string, getenv func(string) string) (string, error) {
	if path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("read token file: %w", err)
		}
		t := strings.TrimSpace(string(b))
		if t == "" {
			return "", fmt.Errorf("token file %s is empty", path)
		}
		return t, nil
	}
	if t := strings.TrimSpace(getenv("ALCHEMY_TOKEN")); t != "" {
		return t, nil
	}
	return "", errors.New("alchemy token required: pass -token-file or set ALCHEMY_TOKEN")
}

func resolveAPIKey(file string, getenv func(string) string) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("read api-key-file: %w", err)
		}
		k := strings.TrimSpace(string(b))
		if k == "" {
			return "", fmt.Errorf("api-key-file %s is empty", file)
		}
		return k, nil
	}
	if k := firstNonEmpty(getenv("OPENAI_API_KEY"), getenv("CPA_API_KEY")); k != "" {
		return k, nil
	}
	// Local OpenAI-compatible servers such as Ollama accept a placeholder key.
	return "ollama", nil
}

func envOr(getenv func(string) string, k, fallback string) string {
	if v := strings.TrimSpace(getenv(k)); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}
