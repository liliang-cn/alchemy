package gateway_test

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/gateway"
	"github.com/liliang-cn/alchemy/pkg/service"
)

func TestUIEventsStreamsWatchJobAsSSE(t *testing.T) {
	f := serve(t, harness{run: func(ctx context.Context, _ string, _ service.JobSpec, events chan<- service.Event, _ service.Inbox) (alchemy.Result, error) {
		events <- service.Event{At: time.Now(), Stage: "read", Message: "reading shop.sql"}
		events <- service.Event{At: time.Now(), Stage: "extract", ModelCalls: 2}
		return alchemy.Result{
			Entities: []alchemy.Entity{{ID: "t1", Type: "Table", Name: "orders"}},
			Counts:   alchemy.Counts{Entities: 1},
		}, nil
	}})

	id := f.aDDLJob(t)
	resp := f.do(t, http.MethodGet, gateway.ViewPrefix+"jobs/"+id+"/events", testToken, nil)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading SSE body: %v", err)
	}
	text := string(body)
	if !strings.Contains(text, "data: ") || !strings.Contains(text, "event: done") {
		t.Fatalf("SSE stream missing events or done frame:\n%s", text)
	}
}

func TestUIEventsRequiresAuthAndReturnsNotFoundForUnknownJob(t *testing.T) {
	f := serve(t, harness{})

	resp := f.do(t, http.MethodGet, gateway.ViewPrefix+"jobs/nonexistent/events", "", nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", resp.StatusCode)
	}

	resp = f.do(t, http.MethodGet, gateway.ViewPrefix+"jobs/nonexistent/events", testToken, nil)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown job status = %d, want 404", resp.StatusCode)
	}
}
