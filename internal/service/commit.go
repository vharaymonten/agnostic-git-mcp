package service

import (
	"context"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// maxCommitBytes caps the total content of one create_commit call.
const maxCommitBytes = 5 << 20

// CommitService implements CommitServiceItf.
type CommitService struct {
	p     provider.ProviderItf
	pager pager
}

// NewCommitService builds the service.
func NewCommitService(p provider.ProviderItf, pg pager) *CommitService {
	return &CommitService{p: p, pager: pg}
}

// List lists commits reachable from f.Revision (all branches when empty).
func (s *CommitService) List(ctx context.Context, repo entity.RepoRef, f entity.CommitFilter, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	return s.p.Commits().List(ctx, repo, f, s.pager.page(pg))
}

// Get reads one commit.
func (s *CommitService) Get(ctx context.Context, repo entity.RepoRef, hash string) (*entity.Commit, error) {
	if err := required(fieldHash, hash); err != nil {
		return nil, err
	}
	return s.p.Commits().Get(ctx, repo, hash)
}

// Diff returns the diff for spec, limited to path when set.
func (s *CommitService) Diff(ctx context.Context, repo entity.RepoRef, spec, path string) (string, error) {
	if err := required(fieldSpec, spec); err != nil {
		return "", err
	}
	d, err := s.p.Commits().Diff(ctx, repo, spec)
	if err != nil {
		return "", err
	}
	return filterDiff(d, path), nil
}

// Create validates and commits file changes onto a branch.
func (s *CommitService) Create(ctx context.Context, repo entity.RepoRef, in entity.NewCommit) (*entity.Commit, error) {
	if err := required(fieldBranch, in.Branch); err != nil {
		return nil, err
	}
	if err := required(fieldMessage, in.Message); err != nil {
		return nil, err
	}
	if len(in.Files) == 0 && len(in.Deletes) == 0 {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("pass at least one file to write or delete"))
	}
	seen := map[string]bool{}
	total := 0
	check := func(p string) error {
		p = strings.TrimSpace(p)
		switch {
		case p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, ".."):
			return errorx.E(errorx.CodeInvalid, errorx.Message("invalid file path: "+p))
		case seen[p]:
			return errorx.E(errorx.CodeInvalid, errorx.Message("file listed twice: "+p))
		}
		seen[p] = true
		return nil
	}
	for _, f := range in.Files {
		if err := check(f.Path); err != nil {
			return nil, err
		}
		total += len(f.Content)
	}
	for _, d := range in.Deletes {
		if err := check(d); err != nil {
			return nil, err
		}
	}
	if total > maxCommitBytes {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("commit content is over 5 MB; split it into smaller commits"))
	}
	return s.p.Commits().Create(ctx, repo, in)
}
