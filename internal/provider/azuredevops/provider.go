package azuredevops

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// Provider is the Azure DevOps Services implementation of provider.ProviderItf.
type Provider struct {
	c        *Client
	repos    *repositoryAPI
	prs      *pullRequestAPI
	comments *commentAPI
	commits  *commitAPI
	branches *branchAPI
	content  *contentAPI
}

var _ provider.ProviderItf = (*Provider)(nil)

// New builds the provider. hc may be nil to use a default client with cfg.Timeout.
func New(cfg configuration.AzureDevOps, hc *http.Client) *Provider {
	c := NewClient(cfg, hc)
	ids := &identities{c: c, self: map[string]string{}}
	d := &differ{c: c, blobs: newBlobCache(blobCacheBytes)}
	p := &Provider{
		c:        c,
		repos:    &repositoryAPI{c: c},
		branches: &branchAPI{c: c},
		commits:  &commitAPI{c: c, d: d},
		content:  &contentAPI{c: c},
	}
	p.comments = &commentAPI{c: c}
	p.prs = &pullRequestAPI{c: c, d: d, ids: ids, repos: p.repos, comments: p.comments}
	return p
}

// Name returns "azuredevops".
func (p *Provider) Name() string { return configuration.ProviderAzureDevOps }

// Capabilities reports what Azure DevOps supports. Squash, rebase-and-fast-forward and
// no-fast-forward merges map onto the neutral strategies; pull requests can be abandoned
// but not deleted.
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

// --- repositories ---

type repositoryAPI struct{ c *Client }

// List lists an organization's repositories (every project) or one project's. The API
// returns them all at once, so filtering and paging happen here. Most recently updated
// projects come first, as Azure DevOps keeps no per-repository update time.
func (a *repositoryAPI) List(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.Repository, *entity.Page, error) {
	org, project, err := a.c.owner(owner)
	if err != nil {
		return nil, nil, err
	}
	var list adoList[adoRepo]
	if _, err := a.c.getJSON(ctx, a.c.orgURL(org, project, "git", "repositories"), nil, &list); err != nil {
		return nil, nil, err
	}
	needle := strings.ToLower(query)
	out := make([]*entity.Repository, 0, len(list.Value))
	for i := range list.Value {
		if needle == "" || strings.Contains(strings.ToLower(list.Value[i].Name), needle) {
			out = append(out, a.c.toRepository(org, &list.Value[i]))
		}
	}
	slices.SortStableFunc(out, func(x, y *entity.Repository) int {
		if c := y.UpdatedAt.Compare(x.UpdatedAt); c != 0 {
			return c
		}
		return cmp.Compare(strings.ToLower(x.FullName), strings.ToLower(y.FullName))
	})
	return pageOf(out, pg)
}

func (a *repositoryAPI) Get(ctx context.Context, repo entity.RepoRef) (*entity.Repository, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	r, err := a.get(ctx, rr)
	if err != nil {
		return nil, err
	}
	return a.c.toRepository(rr.org, r), nil
}

func (a *repositoryAPI) get(ctx context.Context, rr repoRef) (*adoRepo, error) {
	var r adoRepo
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr), nil, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// defaultBranch returns the repository's default branch name, or an error saying to pass one.
func (a *repositoryAPI) defaultBranch(ctx context.Context, rr repoRef) (string, error) {
	r, err := a.get(ctx, rr)
	if err != nil {
		return "", err
	}
	if r.DefaultBranch == "" {
		return "", errorx.E(errorx.CodeNotFound, errorx.Message("repository "+rr.fullName()+" has no default branch (it may be empty)"))
	}
	return shortRef(r.DefaultBranch), nil
}

// --- branches ---

type branchAPI struct{ c *Client }

func (a *branchAPI) List(ctx context.Context, repo entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.Branch, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	q := url.Values{"filter": {refsHeadsOnly}}
	if query != "" {
		q.Set("filterContains", query)
	}
	if pg.Size > 0 {
		q.Set("$top", itoa(pg.Size))
	}
	if pg.Cursor != "" {
		q.Set("continuationToken", pg.Cursor)
	}
	var list adoList[adoRef]
	resp, err := a.c.getJSON(ctx, a.c.repoURL(rr, "refs"), q, &list)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Branch, 0, len(list.Value))
	for _, r := range list.Value {
		out = append(out, a.toBranch(rr, r))
	}
	return out, &entity.Page{Next: resp.header.Get(continuationHeader)}, nil
}

func (a *branchAPI) toBranch(rr repoRef, r adoRef) *entity.Branch {
	name := shortRef(r.Name)
	return &entity.Branch{
		Name:   name,
		Target: entity.Commit{Hash: r.ObjectID},
		URL:    a.c.webURL(rr) + "?version=GB" + url.QueryEscape(name),
	}
}

