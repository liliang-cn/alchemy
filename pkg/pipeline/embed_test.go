package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
)

// §3's last stage. The vectors are of the chunks the job actually carries, and
// each one names the chunk it belongs to by the job-wide index — two sources
// numbering their own chunks from zero would otherwise leave a vector naming
// two different pages.
func TestChunksAreEmbeddedAfterEverythingElse(t *testing.T) {
	emb := &fakeEmbedder{name: "fake-embed-3"}
	req := regionRequest(t, doc("eu.md", docEU))
	req.Models.Embedder = emb
	res, err := Run(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Chunks) == 0 {
		t.Fatal("no chunks")
	}
	if len(res.Vectors) != len(res.Chunks) {
		t.Fatalf("%d vectors for %d chunks", len(res.Vectors), len(res.Chunks))
	}
	byChunk := map[int]alchemy.Vector{}
	for _, v := range res.Vectors {
		if v.Model != "fake-embed-3" {
			t.Errorf("vector model = %q, want the embedder that produced it", v.Model)
		}
		byChunk[v.Chunk] = v
	}
	for _, c := range res.Chunks {
		if _, ok := byChunk[c.Index]; !ok {
			t.Errorf("chunk %d has no vector", c.Index)
		}
	}
	if got := len(emb.embedded()); got != len(res.Chunks) {
		t.Errorf("the embedder was given %d texts for %d chunks", got, len(res.Chunks))
	}
}

// A job with no embedder is not an error: pkg/embed documents a nil Embedder
// as "no vectors were asked for", and a caller who wants a graph and no
// vectors should not have to supply a model to be refused by.
func TestNoEmbedderMeansNoVectorsRatherThanAFailure(t *testing.T) {
	res, err := Run(context.Background(), regionRequest(t, doc("eu.md", docEU)), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Vectors) != 0 {
		t.Errorf("want no vectors without an embedder, got %d", len(res.Vectors))
	}
}

type errEmbedder struct {
	name string
	fn   func(ctx context.Context, texts []string) ([][]float32, error)
}

func (e *errEmbedder) Name() string { return e.name }
func (e *errEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	return e.fn(ctx, texts)
}

// An embedder outage must not discard a graph the LLM already extracted and
// verified: the result keeps its entities, relations and chunks, records zero
// vectors, and names every unvectored chunk in Unread with the reason.
func TestEmbedFailurePreservesExtractedGraphAndReportsUnread(t *testing.T) {
	baseline, err := Run(context.Background(), regionRequest(t, doc("eu.md", docEU)), nil)
	if err != nil {
		t.Fatalf("baseline Run: %v", err)
	}
	req := regionRequest(t, doc("eu.md", docEU))
	req.Models.Embedder = &errEmbedder{
		name: "down-embed",
		fn: func(context.Context, []string) ([][]float32, error) {
			return nil, errors.New("503 service unavailable")
		},
	}
	res, err := Run(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("Run failed on embedder outage, discarding the graph: %v", err)
	}
	if len(res.Entities) != len(baseline.Entities) || len(res.Relations) != len(baseline.Relations) {
		t.Fatalf("graph was lost: got entities=%d relations=%d, want %d/%d",
			len(res.Entities), len(res.Relations), len(baseline.Entities), len(baseline.Relations))
	}
	if len(res.Vectors) != 0 || res.Counts.Vectors != 0 {
		t.Fatalf("want 0 vectors, got len=%d count=%d", len(res.Vectors), res.Counts.Vectors)
	}
	if len(res.Unread) != len(res.Chunks) {
		t.Fatalf("unread = %d, want %d (one per unvectored chunk): %+v", len(res.Unread), len(res.Chunks), res.Unread)
	}
	if res.Counts.ChunksUnread != len(res.Unread) {
		t.Fatalf("Counts.ChunksUnread = %d, len(Unread) = %d", res.Counts.ChunksUnread, len(res.Unread))
	}
	for _, u := range res.Unread {
		if !strings.Contains(u.Reason, "503 service unavailable") {
			t.Errorf("unread reason %q missing endpoint error", u.Reason)
		}
	}
	sawEmbedBill := false
	for _, mc := range res.ModelCalls {
		if mc.Model == "down-embed" && mc.Stage == "embed" && mc.Calls > 0 {
			sawEmbedBill = true
		}
	}
	if !sawEmbedBill {
		t.Errorf("embed failure omitted from ModelCalls: %+v", res.ModelCalls)
	}
}

// A contract violation from the embedder (such as returning fewer vectors than
// requested) also preserves the extracted graph and reports every chunk that
// ended up without a vector.
func TestEmbedContractFailurePreservesGraphAndReportsUnvectoredChunks(t *testing.T) {
	req := regionRequest(t, doc("eu.md", docEU))
	req.Models.Embedder = &errEmbedder{
		name: "short-embed",
		fn: func(context.Context, []string) ([][]float32, error) {
			return [][]float32{}, nil
		},
	}
	res, err := Run(context.Background(), req, nil)
	if err != nil {
		t.Fatalf("Run failed on embedder contract error: %v", err)
	}
	if len(res.Entities) == 0 {
		t.Fatal("extracted entities were lost")
	}
	if len(res.Unread) != len(res.Chunks) {
		t.Fatalf("unread = %d, want %d: %+v", len(res.Unread), len(res.Chunks), res.Unread)
	}
}

// Caller cancellation during embedding still fails the run rather than
// presenting an aborted job as complete.
func TestEmbedCancellationStillFailsTheRun(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	req := regionRequest(t, doc("eu.md", docEU))
	req.Models.Embedder = &errEmbedder{
		name: "cancelling-embed",
		fn: func(context.Context, []string) ([][]float32, error) {
			cancel()
			return nil, context.Canceled
		},
	}
	_, err := Run(ctx, req, nil)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run err = %v, want context.Canceled", err)
	}
}
