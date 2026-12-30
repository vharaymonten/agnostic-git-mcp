package azuredevops

import (
	"strconv"
	"strings"

	"agnostic-git-mcp/internal/entity"
	"agnostic-git-mcp/pkg/errorx"
)

// commentIDBase packs a thread id and a comment id into the one number the comment tools
// take: comment 3 of thread 138 is 1380003. Azure DevOps numbers comments from 1 within a
// thread, so 10,000 leaves room for any real conversation.
const commentIDBase = 10000

func commentID(thread, comment int) string {
	return strconv.Itoa(thread*commentIDBase + comment)
}

// splitCommentID reverses commentID. A bare thread id (below the base) means its first comment.
func splitCommentID(id string) (thread, comment int, err error) {
	n, err := strconv.Atoi(strings.TrimSpace(id))
	if err != nil || n <= 0 {
		return 0, 0, errorx.E(errorx.CodeInvalid, errorx.Message("comment id must be a number from list_pull_request_comments"))
	}
	if n < commentIDBase {
		return n, 1, nil
	}
	return n / commentIDBase, n % commentIDBase, nil
}

func toUser(i adoIdentity) entity.User {
	return entity.User{ID: i.ID, Username: i.UniqueName, DisplayName: i.DisplayName}
}

func (c *Client) toRepository(org string, r *adoRepo) *entity.Repository {
	ref := repoRef{org: org, project: r.Project.Name, name: r.Name}
	out := &entity.Repository{
		FullName:      ref.fullName(),
		Name:          r.Name,
		Private:       !strings.EqualFold(r.Project.Visibility, "public"),
		DefaultBranch: shortRef(r.DefaultBranch),
		URL:           r.WebURL,
		UpdatedAt:     r.Project.LastUpdateTime.Time,
	}
	if out.URL == "" {
		out.URL = c.webURL(ref)
	}
	if r.IsDisabled {
		out.Description = "disabled repository"
	}
	return out
}

// prState maps active, completed and abandoned onto the neutral states.
func prState(s string) string {
	switch strings.ToLower(s) {
	case "active":
		return entity.PRStateOpen
	case "completed":
		return entity.PRStateMerged
	default:
		return entity.PRStateClosed
	}
}

// adoStatus maps neutral states to searchCriteria.status. More than one state asks for
// "all" and is filtered afterwards.
func adoStatus(states []string) string {
	if len(states) != 1 {
		return "all"
	}
	switch states[0] {
	case entity.PRStateOpen:
		return "active"
	case entity.PRStateMerged:
		return "completed"
	case entity.PRStateClosed:
		return "abandoned"
	}
	return "all"
}

// Votes: 10 approved, 5 approved with suggestions, 0 no vote, -5 waiting for author,
// -10 rejected.
const (
	voteApprove      = 10
	voteNone         = 0
	voteWaitOnAuthor = -5
)

func reviewStatus(vote int) string {
	switch {
	case vote > 0:
		return entity.ReviewApproved
	case vote < 0:
		return entity.ReviewChangesRequested
	default:
		return entity.ReviewPending
	}
}

func commitOf(r *adoCommitRef) string {
	if r == nil {
		return ""
	}
	return r.CommitID
}

func (c *Client) toPullRequest(rr repoRef, p *adoPR) *entity.PullRequest {
	out := &entity.PullRequest{
		ID:          strconv.Itoa(p.PullRequestID),
		Title:       p.Title,
		Description: p.Description,
		State:       prState(p.Status),
		Draft:       p.IsDraft,
		Author:      toUser(p.CreatedBy),
		Source:      entity.BranchRef{Branch: shortRef(p.SourceRefName), Commit: commitOf(p.LastMergeSourceCommit)},
		Destination: entity.BranchRef{Branch: shortRef(p.TargetRefName), Commit: commitOf(p.LastMergeTargetCommit)},
		URL:         c.webURL(rr) + "/pullrequest/" + strconv.Itoa(p.PullRequestID),
		CreatedAt:   p.CreationDate.Time,
		UpdatedAt:   p.ClosedDate.Time,
	}
	if p.CompletionOptions != nil {
		out.CloseSourceBranch = p.CompletionOptions.DeleteSourceBranch
	}
	if out.State == entity.PRStateMerged {
		out.MergeCommit = commitOf(p.LastMergeCommit)
	}
	for _, r := range p.Reviewers {
		out.Reviewers = append(out.Reviewers, entity.Reviewer{User: toUser(r.adoIdentity), Status: reviewStatus(r.Vote)})
	}
	return out
}

