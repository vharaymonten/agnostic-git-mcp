package service

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
)

// RepositoryService implements RepositoryServiceItf.
type RepositoryService struct {
	p     provider.ProviderItf
	pager pager
}

// NewRepositoryService builds the service.
func NewRepositoryService(p provider.ProviderItf, pg pager) *RepositoryService {
	return &RepositoryService{p: p, pager: pg}
}

// List lists repositories of owner, optionally filtered by name.
func (s *RepositoryService) List(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.Repository, *entity.Page, error) {
	if err := required(fieldWorkspace, owner); err != nil {
		return nil, nil, err
	}
	return s.p.Repositories().List(ctx, owner, query, s.pager.page(pg))
}

// Get reads one repository.
func (s *RepositoryService) Get(ctx context.Context, repo entity.RepoRef) (*entity.Repository, error) {
	return s.p.Repositories().Get(ctx, repo)
}
