package service

import (
	"context"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// ContentService implements ContentServiceItf.
type ContentService struct {
	p     provider.ProviderItf
	pager pager
}

// NewContentService builds the service.
func NewContentService(p provider.ProviderItf, pg pager) *ContentService {
	return &ContentService{p: p, pager: pg}
}

// GetFile reads a file at ref (default branch when empty).
func (s *ContentService) GetFile(ctx context.Context, repo entity.RepoRef, ref, path string) (*entity.File, error) {
	if err := required(fieldPath, path); err != nil {
		return nil, err
	}
	return s.p.Content().GetFile(ctx, repo, ref, path)
}

// ListDirectory lists a directory, recursing up to depth (1 to 10).
func (s *ContentService) ListDirectory(ctx context.Context, repo entity.RepoRef, ref, path string, depth int, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	depth = min(max(depth, minListDepth), maxListDepth)
	return s.p.Content().ListDirectory(ctx, repo, ref, path, depth, s.pager.page(pg))
}

// FindFiles finds files whose path contains pattern.
func (s *ContentService) FindFiles(ctx context.Context, repo entity.RepoRef, ref, pattern string, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	if err := required(fieldQuery, pattern); err != nil {
		return nil, nil, err
	}
	return s.p.Content().FindFiles(ctx, repo, ref, pattern, s.pager.page(pg))
}

// FileHistory lists commits that changed path.
func (s *ContentService) FileHistory(ctx context.Context, repo entity.RepoRef, ref, path string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	if err := required(fieldPath, path); err != nil {
		return nil, nil, err
	}
	return s.p.Content().FileHistory(ctx, repo, ref, path, s.pager.page(pg))
}

// SearchCode searches file contents in one repository, or across an owner.
func (s *ContentService) SearchCode(ctx context.Context, owner string, repo *entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.SearchHit, *entity.Page, error) {
	if err := required(fieldQuery, query); err != nil {
		return nil, nil, err
	}
	if !s.p.Capabilities().CodeSearch {
		return nil, nil, provider.ErrNotSupported("code search is not available on " + s.p.Name())
	}
	if repo != nil {
		owner = repo.Owner
		if !strings.Contains(query, repoQualifier) {
			query += " " + repoQualifier + repo.Name
		}
	}
	if owner == "" {
		return nil, nil, errorx.E(errorx.CodeInvalid, errorx.Message("pass repository, or workspace for a workspace-wide search"))
	}
	return s.p.Content().SearchCode(ctx, owner, query, s.pager.page(pg))
}
