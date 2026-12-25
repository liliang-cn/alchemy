package service_test

import (
	"context"
	"reflect"
	"sync"
	"testing"

	"github.com/liliang-cn/alchemy/pkg/alchemy"
	"github.com/liliang-cn/alchemy/pkg/service"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestDiffJobsReturnsEntityAndRelationDelta(t *testing.T) {
	var mu sync.Mutex
	results := []alchemy.Result{
		{
			Entities: []alchemy.Entity{
				{ID: "e1", Type: "Service", Name: "Gateway", Attributes: map[string]any{"port": float64(80)}},
				{ID: "e2", Type: "Service", Name: "Legacy"},
			},
			Relations: []alchemy.Relation{
				{From: "e1", To: "e2", Type: "CALLS", ValidFrom: "2024-01-01"},
			},
		},
		{
			Entities: []alchemy.Entity{
				{ID: "e1", Type: "Service", Name: "Edge Gateway", Aliases: []string{"GW"}, Attributes: map[string]any{"port": float64(443)}},
				{ID: "e3", Type: "Database", Name: "Postgres"},
			},
			Relations: []alchemy.Relation{
				{From: "e1", To: "e3", Type: "STORES_IN", ValidFrom: "2025-01-01"},
			},
		},
	}
	call := 0
	cli := dial(t, harness{run: func(context.Context, string, service.JobSpec, chan<- service.Event, service.Inbox) (alchemy.Result, error) {
		mu.Lock()
		defer mu.Unlock()
		res := results[call]
		call++
		return res, nil
	}})

	src1 := upload(t, cli, "v1.sql", alchemyv1.SourceKind_SOURCE_KIND_DDL, []byte("CREATE TABLE a (id INT);"))
	base := create(t, cli, &alchemyv1.CreateJobRequest{SourceIds: []string{src1}})
	awaitState(t, cli, base.GetId(), alchemyv1.JobState_JOB_STATE_SUCCEEDED)

	src2 := upload(t, cli, "v2.sql", alchemyv1.SourceKind_SOURCE_KIND_DDL, []byte("CREATE TABLE b (id INT);"))
	head := create(t, cli, &alchemyv1.CreateJobRequest{SourceIds: []string{src2}})
	awaitState(t, cli, head.GetId(), alchemyv1.JobState_JOB_STATE_SUCCEEDED)

	resp, err := cli.DiffJobs(authed(context.Background()), &alchemyv1.DiffJobsRequest{
		BaseJobId: base.GetId(),
		HeadJobId: head.GetId(),
	})
	if err != nil {
		t.Fatalf("DiffJobs: %v", err)
	}
	got := wire.DiffFromProto(resp)
	if got.BaseJob != base.GetId() || got.HeadJob != head.GetId() {
		t.Errorf("jobs = (%q, %q), want (%q, %q)", got.BaseJob, got.HeadJob, base.GetId(), head.GetId())
	}
	if got.Summary.AddedEntities != 1 || got.Summary.RemovedEntities != 1 || got.Summary.ChangedEntities != 1 ||
		got.Summary.AddedRelations != 1 || got.Summary.RemovedRelations != 1 {
		t.Fatalf("unexpected summary: %+v", got.Summary)
	}
	if len(got.AddedEntities) != 1 || got.AddedEntities[0].ID != "e3" {
		t.Errorf("added entities = %+v", got.AddedEntities)
	}
	if len(got.RemovedEntities) != 1 || got.RemovedEntities[0].ID != "e2" {
		t.Errorf("removed entities = %+v", got.RemovedEntities)
	}
	if len(got.ChangedEntities) != 1 || got.ChangedEntities[0].ID != "e1" {
		t.Errorf("changed entities = %+v", got.ChangedEntities)
	}
	if len(got.AddedRelations) != 1 || got.AddedRelations[0].Type != "STORES_IN" || got.AddedRelations[0].ValidFrom != "2025-01-01" {
		t.Errorf("added relations = %+v", got.AddedRelations)
	}
	if len(got.RemovedRelations) != 1 || got.RemovedRelations[0].Type != "CALLS" || got.RemovedRelations[0].ValidFrom != "2024-01-01" {
		t.Errorf("removed relations = %+v", got.RemovedRelations)
	}
}

func TestDiffJobsErrorsOnMissingUnfinishedAndEmptyIDs(t *testing.T) {
	gate := newLatch()
	defer gate.release()

	var mu sync.Mutex
	first := true
	cli := dial(t, harness{run: func(ctx context.Context, _ string, _ service.JobSpec, _ chan<- service.Event, _ service.Inbox) (alchemy.Result, error) {
		mu.Lock()
		isFirst := first
		first = false
		mu.Unlock()
		if isFirst {
			return alchemy.Result{}, nil
		}
		select {
		case <-gate.wait():
		case <-ctx.Done():
			return alchemy.Result{}, ctx.Err()
		}
		return alchemy.Result{}, nil
	}})

	src1 := upload(t, cli, "a.sql", alchemyv1.SourceKind_SOURCE_KIND_DDL, []byte("CREATE TABLE a (id INT);"))
	done := create(t, cli, &alchemyv1.CreateJobRequest{SourceIds: []string{src1}})
	awaitState(t, cli, done.GetId(), alchemyv1.JobState_JOB_STATE_SUCCEEDED)

	src2 := upload(t, cli, "b.sql", alchemyv1.SourceKind_SOURCE_KIND_DDL, []byte("CREATE TABLE b (id INT);"))
	running := create(t, cli, &alchemyv1.CreateJobRequest{SourceIds: []string{src2}})
	awaitState(t, cli, running.GetId(), alchemyv1.JobState_JOB_STATE_RUNNING)

	cases := []struct {
		name string
		req  *alchemyv1.DiffJobsRequest
		want codes.Code
	}{
		{"empty base", &alchemyv1.DiffJobsRequest{HeadJobId: done.GetId()}, codes.InvalidArgument},
		{"empty head", &alchemyv1.DiffJobsRequest{BaseJobId: done.GetId()}, codes.InvalidArgument},
		{"missing base", &alchemyv1.DiffJobsRequest{BaseJobId: "no-such", HeadJobId: done.GetId()}, codes.NotFound},
		{"missing head", &alchemyv1.DiffJobsRequest{BaseJobId: done.GetId(), HeadJobId: "no-such"}, codes.NotFound},
		{"running head", &alchemyv1.DiffJobsRequest{BaseJobId: done.GetId(), HeadJobId: running.GetId()}, codes.FailedPrecondition},
		{"running base", &alchemyv1.DiffJobsRequest{BaseJobId: running.GetId(), HeadJobId: done.GetId()}, codes.FailedPrecondition},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := cli.DiffJobs(authed(context.Background()), tc.req)
			if got := status.Code(err); got != tc.want {
				t.Fatalf("DiffJobs(%s): code = %v (%v), want %v", tc.name, got, err, tc.want)
			}
		})
	}
}

