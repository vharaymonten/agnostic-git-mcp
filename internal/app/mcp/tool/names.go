package tool

// Tool names. Users write permission rules against them, so they must stay stable.
const (
	toolListRepositories = "list_repositories"
	toolGetRepository    = "get_repository"
	toolListBranches     = "list_branches"
	toolGetBranch        = "get_branch"
	toolCreateBranch     = "create_branch"
	toolDeleteBranch     = "delete_branch"

	toolGetFile        = "get_file"
	toolListDirectory  = "list_directory"
	toolGetFileHistory = "get_file_history"
	toolSearchCode     = "search_code"

	toolListCommits  = "list_commits"
	toolGetCommit    = "get_commit"
	toolGetDiff      = "get_diff"
	toolCreateCommit = "create_commit"

	toolListPullRequests        = "list_pull_requests"
	toolGetPullRequest          = "get_pull_request"
	toolGetPullRequestDiff      = "get_pull_request_diff"
	toolGetPullRequestDiffstat  = "get_pull_request_diffstat"
	toolListPullRequestCommits  = "list_pull_request_commits"
	toolListPullRequestActivity = "list_pull_request_activity"
	toolCreatePullRequest       = "create_pull_request"
	toolUpdatePullRequest       = "update_pull_request"
	toolClosePullRequest        = "close_pull_request"
	toolMergePullRequest        = "merge_pull_request"
	toolReviewPullRequest       = "review_pull_request"

	toolListPullRequestComments = "list_pull_request_comments"
	toolAddPullRequestComment   = "add_pull_request_comment"
	toolAddInlineComment        = "add_inline_comment"
	toolReplyToComment          = "reply_to_comment"
	toolUpdateComment           = "update_comment"
	toolDeleteComment           = "delete_comment"
	toolResolveComment          = "resolve_comment"
)
