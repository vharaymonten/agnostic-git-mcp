// Package entity holds provider-neutral models. Nothing here may be specific to one git
// host: Bitbucket, GitHub and GitLab all map onto these types.
package entity

import (
	"slices"
	"strings"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// RepoRef identifies a repository. Owner is the Bitbucket workspace, the Azure DevOps
// organization/project, the GitHub owner or the GitLab namespace, so it may contain "/".
type RepoRef struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// String returns "owner/name".
func (r RepoRef) String() string { return r.Owner + "/" + r.Name }

// ParseRepoRef parses "owner/name", or "name" when defaultOwner is set. The name is the
// last segment and the owner is everything before it, so "org/project/repo" has owner
// "org/project". Whether an owner has the right number of segments is the provider's call.
func ParseRepoRef(s, defaultOwner string) (RepoRef, error) {
	s = strings.Trim(strings.TrimSpace(s), "/")
	if s == "" {
		return RepoRef{}, errorx.E(errorx.CodeInvalid, errorx.Message("repository is required, as owner/repo"))
	}
	i := strings.LastIndex(s, "/")
	if i < 0 {
		if defaultOwner == "" {
			return RepoRef{}, errorx.E(errorx.CodeInvalid,
				errorx.Message("repository must be owner/repo (no default owner is configured)"))
		}
		return RepoRef{Owner: defaultOwner, Name: s}, nil
	}
	owner, name := s[:i], s[i+1:]
	if name == "" || slices.Contains(strings.Split(owner, "/"), "") {
		return RepoRef{}, errorx.E(errorx.CodeInvalid, errorx.Message("repository must be owner/repo, got "+s))
	}
	return RepoRef{Owner: owner, Name: name}, nil
}

// ResolveRepoRef parses s for a host whose full names look like format, such as
// "organization/project/repo". A shorter name takes its missing leading parts from
// defaultOwner, so with default owner "acme" both "web/api" and, with "acme/web", "api"
// become "acme/web/api". An empty format falls back to ParseRepoRef.
func ResolveRepoRef(s, defaultOwner, format string) (RepoRef, error) {
	if format == "" {
		return ParseRepoRef(s, defaultOwner)
	}
	want := strings.Count(format, "/") + 1
	s = strings.Trim(strings.TrimSpace(s), "/")
	if s == "" {
		return RepoRef{}, errorx.E(errorx.CodeInvalid, errorx.Message("repository is required, as "+format))
	}
	segs := strings.Split(s, "/")
	if missing := want - len(segs); missing > 0 && defaultOwner != "" {
		def := strings.Split(strings.Trim(defaultOwner, "/"), "/")
		if len(def) >= missing {
			segs = append(append([]string{}, def[:missing]...), segs...)
		}
	}
	if len(segs) != want || slices.Contains(segs, "") {
		hint := "repository must be " + format + ", got " + s
		if len(segs) < want {
			hint += " (no default owner covers the missing part)"
		}
		return RepoRef{}, errorx.E(errorx.CodeInvalid, errorx.Message(hint))
	}
	return RepoRef{Owner: strings.Join(segs[:want-1], "/"), Name: segs[want-1]}, nil
}

// PageRequest asks for one page. Cursor is opaque and comes from a previous Page.Next.
type PageRequest struct {
	Cursor string
	Size   int
}

// Page describes where a list continues.
type Page struct {
	Next  string `json:"next_cursor,omitempty"`
	Total int    `json:"total,omitempty"`
}

// User is an account on the git host.
type User struct {
	ID          string `json:"id,omitempty"`
	Username    string `json:"username,omitempty"`
	DisplayName string `json:"display_name,omitempty"`
}

// Repository is a hosted repository.
type Repository struct {
	FullName      string    `json:"full_name"`
	Name          string    `json:"name"`
	Description   string    `json:"description,omitempty"`
	Private       bool      `json:"private"`
	DefaultBranch string    `json:"default_branch,omitempty"`
	Language      string    `json:"language,omitempty"`
	URL           string    `json:"url,omitempty"`
	UpdatedAt     time.Time `json:"updated_at,omitzero"`
}

// Pull request states, normalised across hosts.
const (
	PRStateOpen   = "open"
	PRStateMerged = "merged"
	PRStateClosed = "closed"
)

// Reviewer statuses.
const (
	ReviewApproved         = "approved"
	ReviewChangesRequested = "changes_requested"
	ReviewPending          = "pending"
)

// BranchRef is one side of a pull request.
type BranchRef struct {
	Branch     string `json:"branch"`
	Commit     string `json:"commit,omitempty"`
	Repository string `json:"repository,omitempty"`
}

// Reviewer is a requested or participating reviewer.
type Reviewer struct {
	User   User   `json:"user"`
	Status string `json:"status"`
}

// PullRequest is a pull request (merge request on GitLab).
type PullRequest struct {
	ID                string     `json:"id"`
	Title             string     `json:"title"`
	Description       string     `json:"description,omitempty"`
	State             string     `json:"state"`
	Draft             bool       `json:"draft,omitempty"`
	Author            User       `json:"author"`
	Source            BranchRef  `json:"source"`
	Destination       BranchRef  `json:"destination"`
	Reviewers         []Reviewer `json:"reviewers,omitempty"`
	CloseSourceBranch bool       `json:"close_source_branch,omitempty"`
	MergeCommit       string     `json:"merge_commit,omitempty"`
	CommentCount      int        `json:"comment_count,omitempty"`
	TaskCount         int        `json:"task_count,omitempty"`
	URL               string     `json:"url,omitempty"`
	CreatedAt         time.Time  `json:"created_at,omitzero"`
	UpdatedAt         time.Time  `json:"updated_at,omitzero"`
}

// PullRequestFilter narrows a pull request list.
type PullRequestFilter struct {
	States            []string
	Query             string
	SourceBranch      string
	DestinationBranch string
}

// NewPullRequest is the input to create a pull request.
type NewPullRequest struct {
	Title             string
	Description       string
	SourceBranch      string
	DestinationBranch string
	Reviewers         []string
	Draft             bool
	CloseSourceBranch bool
}

// PullRequestPatch updates a pull request. Nil fields are left unchanged.
type PullRequestPatch struct {
	Title             *string
	Description       *string
	DestinationBranch *string
	Reviewers         *[]string
	Draft             *bool
}

// Merge strategies.
const (
	MergeCommit      = "merge_commit"
	MergeSquash      = "squash"
	MergeFastForward = "fast_forward"
)

// MergeOptions controls a merge.
type MergeOptions struct {
	Strategy          string
	Message           string
	CloseSourceBranch *bool
}

// Merge statuses.
const (
	MergeStatusMerged  = "merged"
	MergeStatusPending = "pending"
)

// MergeResult is the outcome of a merge, which may still be running on the host.
type MergeResult struct {
	Status      string       `json:"status"`
	TaskID      string       `json:"task_id,omitempty"`
	PullRequest *PullRequest `json:"pull_request,omitempty"`
}

// Review actions.
const (
	ReviewActionApprove              = "approve"
	ReviewActionUnapprove            = "unapprove"
	ReviewActionRequestChanges       = "request_changes"
	ReviewActionRemoveRequestChanges = "remove_request_changes"
)

// File change statuses.
const (
	ChangeAdded    = "added"
	ChangeRemoved  = "removed"
	ChangeModified = "modified"
	ChangeRenamed  = "renamed"
)

// FileChange is one file in a diffstat.
type FileChange struct {
	Path         string `json:"path"`
	OldPath      string `json:"old_path,omitempty"`
	Status       string `json:"status"`
	LinesAdded   int    `json:"lines_added"`
	LinesRemoved int    `json:"lines_removed"`
}

// Anchor sides.
const (
	SideNew = "new"
	SideOld = "old"
)

// Anchor pins a comment to a file, and optionally a line on one side of the diff.
type Anchor struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
	Side string `json:"side,omitempty"`
}

