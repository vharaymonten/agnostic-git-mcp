package service

// Tool input fields, as named in "<field> is required" messages.
const (
	fieldBody          = "body"
	fieldBranch        = "branch"
	fieldCommentID     = "comment_id"
	fieldHash          = "hash"
	fieldMessage       = "message"
	fieldName          = "name"
	fieldPath          = "path"
	fieldPullRequestID = "pull_request_id"
	fieldQuery         = "query"
	fieldSourceBranch  = "source_branch"
	fieldSpec          = "spec"
	fieldTitle         = "title"
	fieldWorkspace     = "workspace"
)

// Commit hash lengths accepted as a hash rather than a branch name.
const (
	minHashLen = 7
	maxHashLen = 40
)

// Directory listing depth.
const (
	minListDepth = 1
	maxListDepth = 10
)

// repoQualifier limits a code search to one repository.
const repoQualifier = "repo:"

// allowAll is the allow_repos pattern that matches every repository.
const allowAll = "*"