func toCommit(c *adoCommit) *entity.Commit {
	out := &entity.Commit{
		Hash:    c.CommitID,
		Message: strings.TrimRight(c.Comment, "\n"),
		Date:    c.Author.Date.Time,
		Parents: c.Parents,
		URL:     c.RemoteURL,
	}
	switch {
	case c.Author.Name != "" && c.Author.Email != "":
		out.Author = c.Author.Name + " <" + c.Author.Email + ">"
	default:
		out.Author = c.Author.Name + c.Author.Email
	}
	return out
}

// resolvedStatuses are thread statuses that count as resolved.
var resolvedStatuses = map[string]bool{"fixed": true, "wontfix": true, "closed": true, "bydesign": true}

func isSystem(c *adoComment) bool { return strings.EqualFold(c.CommentType, "system") }

func (c *Client) toComment(rr repoRef, prID string, t *adoThread, cm *adoComment) *entity.Comment {
	out := &entity.Comment{
		ID:        commentID(t.ID, cm.ID),
		Body:      cm.Content,
		Author:    toUser(cm.Author),
		Resolved:  resolvedStatuses[strings.ToLower(t.Status)],
		Deleted:   cm.IsDeleted || t.IsDeleted,
		URL:       c.webURL(rr) + "/pullrequest/" + prID + "?discussionId=" + strconv.Itoa(t.ID),
		CreatedAt: cm.PublishedDate.Time,
		UpdatedAt: cm.LastUpdatedDate.Time,
	}
	if cm.ParentCommentID != 0 {
		out.ParentID = commentID(t.ID, cm.ParentCommentID)
	}
	if tc := t.ThreadContext; tc != nil && tc.FilePath != "" {
		a := &entity.Anchor{Path: strings.TrimPrefix(tc.FilePath, "/")}
		switch {
		case tc.RightFileStart != nil:
			a.Line, a.Side = tc.RightFileStart.Line, entity.SideNew
		case tc.LeftFileStart != nil:
			a.Line, a.Side = tc.LeftFileStart.Line, entity.SideOld
		}
		out.Anchor = a
	}
	return out
}

func toThreadContext(a *entity.Anchor) *adoThreadContext {
	if a == nil {
		return nil
	}
	tc := &adoThreadContext{FilePath: itemPath(a.Path)}
	if a.Line > 0 {
		start, end := &adoPosition{Line: a.Line, Offset: 1}, &adoPosition{Line: a.Line, Offset: 1}
		if a.Side == entity.SideOld {
			tc.LeftFileStart, tc.LeftFileEnd = start, end
		} else {
			tc.RightFileStart, tc.RightFileEnd = start, end
		}
	}
	return tc
}

// activityTypes names the system threads Azure DevOps writes into a pull request.
var activityTypes = map[string]string{
	"StatusUpdate":       "status",
	"VoteUpdate":         "vote",
	"RefUpdate":          "push",
	"ReviewersUpdate":    "reviewers",
	"PolicyStatusUpdate": "policy",
	"MergeAttempt":       "merge_attempt",
	"IsDraftUpdate":      "draft",
}

func toActivity(t *adoThread) *entity.Activity {
	if len(t.Comments) == 0 {
		return nil
	}
	first := &t.Comments[0]
	typ := "comment"
	if isSystem(first) {
		typ = "update"
		if p, ok := t.Properties["CodeReviewThreadType"]; ok {
			if v, ok := activityTypes[p.String()]; ok {
				typ = v
			}
		}
	}
	body := first.Content
	if len(body) > 200 {
		body = body[:200] + "…"
	}
	return &entity.Activity{Type: typ, Actor: toUser(first.Author), Date: t.PublishedDate.Time, Detail: body}
}

func toTreeEntry(i *adoItem) *entity.TreeEntry {
	t := entity.EntryFile
	switch {
	case i.IsFolder || i.GitObjectType == "tree":
		t = entity.EntryDir
	case i.GitObjectType == "commit":
		t = entity.EntryLink
	}
	return &entity.TreeEntry{Path: strings.TrimPrefix(i.Path, "/"), Type: t}
}

func toSearchHit(org string, h *adoSearchHit) *entity.SearchHit {
	return &entity.SearchHit{
		Repository: org + "/" + h.Project.Name + "/" + h.Repository.Name,
		Path:       strings.TrimPrefix(h.Path, "/"),
		MatchCount: len(h.Matches["content"]),
	}
}
