package gateway

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
)

// events streams WatchJob to a browser EventSource under the /ui/ cookie scope.
// It checks GetJob first so an unknown or unauthorised job ID answers with the
// service's own HTTP status rather than an empty 200 SSE stream.
func (v *viewer) events(w http.ResponseWriter, r *http.Request) {
	ctx, ok := v.authorize(r)
	if !ok {
		v.refuse(w, r)
		return
	}
	id := r.PathValue("job_id")
	if _, err := v.client.GetJob(ctx, &alchemyv1.GetJobRequest{JobId: id}); err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}
	stream, err := v.client.WatchJob(ctx, &alchemyv1.WatchJobRequest{JobId: id})
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}

	w.Header().Set("Content-Type", sseContentType)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	flusher, canFlush := w.(http.Flusher)
	if canFlush {
		flusher.Flush()
	}

	marshaler := protojson.MarshalOptions{UseProtoNames: true}
	for {
		ev, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			_, _ = fmt.Fprint(w, "event: done\ndata: {}\n\n")
			if canFlush {
				flusher.Flush()
			}
			return
		}
		if err != nil {
			// Client disconnect or stream failure after headers were sent.
			return
		}
		payload, merr := marshaler.Marshal(ev)
		if merr != nil {
			continue
		}
		line := strings.ReplaceAll(strings.TrimRight(string(payload), "\n"), "\n", "\ndata: ")
		_, _ = fmt.Fprintf(w, "data: %s\n\n", line)
		if canFlush {
			flusher.Flush()
		}
	}
}