// Comment is a pull request comment.
type Comment struct {
	ID        string    `json:"id"`
	Body      string    `json:"body"`
	Author    User      `json:"author"`
	Anchor    *Anchor   `json:"anchor,omitempty"`
	ParentID  string    `json:"parent_id,omitempty"`
	Resolved  bool      `json:"resolved,omitempty"`
	Deleted   bool      `json:"deleted,omitempty"`
	URL       string    `json:"url,omitempty"`
	CreatedAt time.Time `json:"created_at,omitzero"`
	UpdatedAt time.Time `json:"updated_at,omitzero"`
}

// NewComment is the input to create a comment: general (no anchor), file or line
// (anchor), or a reply (parent id).
type NewComment struct {
	Body     string
	Anchor   *Anchor
	ParentID string
}

// Activity types. Hosts report different events; anything unknown is update or other.
const (
	ActivityUpdate           = "update"
	ActivityComment          = "comment"
	ActivityApproval         = "approval"
	ActivityChangesRequested = "changes_requested"
	ActivityStatus           = "status"
	ActivityVote             = "vote"
	ActivityPush             = "push"
	ActivityReviewers        = "reviewers"
	ActivityPolicy           = "policy"
	ActivityMergeAttempt     = "merge_attempt"
	ActivityDraft            = "draft"
	ActivityOther            = "other"
)

// Activity is one event in a pull request timeline.
type Activity struct {
	Type   string    `json:"type"`
	Actor  User      `json:"actor"`
	Date   time.Time `json:"date,omitzero"`
	Detail string    `json:"detail,omitempty"`
}

// Commit is a commit.
type Commit struct {
	Hash    string    `json:"hash"`
	Message string    `json:"message,omitempty"`
	Author  string    `json:"author,omitempty"`
	Date    time.Time `json:"date,omitzero"`
	Parents []string  `json:"parents,omitempty"`
	URL     string    `json:"url,omitempty"`
}

// CommitFilter narrows a commit list.
type CommitFilter struct {
	Revision string
	Exclude  string
}

// FileWrite is a file to add or replace in a new commit.
type FileWrite struct {
	Path    string
	Content string
}

// NewCommit creates a commit from file contents, without a local clone.
type NewCommit struct {
	Branch  string
	Message string
	Author  string
	Parents []string
	Files   []FileWrite
	Deletes []string
}

// Branch is a branch and its head commit.
type Branch struct {
	Name      string `json:"name"`
	Target    Commit `json:"target"`
	IsDefault bool   `json:"is_default,omitempty"`
	URL       string `json:"url,omitempty"`
}

// Tree entry types.
const (
	EntryFile = "file"
	EntryDir  = "dir"
	EntryLink = "link"
)

// TreeEntry is a file or directory at a ref.
type TreeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	Size int64  `json:"size,omitempty"`
}

// File is a file's content at a ref.
type File struct {
	Path    string `json:"path"`
	Ref     string `json:"ref"`
	Size    int64  `json:"size"`
	Binary  bool   `json:"binary,omitempty"`
	Content string `json:"-"`
}

// Code search modes.
const (
	SearchModeContent = "content"
	SearchModePath    = "path"
)

// SearchLine is one matching line.
type SearchLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
}

// SearchHit is one file that matched a code search.
type SearchHit struct {
	Repository string       `json:"repository"`
	Path       string       `json:"path"`
	MatchCount int          `json:"match_count,omitempty"`
	Lines      []SearchLine `json:"lines,omitempty"`
}
