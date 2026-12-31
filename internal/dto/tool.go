// Package dto holds MCP tool inputs and outputs. Field descriptions in jsonschema tags are
// what the model reads, so they say what to pass and in which format.
package dto

// Repo selects a repository.
type Repo struct {
	Repository string `json:"repository" jsonschema:"Repository as owner/repo: workspace/repo on Bitbucket (e.g. acme/api), organization/project/repo on Azure DevOps (e.g. acme/web/api). A bare repo name uses the configured default owner."`
}

// Page selects a page of a list.
type Page struct {
	PageSize int    `json:"page_size,omitempty" jsonschema:"Items per page. Default 25, max 100."`
	Cursor   string `json:"cursor,omitempty" jsonschema:"next_cursor from the previous call, to get the next page."`
}

// PR selects a pull request.
type PR struct {
	Repo
	PullRequestID int `json:"pull_request_id" jsonschema:"Pull request number, e.g. 42."`
}

// ListRepositoriesInput is the input of list_repositories.
type ListRepositoriesInput struct {
	Workspace string `json:"workspace,omitempty" jsonschema:"Owner to list: a Bitbucket workspace, or an Azure DevOps organization or organization/project. Defaults to the configured owner."`
	Query     string `json:"query,omitempty" jsonschema:"Only repositories whose name contains this text."`
	Page
}

// GetRepositoryInput is the input of get_repository.
type GetRepositoryInput struct {
	Repo
}

// ListBranchesInput is the input of list_branches.
type ListBranchesInput struct {
	Repo
	Query string `json:"query,omitempty" jsonschema:"Only branches whose name contains this text."`
	Page
}

// GetBranchInput is the input of get_branch.
type GetBranchInput struct {
	Repo
	Branch string `json:"branch" jsonschema:"Branch name, e.g. feature/retry."`
}

// CreateBranchInput is the input of create_branch.
type CreateBranchInput struct {
	Repo
	Name string `json:"name" jsonschema:"New branch name."`
	From string `json:"from,omitempty" jsonschema:"Branch name or commit hash to branch from. Defaults to the default branch."`
}

// DeleteBranchInput is the input of delete_branch.
type DeleteBranchInput struct {
	Repo
	Name string `json:"name" jsonschema:"Branch to delete. The default branch cannot be deleted."`
}

// GetFileInput is the input of get_file.
type GetFileInput struct {
	Repo
	Path   string `json:"path" jsonschema:"File path from the repository root, e.g. src/api.go."`
	Ref    string `json:"ref,omitempty" jsonschema:"Branch name or commit hash. Defaults to the default branch."`
	Offset int    `json:"offset,omitempty" jsonschema:"Offset to continue a truncated file (next_offset from the previous call)."`
}

// ListDirectoryInput is the input of list_directory.
type ListDirectoryInput struct {
	Repo
	Path  string `json:"path,omitempty" jsonschema:"Directory path. Empty for the repository root."`
	Ref   string `json:"ref,omitempty" jsonschema:"Branch name or commit hash. Defaults to the default branch."`
	Depth int    `json:"depth,omitempty" jsonschema:"How many levels to list, 1 to 10. Default 1."`
	Page
}

// GetFileHistoryInput is the input of get_file_history.
type GetFileHistoryInput struct {
	Repo
	Path string `json:"path" jsonschema:"File path from the repository root."`
	Ref  string `json:"ref,omitempty" jsonschema:"Branch name or commit hash to start from. Defaults to the default branch."`
	Page
}

// SearchCodeInput is the input of search_code.
type SearchCodeInput struct {
	Repository string `json:"repository,omitempty" jsonschema:"Limit to one repository (owner/repo, as in other tools). Required when mode is path."`
	Workspace  string `json:"workspace,omitempty" jsonschema:"Search every repository of this owner (Bitbucket workspace, Azure DevOps organization or organization/project) when repository is not set. Defaults to the configured owner."`
	Query      string `json:"query" jsonschema:"Text to find. In content mode host qualifiers work, e.g. ext:go path:src (Bitbucket also lang:python; Azure DevOps also file:)."`
	Mode       string `json:"mode,omitempty" jsonschema:"content (default) searches file contents; path finds files whose path contains query."`
	Ref        string `json:"ref,omitempty" jsonschema:"Path mode only: branch or commit. Defaults to the default branch."`
	Page
}