func TestCreateJobPlumbsKnownEntitiesBaseAndOptions(t *testing.T) {
	baseResult := alchemy.Result{
		Entities: []alchemy.Entity{{ID: "e1", Type: "Person", Name: "Ada"}},
		Chunks:   []alchemy.Chunk{{Index: 0, Text: "Ada works here.", Source: "doc.md"}},
	}

	var mu sync.Mutex
	var gotSpecs []service.JobSpec
	cli := dial(t, harness{run: func(_ context.Context, _ string, spec service.JobSpec, _ chan<- service.Event, _ service.Inbox) (alchemy.Result, error) {
		mu.Lock()
		gotSpecs = append(gotSpecs, spec)
		n := len(gotSpecs)
		mu.Unlock()
		if n == 1 {
			return baseResult, nil
		}
		return alchemy.Result{}, nil
	}})

	// Missing base job fails with NotFound.
	srcMissing := upload(t, cli, "t.csv", alchemyv1.SourceKind_SOURCE_KIND_TABULAR, []byte("id,name\n1,a\n"))
	if _, err := cli.CreateJob(authed(context.Background()), &alchemyv1.CreateJobRequest{
		SourceIds: []string{srcMissing},
		BaseJobId: "nonexistent",
	}); status.Code(err) != codes.NotFound {
		t.Fatalf("CreateJob with missing base_job_id: code = %v (%v), want NotFound", status.Code(err), err)
	}

	src1 := upload(t, cli, "base.sql", alchemyv1.SourceKind_SOURCE_KIND_DDL, []byte("CREATE TABLE t (id INT);"))
	baseJob := create(t, cli, &alchemyv1.CreateJobRequest{SourceIds: []string{src1}})
	awaitState(t, cli, baseJob.GetId(), alchemyv1.JobState_JOB_STATE_SUCCEEDED)

	src2 := upload(t, cli, "head.csv", alchemyv1.SourceKind_SOURCE_KIND_TABULAR, []byte("id,name\n1,a\n"))
	headJob := create(t, cli, &alchemyv1.CreateJobRequest{
		SourceIds: []string{src2},
		BaseJobId: baseJob.GetId(),
		KnownEntities: []*alchemyv1.KnownEntity{
			{Id: "person:ada", Type: "Person", Name: "Ada Lovelace", Aliases: []string{"Ada"}},
		},
		ReuseAcrossOntology: true,
		OcrMixedMedia:       true,
		Tabular: &alchemyv1.TabularOptions{
			Sheet:      "*",
			HeaderRow:  3,
			AutoHeader: true,
			FillMerged: true,
		},
	})
	awaitState(t, cli, headJob.GetId(), alchemyv1.JobState_JOB_STATE_SUCCEEDED)

	mu.Lock()
	spec := gotSpecs[1]
	mu.Unlock()

	if spec.Base == nil || !reflect.DeepEqual(*spec.Base, baseResult) {
		t.Fatalf("spec.Base = %#v, want %#v", spec.Base, baseResult)
	}
	wantKnown := []alchemy.KnownEntity{{ID: "person:ada", Type: "Person", Name: "Ada Lovelace", Aliases: []string{"Ada"}}}
	if !reflect.DeepEqual(spec.KnownEntities, wantKnown) {
		t.Errorf("spec.KnownEntities = %#v, want %#v", spec.KnownEntities, wantKnown)
	}
	if !spec.ReuseAcrossOntology || !spec.OCRMixedMedia {
		t.Errorf("flags = (reuse=%v, ocrMixed=%v), want (true, true)", spec.ReuseAcrossOntology, spec.OCRMixedMedia)
	}
	wantTab := service.TabularOptions{Sheet: "*", HeaderRow: 3, AutoHeader: true, FillMerged: true}
	if spec.Tabular != wantTab {
		t.Errorf("spec.Tabular = %+v, want %+v", spec.Tabular, wantTab)
	}
}
