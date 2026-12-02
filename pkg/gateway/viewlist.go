package gateway

import (
	"errors"
	"io"
	"net/http"

	"google.golang.org/grpc/status"

	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
)

// jobs is ListJobs, reachable by a browser: the home page's list of what there
// is to look at, so that a reviewer does not need a job ID handed to them.
func (v *viewer) jobs(w http.ResponseWriter, r *http.Request) {
	ctx, ok := v.authorize(r)
	if !ok {
		v.refuse(w, r)
		return
	}
	out, err := v.client.ListJobs(ctx, &alchemyv1.ListJobsRequest{})
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}
	writeProto(w, out)
}

// createJob is CreateJob, reachable by a browser. The request is the RPC's
// own message, so the page can ask for nothing the API cannot; a model key
// typed into the form goes to this one job and is held nowhere, which is the
// API's rule for keys and not a new one.
func (v *viewer) createJob(w http.ResponseWriter, r *http.Request) {
	ctx, ok := v.authorize(r)
	if !ok {
		v.refuse(w, r)
		return
	}
	req := &alchemyv1.CreateJobRequest{}
	if !readProto(w, r, req) {
		return
	}
	out, err := v.client.CreateJob(ctx, req)
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}
	writeProto(w, out)
}

// uploadSource is UploadSource, reachable by a browser: the file as itself in
// the body and its metadata in the query string, the same raw form the REST
// gateway accepts on /v1/sources, streamed a frame at a time.
func (v *viewer) uploadSource(w http.ResponseWriter, r *http.Request) {
	ctx, ok := v.authorize(r)
	if !ok {
		v.refuse(w, r)
		return
	}
	q := r.URL.Query()
	kind, err := sourceKind(q.Get("kind"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	stream, err := v.client.UploadSource(ctx)
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}
	buf := make([]byte, UploadFrameBytes)
	first := &alchemyv1.SourceChunk{Name: q.Get("name"), Kind: kind, MediaType: q.Get("media_type")}
	sent := false
	for {
		n, rerr := io.ReadFull(r.Body, buf)
		if n > 0 || !sent {
			frame := &alchemyv1.SourceChunk{Data: append([]byte(nil), buf[:n]...)}
			if !sent {
				first.Data = frame.Data
				frame = first
			}
			if err := stream.Send(frame); err != nil {
				break // CloseAndRecv below reports the service's reason.
			}
			sent = true
		}
		if errors.Is(rerr, io.EOF) || errors.Is(rerr, io.ErrUnexpectedEOF) {
			break
		}
		if rerr != nil {
			http.Error(w, "reading the upload: "+rerr.Error(), http.StatusBadRequest)
			return
		}
	}
	out, err := stream.CloseAndRecv()
	if err != nil {
		http.Error(w, status.Convert(err).Message(), viewStatus(err))
		return
	}
	writeProto(w, out)
}