// ListCommitsInput is the input of list_commits.
type ListCommitsInput struct {
	Repo
	Revision string `json:"revision,omitempty" jsonschema:"Branch, tag or commit to list history from. Defaults to all branches."`
	Exclude  string `json:"exclude,omitempty" jsonschema:"Exclude commits reachable from this branch or commit, e.g. main to see only a feature branch's commits."`
	Page
}

// GetCommitInput is the input of get_commit.
type GetCommitInput struct {
	Repo
	Hash string `json:"hash" jsonschema:"Commit hash (full or at least 7 characters)."`
}

// GetDiffInput is the input of get_diff.
type GetDiffInput struct {
	Repo
	Spec   string `json:"spec" jsonschema:"One commit hash for its diff, or a..b to compare (changes on a since it diverged from b), e.g. feature/x..main."`
	Path   string `json:"path,omitempty" jsonschema:"Only this file's section of the diff."`
	Offset int    `json:"offset,omitempty" jsonschema:"Offset to continue a truncated diff (next_offset from the previous call)."`
}

// FileInput is one file to write in a commit.
type FileInput struct {
	Path    string `json:"path" jsonschema:"File path from the repository root."`
	Content string `json:"content" jsonschema:"Full new file content (text)."`
}

// CreateCommitInput is the input of create_commit.
type CreateCommitInput struct {
	Repo
	Branch  string      `json:"branch" jsonschema:"Branch to commit to. Created from parent if it does not exist."`
	Message string      `json:"message" jsonschema:"Commit message."`
	Files   []FileInput `json:"files,omitempty" jsonschema:"Files to add or replace with full content."`
	Deletes []string    `json:"deletes,omitempty" jsonschema:"Paths of files to delete."`
	Author  string      `json:"author,omitempty" jsonschema:"Author as Name <email>. Defaults to the token's user."`
	Parent  string      `json:"parent,omitempty" jsonschema:"Parent commit hash. Needed when branch does not exist yet."`
}

// ListPullRequestsInput is the input of list_pull_requests.
type ListPullRequestsInput struct {
	Repo
	States            []string `json:"states,omitempty" jsonschema:"Any of open, merged, closed. Default open."`
	Query             string   `json:"query,omitempty" jsonschema:"Only pull requests whose title contains this text."`
	SourceBranch      string   `json:"source_branch,omitempty" jsonschema:"Only pull requests from this branch."`
	DestinationBranch string   `json:"destination_branch,omitempty" jsonschema:"Only pull requests into this branch."`
	Page
}

// GetPullRequestInput is the input of get_pull_request.
type GetPullRequestInput struct {
	PR
}

// PRPageInput is the input of paged pull request reads.
type PRPageInput struct {
	PR
	Page
}

// GetPullRequestDiffInput is the input of get_pull_request_diff.
type GetPullRequestDiffInput struct {
	PR
	Path   string `json:"path,omitempty" jsonschema:"Only this file's section of the diff. Call get_pull_request_diffstat first on large pull requests."`
	Offset int    `json:"offset,omitempty" jsonschema:"Offset to continue a truncated diff (next_offset from the previous call)."`
}

// CreatePullRequestInput is the input of create_pull_request.
type CreatePullRequestInput struct {
	Repo
	Title             string   `json:"title" jsonschema:"Pull request title."`
	SourceBranch      string   `json:"source_branch" jsonschema:"Branch with the changes."`
	DestinationBranch string   `json:"destination_branch,omitempty" jsonschema:"Branch to merge into. Defaults to the default branch."`
	Description       string   `json:"description,omitempty" jsonschema:"Pull request description (Markdown)."`
	Reviewers         []string `json:"reviewers,omitempty" jsonschema:"Reviewer ids: Bitbucket account ids or {uuid} values; Azure DevOps user ids (GUID) or email addresses."`
	Draft             bool     `json:"draft,omitempty" jsonschema:"Open as a draft."`
	CloseSourceBranch bool     `json:"close_source_branch,omitempty" jsonschema:"Delete the source branch after merge."`
}

