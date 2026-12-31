// Package service holds provider-neutral use cases. Services depend only on
// provider.ProviderItf (already wrapped by the guard) and internal/entity.
package service

//go:generate go run go.uber.org/mock/mockgen@v0.6.0 -source=interface.go -destination=../mock/service_mock.go -package=mock

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
)

// RepositoryServiceItf reads repositories.
type RepositoryServiceItf interface {
	List(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.Repository, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef) (*entity.Repository, error)
}

// BranchServiceItf reads and changes branches.
type BranchServiceItf interface {
	List(ctx context.Context, repo entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.Branch, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, name string) (*entity.Branch, error)
	// Create makes a branch from a branch name, commit hash, or the default branch when from is empty.
	Create(ctx context.Context, repo entity.RepoRef, name, from string) (*entity.Branch, error)
	Delete(ctx context.Context, repo entity.RepoRef, name string) error
}

// ContentServiceItf reads files and searches code.
type ContentServiceItf interface {
	GetFile(ctx context.Context, repo entity.RepoRef, ref, path string) (*entity.File, error)
	ListDirectory(ctx context.Context, repo entity.RepoRef, ref, path string, depth int, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error)
	FindFiles(ctx context.Context, repo entity.RepoRef, ref, pattern string, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error)
	FileHistory(ctx context.Context, repo entity.RepoRef, ref, path string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error)
	// SearchCode searches one repository when repo is set, otherwise every repository of owner.
	SearchCode(ctx context.Context, owner string, repo *entity.RepoRef, query string, pg entity.PageRequest) ([]*entity.SearchHit, *entity.Page, error)
}

// CommitServiceItf reads commits and creates commits from file contents.
type CommitServiceItf interface {
	List(ctx context.Context, repo entity.RepoRef, f entity.CommitFilter, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, hash string) (*entity.Commit, error)
	// Diff returns the unified diff for spec ("a..b" or one commit), limited to path when set.
	Diff(ctx context.Context, repo entity.RepoRef, spec, path string) (string, error)
	Create(ctx context.Context, repo entity.RepoRef, in entity.NewCommit) (*entity.Commit, error)
}

// PullRequestServiceItf reads and changes pull requests.
type PullRequestServiceItf interface {
	List(ctx context.Context, repo entity.RepoRef, f entity.PullRequestFilter, pg entity.PageRequest) ([]*entity.PullRequest, *entity.Page, error)
	Get(ctx context.Context, repo entity.RepoRef, id string) (*entity.PullRequest, error)
	Create(ctx context.Context, repo entity.RepoRef, in entity.NewPullRequest) (*entity.PullRequest, error)
	Update(ctx context.Context, repo entity.RepoRef, id string, in entity.PullRequestPatch) (*entity.PullRequest, error)
	Close(ctx context.Context, repo entity.RepoRef, id, message string) (*entity.PullRequest, error)
	// Merge starts a merge and polls until it finishes or the poll timeout passes. With a
	// taskID it only checks an earlier merge.
	Merge(ctx context.Context, repo entity.RepoRef, id string, in entity.MergeOptions, taskID string) (*entity.MergeResult, error)
	Review(ctx context.Context, repo entity.RepoRef, id, action string) error
	Diff(ctx context.Context, repo entity.RepoRef, id, path string) (string, error)
	DiffStat(ctx context.Context, repo entity.RepoRef, id string) ([]*entity.FileChange, error)
	Commits(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error)
	Activity(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Activity, *entity.Page, error)
}

// CommentServiceItf reads and writes pull request comments.
type CommentServiceItf interface {
	List(ctx context.Context, repo entity.RepoRef, prID string, pg entity.PageRequest) ([]*entity.Comment, *entity.Page, error)
	// Add posts a general, file, line or reply comment, validating file anchors against the diff.
	Add(ctx context.Context, repo entity.RepoRef, prID string, in entity.NewComment) (*entity.Comment, error)
	Update(ctx context.Context, repo entity.RepoRef, prID, commentID, body string) (*entity.Comment, error)
	Delete(ctx context.Context, repo entity.RepoRef, prID, commentID string) error
	Resolve(ctx context.Context, repo entity.RepoRef, prID, commentID string, resolved bool) error
}