// head finds a branch's ref. The refs filter is a prefix match, so the exact name is
// picked from the results; found is false when the branch does not exist.
func (a *branchAPI) head(ctx context.Context, rr repoRef, name string) (adoRef, bool, error) {
	full := branchRef(name)
	q := url.Values{"filter": {strings.TrimPrefix(full, refPrefix)}}
	var list adoList[adoRef]
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "refs"), q, &list); err != nil {
		return adoRef{}, false, err
	}
	for _, r := range list.Value {
		if r.Name == full {
			return r, true, nil
		}
	}
	return adoRef{}, false, nil
}

func (a *branchAPI) Get(ctx context.Context, repo entity.RepoRef, name string) (*entity.Branch, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	ref, ok, err := a.head(ctx, rr, name)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errorx.E(errorx.CodeNotFound, errorx.Message("branch not found: "+name))
	}
	b := a.toBranch(rr, ref)
	var c adoCommit
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "commits", esc(ref.ObjectID)), nil, &c); err == nil {
		b.Target = *toCommit(&c)
	}
	return b, nil
}

func (a *branchAPI) Create(ctx context.Context, repo entity.RepoRef, name, targetHash string) (*entity.Branch, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	if err := a.update(ctx, rr, adoRefUpdate{Name: branchRef(name), OldObjectID: zeroID, NewObjectID: targetHash}); err != nil {
		return nil, err
	}
	return a.Get(ctx, repo, name)
}

func (a *branchAPI) Delete(ctx context.Context, repo entity.RepoRef, name string) error {
	rr, err := a.c.repo(repo)
	if err != nil {
		return err
	}
	ref, ok, err := a.head(ctx, rr, name)
	if err != nil {
		return err
	}
	if !ok {
		return errorx.E(errorx.CodeNotFound, errorx.Message("branch not found: "+name))
	}
	return a.update(ctx, rr, adoRefUpdate{Name: ref.Name, OldObjectID: ref.ObjectID, NewObjectID: zeroID})
}

// update applies one ref update. Azure DevOps answers 200 even when an update is refused,
// with success false and a status per ref.
func (a *branchAPI) update(ctx context.Context, rr repoRef, u adoRefUpdate) error {
	var res adoList[adoRefUpdateResult]
	if _, err := a.c.sendJSON(ctx, http.MethodPost, a.c.repoURL(rr, "refs"), nil, []adoRefUpdate{u}, &res); err != nil {
		return err
	}
	for _, r := range res.Value {
		if !r.Success {
			msg := "Azure DevOps refused the branch update: " + r.UpdateStatus
			if r.CustomMessage != "" {
				msg += " (" + r.CustomMessage + ")"
			}
			return errorx.E(errorx.CodeConflict, errorx.Message(msg))
		}
	}
	return nil
}

// --- identities ---

var guidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// identities resolves reviewers and the caller's own id, which votes need.
type identities struct {
	c    *Client
	mu   sync.Mutex
	self map[string]string // organization (lowercase) -> authenticated identity id
}

// me returns the authenticated identity's id in org, from connectionData.
func (i *identities) me(ctx context.Context, org string) (string, error) {
	key := strings.ToLower(org)
	i.mu.Lock()
	id, ok := i.self[key]
	i.mu.Unlock()
	if ok {
		return id, nil
	}
	var conn adoConnection
	if _, err := i.c.getJSON(ctx, i.c.orgURL(org, "", "connectionData"), url.Values{"api-version": {apiVersionPreview}}, &conn); err != nil {
		return "", err
	}
	if conn.AuthenticatedUser.ID == "" {
		return "", errorx.E(errorx.CodeGateway, errorx.Message("Azure DevOps did not say who the token belongs to"))
	}
	i.mu.Lock()
	i.self[key] = conn.AuthenticatedUser.ID
	i.mu.Unlock()
	return conn.AuthenticatedUser.ID, nil
}

// resolve turns a reviewer given as an identity id or an email address into an id.
func (i *identities) resolve(ctx context.Context, org, who string) (string, error) {
	who = strings.TrimSpace(who)
	if guidRe.MatchString(who) {
		return who, nil
	}
	if !strings.Contains(who, "@") {
		return "", errorx.E(errorx.CodeInvalid,
			errorx.Message("reviewer must be an Azure DevOps user id (GUID) or email address, got "+who))
	}
	q := url.Values{"searchFilter": {identityFilterGeneral}, "filterValue": {who}, "queryMembership": {identityMembershipNone}}
	u := strings.TrimRight(i.c.cfg.IdentityURL, "/") + "/" + esc(org) + "/_apis/identities"
	var list adoList[struct {
		ID string `json:"id"`
	}]
	if _, err := i.c.getJSON(ctx, u, q, &list); err != nil {
		return "", err
	}
	if len(list.Value) == 0 || list.Value[0].ID == "" {
		return "", errorx.E(errorx.CodeInvalid, errorx.Message("no Azure DevOps user found for "+who))
	}
	return list.Value[0].ID, nil
}
