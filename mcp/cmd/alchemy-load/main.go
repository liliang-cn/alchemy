// Command alchemy-load writes one finished alchemy job into a graph store, so
// that alchemy-mcp — or anything else that reads that store — can answer from
// it.
//
// It is the step between the service and the store. The service returns a
// graph and keeps nothing (DESIGN.md §4): its result lives in memory until the
// job expires. Until this command existed, getting a result into a store meant
// writing Go against the connectors, and the MCP server had nothing to read.
//
//	alchemy-load -addr 127.0.0.1:7431 -job <id> -store cortexdb -uri graph.db
//	alchemy-mcp  -store cortexdb -uri graph.db -load <id>
//
// A job held for review is refused, not loaded: §7.3 says a graph that
// contradicts itself, or one a person was asked to sign off and has not, is
// not a finished graph. -wait polls until the job settles, so the command can
// be started beside CreateJob and left to finish the pipeline.
//
// The bearer token comes from -token-file or ALCHEMY_TOKEN_FILE, and store
// credentials from the ALCHEMY_MCP_* variables alchemy-mcp reads: nothing
// secret is ever on the command line.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"

	"github.com/liliang-cn/alchemy/mcp/stores"
	"github.com/liliang-cn/alchemy/pkg/sink"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
)

func main() {
	if err := run(os.Args[1:], os.Getenv); err != nil {
		fmt.Fprintln(os.Stderr, "alchemy-load: "+err.Error())
		os.Exit(1)
	}
}

func run(args []string, getenv func(string) string) error {
	fs := flag.NewFlagSet("alchemy-load", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:7431", "the alchemy service's gRPC address")
	tokenFile := fs.String("token-file", getenv("ALCHEMY_TOKEN_FILE"), "file containing the bearer token")
	job := fs.String("job", "", "the job whose result to load")
	store := fs.String("store", "", "which store to write into: "+strings.Join(stores.Names, ", "))
	uri := fs.String("uri", "", "how to reach it (bolt/neo4j URL, Qdrant or SPARQL base URL, CortexDB file path)")
	collection := fs.String("collection", "", "the Qdrant collection (qdrant only)")
	load := fs.String("load", "", "the name the load is kept under (default: the job id)")
	replace := fs.Bool("replace", false, "replace a load of the same name instead of refusing")
	wait := fs.Duration("wait", 0, "how long to wait for a running job to finish (0: do not wait)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *job == "" || *store == "" {
		fs.Usage()
		return errors.New("-job and -store are required")
	}
	if *load == "" {
		*load = *job
	}
	token, err := readToken(*tokenFile)
	if err != nil {
		return err
	}

	ctx := metadata.AppendToOutgoingContext(context.Background(), "authorization", "Bearer "+token)
	cc, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(64<<20)))
	if err != nil {
		return fmt.Errorf("dialling %s: %w", *addr, err)
	}
	defer cc.Close()
	cli := alchemyv1.NewAlchemyClient(cc)

	if err := settled(ctx, cli, *job, *wait); err != nil {
		return err
	}
	pages, err := fetch(ctx, cli, *job)
	if err != nil {
		return err
	}
	res, err := wire.Pages(pages)
	if err != nil {
		return err
	}

	s, closeIt, err := stores.Open(ctx, stores.Target{Name: *store, URI: *uri, Collection: *collection})
	if err != nil {
		return err
	}
	defer closeIt()
	rep, err := sink.Load(ctx, s, res, sink.Options{Load: *load, Replace: *replace})
	if err != nil {
		return fmt.Errorf("loading job %s into %s as %q: %w", *job, *store, *load, err)
	}
	fmt.Printf("loaded job %s into %s as %q: %d entities, %d relations, %d chunks, %d vectors\n",
		*job, *store, rep.Load, rep.Entities, rep.Relations, rep.Chunks, rep.Vectors)
	fmt.Printf("ask it: alchemy-mcp -store %s -uri %s -load %s\n", *store, *uri, rep.Load)
	return nil
}

// settled waits for the job to stop running and refuses any state but
// succeeded. A held job is named as such, because the remedy — answer its
// review queue — is different from a failed one's.
func settled(ctx context.Context, cli alchemyv1.AlchemyClient, id string, wait time.Duration) error {
	deadline := time.Now().Add(wait)
	for {
		job, err := cli.GetJob(ctx, &alchemyv1.GetJobRequest{JobId: id})
		if err != nil {
			return fmt.Errorf("job %s: %w", id, err)
		}
		switch st := job.GetState(); st {
		case alchemyv1.JobState_JOB_STATE_SUCCEEDED:
			return nil
		case alchemyv1.JobState_JOB_STATE_PENDING, alchemyv1.JobState_JOB_STATE_RUNNING:
			if time.Now().After(deadline) {
				return fmt.Errorf("job %s is %s; pass -wait to wait for it", id, st)
			}
		case alchemyv1.JobState_JOB_STATE_NEEDS_REVIEW:
			if time.Now().After(deadline) {
				return fmt.Errorf("job %s is held for review; answer its queue (the /ui view or Decide) and run this again", id)
			}
		default:
			return fmt.Errorf("job %s is %s and has no result to load: %s", id, st, job.GetError())
		}
		time.Sleep(2 * time.Second)
	}
}

func fetch(ctx context.Context, cli alchemyv1.AlchemyClient, id string) ([]*alchemyv1.ResultPage, error) {
	st, err := cli.StreamResult(ctx, &alchemyv1.GetResultRequest{JobId: id})
	if err != nil {
		return nil, fmt.Errorf("result of job %s: %w", id, err)
	}
	var pages []*alchemyv1.ResultPage
	for {
		p, err := st.Recv()
		if errors.Is(err, io.EOF) {
			return pages, nil
		}
		if err != nil {
			return nil, fmt.Errorf("result of job %s: %w", id, err)
		}
		pages = append(pages, p)
	}
}

func readToken(path string) (string, error) {
	if path == "" {
		return "", errors.New("no token: pass -token-file or set ALCHEMY_TOKEN_FILE")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("reading the token: %w", err)
	}
	t := strings.TrimSpace(string(b))
	if t == "" {
		return "", fmt.Errorf("the token file %s is empty", path)
	}
	return t, nil
}
