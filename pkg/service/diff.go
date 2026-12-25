package service

import (
	"context"

	"github.com/liliang-cn/alchemy/pkg/diff"
	"github.com/liliang-cn/alchemy/pkg/wire"
	alchemyv1 "github.com/liliang-cn/alchemy/proto/alchemy/v1"
)

// DiffJobs compares two finished job results and returns the deterministic
// entity and relation delta between base_job_id and head_job_id.
func (s *Server) DiffJobs(ctx context.Context, req *alchemyv1.DiffJobsRequest) (*alchemyv1.DiffJobsResponse, error) {
	baseID := req.GetBaseJobId()
	if baseID == "" {
		return nil, wireError(invalid("diff_jobs: no base job ID"))
	}
	headID := req.GetHeadJobId()
	if headID == "" {
		return nil, wireError(invalid("diff_jobs: no head job ID"))
	}
	baseRes, err := s.finished(ctx, baseID)
	if err != nil {
		return nil, wireError(err)
	}
	headRes, err := s.finished(ctx, headID)
	if err != nil {
		return nil, wireError(err)
	}
	delta := diff.Compare(baseID, headID, baseRes, headRes)
	return wire.DiffToProto(delta), nil
}
