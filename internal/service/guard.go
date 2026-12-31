package service

import (
	"context"
	"path"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// Policy is what the server lets the model do.
type Policy struct {
	ReadOnly         bool
	AllowDestructive bool
	// AllowComments lets comments be written, edited and resolved even when ReadOnly is set.
	AllowComments bool
	// AllowRepos holds patterns: "*", "owner/*" or "owner/name" (case-insensitive).
	AllowRepos []string
}

func (p Policy) allows(repo entity.RepoRef) bool {
	full := strings.ToLower(repo.String())
	for _, pat := range p.AllowRepos {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if pat == allowAll {
			return true
		}
		if ok, _ := path.Match(pat, full); ok {
			return true
		}
	}
	return false
}

// allowsOwner reports whether any repository under owner could be allowed. owner may be a
// leading part of a pattern's owner: "org" is allowed by "org/project/*", because listing
// the organization can still reach that project.
func (p Policy) allowsOwner(owner string) bool {
	segs := strings.Split(strings.ToLower(strings.Trim(owner, "/")), "/")
	for _, pat := range p.AllowRepos {
		pat = strings.ToLower(strings.TrimSpace(pat))
		if pat == allowAll {
			return true
		}
		patSegs := strings.Split(pat, "/")
		if len(patSegs) <= len(segs) {
			continue // the last pattern segment is the repository name
		}
		matched := true
		for i, s := range segs {
			if ok, _ := path.Match(patSegs[i], s); !ok {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// repoOf parses a full name such as "acme/api" or "org/project/repo" back into a RepoRef.
func repoOf(fullName string) (entity.RepoRef, bool) {
	r, err := entity.ParseRepoRef(fullName, "")
	return r, err == nil
}

func (p Policy) checkRepo(repo entity.RepoRef) error {
	if !p.allows(repo) {
		return errorx.E(errorx.CodePermission,
			errorx.Message("repository "+repo.String()+" is not in the server's allow_repos list"))
	}
	return nil
}

func (p Policy) checkWrite(repo entity.RepoRef) error {
	if p.ReadOnly {
		return errorx.E(errorx.CodePermission,
			errorx.Message("the server is read-only; set "+configuration.EnvReadOnly+"=false (app.read_only) to allow changes"))
	}
	return p.checkRepo(repo)
}

// checkComment is checkWrite with one exception: AllowComments opens comment writes on a
// read-only server. Deleting a comment still goes through checkDestructive.
func (p Policy) checkComment(repo entity.RepoRef) error {
	if p.ReadOnly && !p.AllowComments {
		return errorx.E(errorx.CodePermission,
			errorx.Message("the server is read-only; set "+configuration.EnvAllowComments+"=true (app.allow_comments) to allow comments"))
	}
	return p.checkRepo(repo)
}

func (p Policy) checkDestructive(repo entity.RepoRef, op string) error {
	if err := p.checkWrite(repo); err != nil {
		return err
	}
	if !p.AllowDestructive {
		return errorx.E(errorx.CodePermission,
			errorx.Message(op+" is destructive and disabled; set "+configuration.EnvAllowDestructive+"=true (app.allow_destructive) to allow it"))
	}
	return nil
}

// Guard wraps a provider so every call passes the policy. It is a decorator in the
// lion-apac style: each wrapper embeds the real interface and overrides every method.
func Guard(p provider.ProviderItf, pol Policy) provider.ProviderItf {
	return &guardedProvider{ProviderItf: p, pol: pol}
}

type guardedProvider struct {
	provider.ProviderItf
	pol Policy
}

func (g *guardedProvider) Repositories() provider.RepositoryProviderItf {
	return &guardRepos{next: g.ProviderItf.Repositories(), pol: g.pol}
}
func (g *guardedProvider) PullRequests() provider.PullRequestProviderItf {
	return &guardPRs{next: g.ProviderItf.PullRequests(), pol: g.pol}
}
func (g *guardedProvider) Comments() provider.CommentProviderItf {
	return &guardComments{next: g.ProviderItf.Comments(), pol: g.pol}
}
func (g *guardedProvider) Commits() provider.CommitProviderItf {
	return &guardCommits{next: g.ProviderItf.Commits(), pol: g.pol}
}
func (g *guardedProvider) Branches() provider.BranchProviderItf {
	return &guardBranches{next: g.ProviderItf.Branches(), pol: g.pol}
}
func (g *guardedProvider) Content() provider.ContentProviderItf {
	return &guardContent{next: g.ProviderItf.Content(), pol: g.pol}
}

// --- repositories ---

type guardRepos struct {
	next provider.RepositoryProviderItf
	pol  Policy
}

func (g *guardRepos) List(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.Repository, *entity.Page, error) {
	if !g.pol.allowsOwner(owner) {
		return nil, nil, errorx.E(errorx.CodePermission, errorx.Message(owner+" is not in the server's allow_repos list"))
	}
	repos, page, err := g.next.List(ctx, owner, query, pg)
	if err != nil {
		return nil, nil, err
	}
	// The full name, not owner/name, decides: listing an Azure DevOps organization returns
	// repositories from every project in it.
	out := repos[:0]
	for _, r := range repos {
		ref, ok := repoOf(r.FullName)
		if !ok {
			ref = entity.RepoRef{Owner: owner, Name: r.Name}
		}
		if g.pol.allows(ref) {
			out = append(out, r)
		}
	}
	return out, page, nil
}

func (g *guardRepos) Get(ctx context.Context, repo entity.RepoRef) (*entity.Repository, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.Get(ctx, repo)
}

// --- pull requests ---

type guardPRs struct {
	next provider.PullRequestProviderItf
	pol  Policy
}

func (g *guardPRs) List(ctx context.Context, repo entity.RepoRef, f entity.PullRequestFilter, pg entity.PageRequest) ([]*entity.PullRequest, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.List(ctx, repo, f, pg)
}
func (g *guardPRs) Get(ctx context.Context, repo entity.RepoRef, id string) (*entity.PullRequest, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.Get(ctx, repo, id)
}
func (g *guardPRs) Create(ctx context.Context, repo entity.RepoRef, in entity.NewPullRequest) (*entity.PullRequest, error) {
	if err := g.pol.checkWrite(repo); err != nil {
		return nil, err
	}
	return g.next.Create(ctx, repo, in)
}
func (g *guardPRs) Update(ctx context.Context, repo entity.RepoRef, id string, in entity.PullRequestPatch) (*entity.PullRequest, error) {
	if err := g.pol.checkWrite(repo); err != nil {
		return nil, err
	}
	return g.next.Update(ctx, repo, id, in)
}
func (g *guardPRs) Close(ctx context.Context, repo entity.RepoRef, id, message string) (*entity.PullRequest, error) {
	if err := g.pol.checkDestructive(repo, "closing a pull request"); err != nil {
		return nil, err
	}
	return g.next.Close(ctx, repo, id, message)
}
func (g *guardPRs) Merge(ctx context.Context, repo entity.RepoRef, id string, in entity.MergeOptions) (*entity.MergeResult, error) {
	if err := g.pol.checkDestructive(repo, "merging a pull request"); err != nil {
		return nil, err
	}
	return g.next.Merge(ctx, repo, id, in)
}
func (g *guardPRs) MergeStatus(ctx context.Context, repo entity.RepoRef, id, taskID string) (*entity.MergeResult, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.MergeStatus(ctx, repo, id, taskID)
}
func (g *guardPRs) Review(ctx context.Context, repo entity.RepoRef, id, action string) error {
	if err := g.pol.checkWrite(repo); err != nil {
		return err
	}
	return g.next.Review(ctx, repo, id, action)
}
func (g *guardPRs) Diff(ctx context.Context, repo entity.RepoRef, id string) (string, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return "", err
	}
	return g.next.Diff(ctx, repo, id)
}
func (g *guardPRs) DiffStat(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.FileChange, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.DiffStat(ctx, repo, id, pg)
}
func (g *guardPRs) Commits(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.Commits(ctx, repo, id, pg)
}
func (g *guardPRs) Activity(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Activity, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.Activity(ctx, repo, id, pg)
}

// --- comments ---

type guardComments struct {
	next provider.CommentProviderItf
	pol  Policy
}

func (g *guardComments) List(ctx context.Context, repo entity.RepoRef, prID string, pg entity.PageRequest) ([]*entity.Comment, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.List(ctx, repo, prID, pg)
}
func (g *guardComments) Get(ctx context.Context, repo entity.RepoRef, prID, commentID string) (*entity.Comment, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.Get(ctx, repo, prID, commentID)
}
func (g *guardComments) Create(ctx context.Context, repo entity.RepoRef, prID string, in entity.NewComment) (*entity.Comment, error) {
	if err := g.pol.checkComment(repo); err != nil {
		return nil, err
	}
	return g.next.Create(ctx, repo, prID, in)
}
func (g *guardComments) Update(ctx context.Context, repo entity.RepoRef, prID, commentID, body string) (*entity.Comment, error) {
	if err := g.pol.checkComment(repo); err != nil {
		return nil, err
	}
	return g.next.Update(ctx, repo, prID, commentID, body)
}
func (g *guardComments) Delete(ctx context.Context, repo entity.RepoRef, prID, commentID string) error {
	if err := g.pol.checkDestructive(repo, "deleting a comment"); err != nil {
		return err
	}
	return g.next.Delete(ctx, repo, prID, commentID)
}
func (g *guardComments) SetResolved(ctx context.Context, repo entity.RepoRef, prID, commentID string, resolved bool) error {
	if err := g.pol.checkComment(repo); err != nil {
		return err
	}
	return g.next.SetResolved(ctx, repo, prID, commentID, resolved)
}

// --- commits ---

type guardCommits struct {
	next provider.CommitProviderItf
	pol  Policy
}

func (g *guardCommits) List(ctx context.Context, repo entity.RepoRef, f entity.CommitFilter, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.List(ctx, repo, f, pg)
}
func (g *guardCommits) Get(ctx context.Context, repo entity.RepoRef, hash string) (*entity.Commit, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.Get(ctx, repo, hash)
}
func (g *guardCommits) Diff(ctx context.Context, repo entity.RepoRef, spec string) (string, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return "", err
	}
	return g.next.Diff(ctx, repo, spec)
}
func (g *guardCommits) Create(ctx context.Context, repo entity.RepoRef, in entity.NewCommit) (*entity.Commit, error) {
	if err := g.pol.checkDestructive(repo, "creating a commit"); err != nil {
		return nil, err
	}
	return g.next.Create(ctx, repo, in)
}

// --- branches ---

type guardBranches struct {
	next provider.BranchProviderItf
	pol  Policy
}

func (g *guardBranches) List(ctx context.Context, repo entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.Branch, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.List(ctx, repo, query, pg)
}
func (g *guardBranches) Get(ctx context.Context, repo entity.RepoRef, name string) (*entity.Branch, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.Get(ctx, repo, name)
}
func (g *guardBranches) Create(ctx context.Context, repo entity.RepoRef, name, targetHash string) (*entity.Branch, error) {
	if err := g.pol.checkWrite(repo); err != nil {
		return nil, err
	}
	return g.next.Create(ctx, repo, name, targetHash)
}
func (g *guardBranches) Delete(ctx context.Context, repo entity.RepoRef, name string) error {
	if err := g.pol.checkDestructive(repo, "deleting a branch"); err != nil {
		return err
	}
	return g.next.Delete(ctx, repo, name)
}

// --- content ---

type guardContent struct {
	next provider.ContentProviderItf
	pol  Policy
}

func (g *guardContent) GetFile(ctx context.Context, repo entity.RepoRef, ref, p string) (*entity.File, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, err
	}
	return g.next.GetFile(ctx, repo, ref, p)
}
func (g *guardContent) ListDirectory(ctx context.Context, repo entity.RepoRef, ref, p string, depth int, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.ListDirectory(ctx, repo, ref, p, depth, pg)
}
func (g *guardContent) FindFiles(ctx context.Context, repo entity.RepoRef, ref, pattern string, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.FindFiles(ctx, repo, ref, pattern, pg)
}
func (g *guardContent) FileHistory(ctx context.Context, repo entity.RepoRef, ref, p string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	if err := g.pol.checkRepo(repo); err != nil {
		return nil, nil, err
	}
	return g.next.FileHistory(ctx, repo, ref, p, pg)
}

// SearchCode runs across an owner, so hits from repositories outside the allowlist are dropped.
func (g *guardContent) SearchCode(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.SearchHit, *entity.Page, error) {
	if !g.pol.allowsOwner(owner) {
		return nil, nil, errorx.E(errorx.CodePermission, errorx.Message(owner+" is not in the server's allow_repos list"))
	}
	hits, page, err := g.next.SearchCode(ctx, owner, query, pg)
	if err != nil {
		return nil, nil, err
	}
	out := hits[:0]
	for _, h := range hits {
		if ref, ok := repoOf(h.Repository); ok && g.pol.allows(ref) {
			out = append(out, h)
		}
	}
	return out, page, nil
}