// UpdatePullRequestInput is the input of update_pull_request.
type UpdatePullRequestInput struct {
	PR
	Title             *string   `json:"title,omitempty" jsonschema:"New title."`
	Description       *string   `json:"description,omitempty" jsonschema:"New description (replaces the old one)."`
	DestinationBranch *string   `json:"destination_branch,omitempty" jsonschema:"New destination branch."`
	Reviewers         *[]string `json:"reviewers,omitempty" jsonschema:"Full new reviewer list (replaces the old one)."`
	Draft             *bool     `json:"draft,omitempty" jsonschema:"Set or clear draft."`
}

// ClosePullRequestInput is the input of close_pull_request.
type ClosePullRequestInput struct {
	PR
	Message string `json:"message,omitempty" jsonschema:"Reason, shown on the pull request."`
}

// MergePullRequestInput is the input of merge_pull_request.
type MergePullRequestInput struct {
	PR
	Strategy          string `json:"strategy,omitempty" jsonschema:"merge_commit, squash or fast_forward. Defaults to the repository setting."`
	Message           string `json:"message,omitempty" jsonschema:"Merge commit message."`
	CloseSourceBranch *bool  `json:"close_source_branch,omitempty" jsonschema:"Delete the source branch after merging."`
	TaskID            string `json:"task_id,omitempty" jsonschema:"Only check a pending merge: the task_id returned by an earlier call."`
}

// ReviewPullRequestInput is the input of review_pull_request.
type ReviewPullRequestInput struct {
	PR
	Action string `json:"action" jsonschema:"approve, unapprove, request_changes or remove_request_changes."`
}

// AddCommentInput is the input of add_pull_request_comment.
type AddCommentInput struct {
	PR
	Body string `json:"body" jsonschema:"Comment text (Markdown)."`
}

// AddInlineCommentInput is the input of add_inline_comment.
type AddInlineCommentInput struct {
	PR
	Path string `json:"path" jsonschema:"Changed file path, as in get_pull_request_diffstat."`
	Line int    `json:"line,omitempty" jsonschema:"Line number. Omit to comment on the whole file."`
	Side string `json:"side,omitempty" jsonschema:"new (default): line in the new version; old: line in the old version (removed lines)."`
	Body string `json:"body" jsonschema:"Comment text (Markdown)."`
}

// CommentRef selects a comment.
type CommentRef struct {
	PR
	CommentID int `json:"comment_id" jsonschema:"Comment id from list_pull_request_comments."`
}

// ReplyInput is the input of reply_to_comment.
type ReplyInput struct {
	CommentRef
	Body string `json:"body" jsonschema:"Reply text (Markdown)."`
}

// UpdateCommentInput is the input of update_comment.
type UpdateCommentInput struct {
	CommentRef
	Body string `json:"body" jsonschema:"New comment text (replaces the old one)."`
}

// DeleteCommentInput is the input of delete_comment.
type DeleteCommentInput struct {
	CommentRef
}

// ResolveCommentInput is the input of resolve_comment.
type ResolveCommentInput struct {
	CommentRef
	Resolved *bool `json:"resolved,omitempty" jsonschema:"true (default) resolves the thread; false reopens it."`
}

// ListOutput is a page of items.
type ListOutput[T any] struct {
	Items      []T    `json:"items"`
	Count      int    `json:"count"`
	NextCursor string `json:"next_cursor,omitempty"`
	Total      int    `json:"total,omitempty"`
}

// TextOutput is a slice of a long text (file or diff) that may continue.
type TextOutput struct {
	Path       string `json:"path,omitempty"`
	Ref        string `json:"ref,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Binary     bool   `json:"binary,omitempty"`
	Offset     int    `json:"offset"`
	Length     int    `json:"length"`
	Truncated  bool   `json:"truncated"`
	NextOffset int    `json:"next_offset,omitempty"`
	Content    string `json:"content"`
}

// OKOutput confirms an action with no other result.
type OKOutput struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}
