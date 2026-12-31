package service

import (
	"context"
	"slices"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

const (
	mergePollInterval = 2 * time.Second
	diffStatPageSize  = 100
	diffStatMaxPages  = 20
)

// PullRequestService implements PullRequestServiceItf.
type PullRequestService struct {
	p           provider.ProviderItf
	pager       pager
	pollTimeout time.Duration
}

// NewPullRequestService builds the service.
func NewPullRequestService(p provider.ProviderItf, pg pager, pollTimeout time.Duration) *PullRequestService {
	return &PullRequestService{p: p, pager: pg, pollTimeout: pollTimeout}
}

// List lists pull requests. With no states it lists open ones.
func (s *PullRequestService) List(ctx context.Context, repo entity.RepoRef, f entity.PullRequestFilter, pg entity.PageRequest) ([]*entity.PullRequest, *entity.Page, error) {
	if len(f.States) == 0 {
		f.States = []string{entity.PRStateOpen}
	}
	for _, st := range f.States {
		if st != entity.PRStateOpen && st != entity.PRStateMerged && st != entity.PRStateClosed {
			return nil, nil, errorx.E(errorx.CodeInvalid, errorx.Message("state must be open, merged or closed"))
		}
	}
	return s.p.PullRequests().List(ctx, repo, f, s.pager.page(pg))
}

// Get reads one pull request.
func (s *PullRequestService) Get(ctx context.Context, repo entity.RepoRef, id string) (*entity.PullRequest, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, err
	}
	return s.p.PullRequests().Get(ctx, repo, id)
}

// Create opens a pull request. An empty destination means the default branch.
func (s *PullRequestService) Create(ctx context.Context, repo entity.RepoRef, in entity.NewPullRequest) (*entity.PullRequest, error) {
	if err := required(fieldTitle, in.Title); err != nil {
		return nil, err
	}
	if err := required(fieldSourceBranch, in.SourceBranch); err != nil {
		return nil, err
	}
	if in.SourceBranch == in.DestinationBranch {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("source and destination branches are the same"))
	}
	return s.p.PullRequests().Create(ctx, repo, in)
}

// Update changes the fields that are set.
func (s *PullRequestService) Update(ctx context.Context, repo entity.RepoRef, id string, in entity.PullRequestPatch) (*entity.PullRequest, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, err
	}
	if in.Title == nil && in.Description == nil && in.DestinationBranch == nil && in.Reviewers == nil && in.Draft == nil {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("nothing to update: set title, description, destination_branch, reviewers or draft"))
	}
	if in.Title != nil {
		if err := required(fieldTitle, *in.Title); err != nil {
			return nil, err
		}
	}
	return s.p.PullRequests().Update(ctx, repo, id, in)
}

// Close closes a pull request without merging (decline on Bitbucket).
func (s *PullRequestService) Close(ctx context.Context, repo entity.RepoRef, id, message string) (*entity.PullRequest, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, err
	}
	return s.p.PullRequests().Close(ctx, repo, id, message)
}

// Merge merges, then polls the host until done or until the poll timeout, after which it
// returns the pending task id so the caller can check again.
func (s *PullRequestService) Merge(ctx context.Context, repo entity.RepoRef, id string, in entity.MergeOptions, taskID string) (*entity.MergeResult, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, err
	}
	prs := s.p.PullRequests()
	if taskID != "" {
		return prs.MergeStatus(ctx, repo, id, taskID)
	}
	if in.Strategy != "" && !slices.Contains(s.p.Capabilities().MergeStrategies, in.Strategy) {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("merge strategy "+in.Strategy+" is not supported by "+s.p.Name()))
	}

	res, err := prs.Merge(ctx, repo, id, in)
	if err != nil || res.Status != entity.MergeStatusPending {
		return res, err
	}
	deadline := time.Now().Add(s.pollTimeout)
	for time.Now().Before(deadline) {
		if err := sleepCtx(ctx, mergePollInterval); err != nil {
			return res, nil
		}
		next, err := prs.MergeStatus(ctx, repo, id, res.TaskID)
		if err != nil {
			return nil, err
		}
		if next.Status != entity.MergeStatusPending {
			return next, nil
		}
	}
	return res, nil
}

// Review approves, unapproves, requests changes or removes a change request.
func (s *PullRequestService) Review(ctx context.Context, repo entity.RepoRef, id, action string) error {
	if err := required(fieldPullRequestID, id); err != nil {
		return err
	}
	switch action {
	case entity.ReviewActionApprove, entity.ReviewActionUnapprove,
		entity.ReviewActionRequestChanges, entity.ReviewActionRemoveRequestChanges:
	default:
		return errorx.E(errorx.CodeInvalid,
			errorx.Message("action must be approve, unapprove, request_changes or remove_request_changes"))
	}
	return s.p.PullRequests().Review(ctx, repo, id, action)
}

// Diff returns the pull request diff, limited to path when set.
func (s *PullRequestService) Diff(ctx context.Context, repo entity.RepoRef, id, path string) (string, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return "", err
	}
	d, err := s.p.PullRequests().Diff(ctx, repo, id)
	if err != nil {
		return "", err
	}
	out := filterDiff(d, path)
	if path != "" && out == "" {
		return "", errorx.E(errorx.CodeNotFound, errorx.Message(path+" is not changed in pull request "+id))
	}
	return out, nil
}

// DiffStat returns every changed file, following pages up to a cap.
func (s *PullRequestService) DiffStat(ctx context.Context, repo entity.RepoRef, id string) ([]*entity.FileChange, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, err
	}
	var all []*entity.FileChange
	pg := entity.PageRequest{Size: diffStatPageSize}
	for i := 0; i < diffStatMaxPages; i++ {
		files, page, err := s.p.PullRequests().DiffStat(ctx, repo, id, pg)
		if err != nil {
			return nil, err
		}
		all = append(all, files...)
		if page == nil || page.Next == "" {
			break
		}
		pg.Cursor = page.Next
	}
	return all, nil
}

// Commits lists the pull request's commits.
func (s *PullRequestService) Commits(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, nil, err
	}
	return s.p.PullRequests().Commits(ctx, repo, id, s.pager.page(pg))
}

// Activity lists the pull request's timeline.
func (s *PullRequestService) Activity(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Activity, *entity.Page, error) {
	if err := required(fieldPullRequestID, id); err != nil {
		return nil, nil, err
	}
	return s.p.PullRequests().Activity(ctx, repo, id, s.pager.page(pg))
}
