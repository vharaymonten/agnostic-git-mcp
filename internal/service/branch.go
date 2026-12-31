package service

import (
	"context"
	"slices"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// BranchService implements BranchServiceItf.
type BranchService struct {
	p     provider.ProviderItf
	pager pager
}

// NewBranchService builds the service.
func NewBranchService(p provider.ProviderItf, pg pager) *BranchService {
	return &BranchService{p: p, pager: pg}
}

func (s *BranchService) defaultBranch(ctx context.Context, repo entity.RepoRef) string {
	r, err := s.p.Repositories().Get(ctx, repo)
	if err != nil {
		return ""
	}
	return r.DefaultBranch
}

// List lists branches, newest first, and marks the default branch.
func (s *BranchService) List(ctx context.Context, repo entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.Branch, *entity.Page, error) {
	branches, page, err := s.p.Branches().List(ctx, repo, query, s.pager.page(pg))
	if err != nil {
		return nil, nil, err
	}
	def := s.defaultBranch(ctx, repo)
	for _, b := range branches {
		b.IsDefault = b.Name == def
	}
	return branches, page, nil
}

// Get reads a branch and its head commit.
func (s *BranchService) Get(ctx context.Context, repo entity.RepoRef, name string) (*entity.Branch, error) {
	if err := required(fieldBranch, name); err != nil {
		return nil, err
	}
	b, err := s.p.Branches().Get(ctx, repo, name)
	if err != nil {
		return nil, err
	}
	b.IsDefault = b.Name == s.defaultBranch(ctx, repo)
	return b, nil
}

// Create makes a branch from a commit hash, a branch name, or the default branch.
func (s *BranchService) Create(ctx context.Context, repo entity.RepoRef, name, from string) (*entity.Branch, error) {
	if err := required(fieldName, name); err != nil {
		return nil, err
	}
	target, err := s.resolve(ctx, repo, from)
	if err != nil {
		return nil, err
	}
	return s.p.Branches().Create(ctx, repo, name, target)
}

func (s *BranchService) resolve(ctx context.Context, repo entity.RepoRef, from string) (string, error) {
	from = strings.TrimSpace(from)
	if isHash(from) {
		return from, nil
	}
	if from == "" {
		from = s.defaultBranch(ctx, repo)
		if from == "" {
			return "", errorx.E(errorx.CodeInvalid, errorx.Message("cannot find the default branch; pass from"))
		}
	}
	b, err := s.p.Branches().Get(ctx, repo, from)
	if err != nil {
		return "", err
	}
	return b.Target.Hash, nil
}

// Delete deletes a branch, refusing the default branch.
func (s *BranchService) Delete(ctx context.Context, repo entity.RepoRef, name string) error {
	if err := required(fieldName, name); err != nil {
		return err
	}
	if name == s.defaultBranch(ctx, repo) {
		return errorx.E(errorx.CodeInvalid, errorx.Message("refusing to delete the default branch "+name))
	}
	return s.p.Branches().Delete(ctx, repo, name)
}

func isHash(s string) bool {
	if len(s) < minHashLen || len(s) > maxHashLen {
		return false
	}
	return !slices.ContainsFunc([]rune(s), func(r rune) bool {
		return (r < '0' || r > '9') && (r < 'a' || r > 'f')
	})
}
