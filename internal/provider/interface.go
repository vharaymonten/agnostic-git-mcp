// Package provider defines the agnostic seam: every git host implements ProviderItf.
// Tools and services import only this package and internal/entity, never a host package.
package provider

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -source=interface.go -destination=../mock/provider_mock.go -package=mock

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
)

// ProviderItf is one git host.
type ProviderItf interface {
	Name() string
	Capabilities() Capabilities
	Repositories() RepositoryProviderItf
	PullRequests() PullRequestProviderItf
	Comments() CommentProviderItf
	Commits() CommitProviderItf
	Branches() BranchProviderItf
	Content() ContentProviderItf
}

// Capabilities lets tools hide or adapt features a host lacks.
type Capabilities struct {
	// RepoFormat names the parts of a full repository name, e.g. "workspace/repo" or
	// "organization/project/repo". Tools use it to complete short names and to say what
	// they expect.
	RepoFormat        string
	DeletePullRequest bool
	AsyncMerge        bool
	CodeSearch        bool
	MergeStrategies   []string
}

// RepositoryProviderItf reads repositories.
type RepositoryProviderItf interface {
	List(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.Repository, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef) (*entity.Repository, error)
}

// PullRequestProviderItf reads and changes pull requests.
type PullRequestProviderItf interface {
	List(ctx context.Context, repo entity.RepoRef, f entity.PullRequestFilter, pg entity.PageRequest) ([]*entity.PullRequest, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, id string) (*entity.PullRequest, error)
	Create(ctx context.Context, repo entity.RepoRef, in entity.NewPullRequest) (*entity.PullRequest, error)
	Update(ctx context.Context, repo entity.RepoRef, id string, in entity.PullRequestPatch) (*entity.PullRequest, error)
	// Close declines (Bitbucket) or closes (GitHub, GitLab) without merging.
	Close(ctx context.Context, repo entity.RepoRef, id, message string) (*entity.PullRequest, error)
	Merge(ctx context.Context, repo entity.RepoRef, id string, in entity.MergeOptions) (*entity.MergeResult, error)
	MergeStatus(ctx context.Context, repo entity.RepoRef, id, taskID string) (*entity.MergeResult, error)
	Review(ctx context.Context, repo entity.RepoRef, id, action string) error
	Diff(ctx context.Context, repo entity.RepoRef, id string) (string, error)
	DiffStat(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.FileChange, *entity.Page, error)
	Commits(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error)
	Activity(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Activity, *entity.Page, error)
}

// CommentProviderItf reads and writes pull request comments.
type CommentProviderItf interface {
	List(ctx context.Context, repo entity.RepoRef, prID string, pg entity.PageRequest) ([]*entity.Comment, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, prID, commentID string) (*entity.Comment, error)
	Create(ctx context.Context, repo entity.RepoRef, prID string, in entity.NewComment) (*entity.Comment, error)
	Update(ctx context.Context, repo entity.RepoRef, prID, commentID, body string) (*entity.Comment, error)
	Delete(ctx context.Context, repo entity.RepoRef, prID, commentID string) error
	SetResolved(ctx context.Context, repo entity.RepoRef, prID, commentID string, resolved bool) error
}

// CommitProviderItf reads commits and creates commits from file contents.
type CommitProviderItf interface {
	List(ctx context.Context, repo entity.RepoRef, f entity.CommitFilter, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, hash string) (*entity.Commit, error)
	// Diff returns a unified diff. spec is a commit, or "a..b".
	Diff(ctx context.Context, repo entity.RepoRef, spec string) (string, error)
	Create(ctx context.Context, repo entity.RepoRef, in entity.NewCommit) (*entity.Commit, error)
}

// BranchProviderItf reads and changes branches.
type BranchProviderItf interface {
	List(ctx context.Context, repo entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.Branch, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, name string) (*entity.Branch, error)
	Create(ctx context.Context, repo entity.RepoRef, name, targetHash string) (*entity.Branch, error)
	Delete(ctx context.Context, repo entity.RepoRef, name string) error
}

// ContentProviderItf reads files and searches code.
type ContentProviderItf interface {
	GetFile(ctx context.Context, repo entity.RepoRef, ref, path string) (*entity.File, error)
	ListDirectory(ctx context.Context, repo entity.RepoRef, ref, path string, depth int, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error)
	FindFiles(ctx context.Context, repo entity.RepoRef, ref, pattern string, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error)
	FileHistory(ctx context.Context, repo entity.RepoRef, ref, path string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error)
	// SearchCode searches file contents across an owner. query may hold host qualifiers.
	SearchCode(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.SearchHit, *entity.Page, error)
}
