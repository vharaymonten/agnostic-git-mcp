package bitbucket

import (
	"context"
	"net/http"
	"regexp"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// Provider is the Bitbucket Cloud implementation of provider.ProviderItf.
type Provider struct {
	repos    *repositoryAPI
	prs      *pullRequestAPI
	comments *commentAPI
	commits  *commitAPI
	branches *branchAPI
	content  *contentAPI
}

var _ provider.ProviderItf = (*Provider)(nil)

// New builds the provider. hc may be nil to use a default client with cfg.Timeout.
func New(cfg configuration.Bitbucket, hc *http.Client) *Provider {
	c := NewClient(cfg, hc)
	p := &Provider{
		repos:    &repositoryAPI{c: c},
		prs:      &pullRequestAPI{c: c},
		comments: &commentAPI{c: c},
		commits:  &commitAPI{c: c},
		branches: &branchAPI{c: c},
	}
	p.content = &contentAPI{c: c, repos: p.repos, branches: p.branches}
	return p
}

// Name returns "bitbucket".
func (p *Provider) Name() string { return configuration.ProviderBitbucket }

// Capabilities reports what Bitbucket Cloud supports.
func (p *Provider) Capabilities() provider.Capabilities {
	return provider.Capabilities{
		RepoFormat:        repoFormat,
		DeletePullRequest: false,
		AsyncMerge:        true,
		CodeSearch:        true,
		MergeStrategies:   []string{entity.MergeCommit, entity.MergeSquash, entity.MergeFastForward},
	}
}

// Repositories returns the repository API.
func (p *Provider) Repositories() provider.RepositoryProviderItf { return p.repos }

// PullRequests returns the pull request API.
func (p *Provider) PullRequests() provider.PullRequestProviderItf { return p.prs }

// Comments returns the comment API.
func (p *Provider) Comments() provider.CommentProviderItf { return p.comments }

// Commits returns the commit API.
func (p *Provider) Commits() provider.CommitProviderItf { return p.commits }

// Branches returns the branch API.
func (p *Provider) Branches() provider.BranchProviderItf { return p.branches }

// Content returns the content API.
func (p *Provider) Content() provider.ContentProviderItf { return p.content }

var hashRe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func isHash(s string) bool { return hashRe.MatchString(s) }

// --- repositories ---

type repositoryAPI struct{ c *Client }

func (a *repositoryAPI) List(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.Repository, *entity.Page, error) {
	q := pageQuery(nil, pg.Size, pg.Cursor)
	if query != "" {
		q.Set("q", "name ~ "+bbql(query))
	}
	q.Set("sort", bbSortUpdatedDesc)
	var page bbPage[bbRepo]
	if err := a.c.getJSON(ctx, "/repositories/"+esc(owner), q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Repository, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toRepository(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *repositoryAPI) Get(ctx context.Context, repo entity.RepoRef) (*entity.Repository, error) {
	var r bbRepo
	if err := a.c.getJSON(ctx, repoPath(repo.Owner, repo.Name), nil, &r); err != nil {
		return nil, err
	}
	return toRepository(&r), nil
}

// --- branches ---

type branchAPI struct{ c *Client }

func (a *branchAPI) List(ctx context.Context, repo entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.Branch, *entity.Page, error) {
	q := pageQuery(nil, pg.Size, pg.Cursor)
	if query != "" {
		q.Set("q", "name ~ "+bbql(query))
	}
	q.Set("sort", bbSortTargetDateDesc)
	var page bbPage[bbBranch]
	if err := a.c.getJSON(ctx, repoPath(repo.Owner, repo.Name, "refs", "branches"), q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Branch, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toBranch(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *branchAPI) Get(ctx context.Context, repo entity.RepoRef, name string) (*entity.Branch, error) {
	var b bbBranch
	if err := a.c.getJSON(ctx, repoPath(repo.Owner, repo.Name, "refs", "branches", esc(name)), nil, &b); err != nil {
		return nil, err
	}
	return toBranch(&b), nil
}

func (a *branchAPI) Create(ctx context.Context, repo entity.RepoRef, name, targetHash string) (*entity.Branch, error) {
	body := map[string]any{"name": name, "target": map[string]string{"hash": targetHash}}
	var b bbBranch
	if _, err := a.c.sendJSON(ctx, http.MethodPost, repoPath(repo.Owner, repo.Name, "refs", "branches"), nil, body, &b); err != nil {
		return nil, err
	}
	return toBranch(&b), nil
}

func (a *branchAPI) Delete(ctx context.Context, repo entity.RepoRef, name string) error {
	_, err := a.c.sendJSON(ctx, http.MethodDelete, repoPath(repo.Owner, repo.Name, "refs", "branches", esc(name)), nil, nil, nil)
	return err
}

// resolveRef turns a branch name, tag-less ref or empty ref (default branch) into a commit
// hash. Bitbucket's /src endpoint is ambiguous for branch names containing "/".
func resolveRef(ctx context.Context, repos *repositoryAPI, branches *branchAPI, repo entity.RepoRef, ref string) (string, error) {
	ref = strings.TrimSpace(ref)
	if isHash(ref) {
		return ref, nil
	}
	if ref == "" {
		r, err := repos.Get(ctx, repo)
		if err != nil {
			return "", err
		}
		if r.DefaultBranch == "" {
			return "", errorx.E(errorx.CodeNotFound, errorx.Message("repository has no default branch; pass ref"))
		}
		ref = r.DefaultBranch
	}
	b, err := branches.Get(ctx, repo, ref)
	if err != nil {
		if errorx.Is(err, errorx.CodeNotFound) {
			return "", errorx.E(err, errorx.CodeNotFound, errorx.Message("branch not found: "+ref))
		}
		return "", err
	}
	return b.Target.Hash, nil
}
