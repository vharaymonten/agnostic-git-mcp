package bitbucket

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
)

func toUser(a bbAccount) entity.User {
	id := a.UUID
	if id == "" {
		id = a.AccountID
	}
	return entity.User{ID: id, Username: a.Nickname, DisplayName: a.DisplayName}
}

func toRepository(r *bbRepo) *entity.Repository {
	out := &entity.Repository{
		FullName:    r.FullName,
		Name:        r.Slug,
		Description: r.Description,
		Private:     r.IsPrivate,
		Language:    r.Language,
		URL:         r.Links.HTML.Href,
		UpdatedAt:   r.UpdatedOn,
	}
	if out.Name == "" {
		out.Name = r.Name
	}
	if r.MainBranch != nil {
		out.DefaultBranch = r.MainBranch.Name
	}
	return out
}

// prState maps OPEN, MERGED, DECLINED and SUPERSEDED onto the neutral states.
func prState(s string) string {
	switch strings.ToUpper(s) {
	case bbStateOpen:
		return entity.PRStateOpen
	case bbStateMerged:
		return entity.PRStateMerged
	default:
		return entity.PRStateClosed
	}
}

// bbStates maps neutral states to Bitbucket's state query values.
func bbStates(states []string) []string {
	var out []string
	for _, s := range states {
		switch strings.ToLower(s) {
		case entity.PRStateOpen:
			out = append(out, bbStateOpen)
		case entity.PRStateMerged:
			out = append(out, bbStateMerged)
		case entity.PRStateClosed:
			out = append(out, bbStateDeclined, bbStateSuperseded)
		}
	}
	return out
}

func toSide(s bbSide) entity.BranchRef {
	out := entity.BranchRef{Branch: s.Branch.Name}
	if s.Commit != nil {
		out.Commit = s.Commit.Hash
	}
	if s.Repository != nil {
		out.Repository = s.Repository.FullName
	}
	return out
}

func toPullRequest(p *bbPR) *entity.PullRequest {
	out := &entity.PullRequest{
		ID:                strconv.Itoa(p.ID),
		Title:             p.Title,
		Description:       p.Description,
		State:             prState(p.State),
		Draft:             p.Draft,
		Author:            toUser(p.Author),
		Source:            toSide(p.Source),
		Destination:       toSide(p.Destination),
		CloseSourceBranch: p.CloseSourceBranch,
		CommentCount:      p.CommentCount,
		TaskCount:         p.TaskCount,
		URL:               p.Links.HTML.Href,
		CreatedAt:         p.CreatedOn,
		UpdatedAt:         p.UpdatedOn,
	}
	if p.MergeCommit != nil {
		out.MergeCommit = p.MergeCommit.Hash
	}
	out.Reviewers = toReviewers(p.Reviewers, p.Participants)
	return out
}

// toReviewers merges requested reviewers with participants, whose state says whether
// they approved or requested changes.
func toReviewers(reviewers []bbAccount, participants []bbParticipant) []entity.Reviewer {
	status := map[string]string{}
	for _, pt := range participants {
		switch {
		case pt.State != nil && *pt.State == bbParticipantChangesRequested:
			status[pt.User.UUID] = entity.ReviewChangesRequested
		case pt.Approved || (pt.State != nil && *pt.State == bbParticipantApproved):
			status[pt.User.UUID] = entity.ReviewApproved
		}
	}
	seen := map[string]bool{}
	var out []entity.Reviewer
	for _, r := range reviewers {
		s := status[r.UUID]
		if s == "" {
			s = entity.ReviewPending
		}
		out = append(out, entity.Reviewer{User: toUser(r), Status: s})
		seen[r.UUID] = true
	}
	for _, pt := range participants {
		if seen[pt.User.UUID] || status[pt.User.UUID] == "" {
			continue
		}
		out = append(out, entity.Reviewer{User: toUser(pt.User), Status: status[pt.User.UUID]})
		seen[pt.User.UUID] = true
	}
	return out
}

func toComment(c *bbComment) *entity.Comment {
	out := &entity.Comment{
		ID:        strconv.Itoa(c.ID),
		Body:      c.Content.Raw,
		Author:    toUser(c.User),
		Deleted:   c.Deleted,
		Resolved:  len(c.Resolution) > 0 && string(c.Resolution) != jsonNull,
		URL:       c.Links.HTML.Href,
		CreatedAt: c.CreatedOn,
		UpdatedAt: c.UpdatedOn,
	}
	if c.Parent != nil {
		out.ParentID = strconv.Itoa(c.Parent.ID)
	}
	if c.Inline != nil {
		a := &entity.Anchor{Path: c.Inline.Path}
		switch {
		case c.Inline.To != nil:
			a.Line, a.Side = *c.Inline.To, entity.SideNew
		case c.Inline.From != nil:
			a.Line, a.Side = *c.Inline.From, entity.SideOld
		}
		out.Anchor = a
	}
	return out
}

func toInline(a *entity.Anchor) *bbInline {
	if a == nil {
		return nil
	}
	in := &bbInline{Path: a.Path}
	if a.Line > 0 {
		line := a.Line
		if a.Side == entity.SideOld {
			in.From = &line
		} else {
			in.To = &line
		}
	}
	return in
}

func toCommit(c *bbCommit) *entity.Commit {
	out := &entity.Commit{
		Hash:    c.Hash,
		Message: strings.TrimRight(c.Message, "\n"),
		Author:  c.Author.Raw,
		Date:    c.Date,
		URL:     c.Links.HTML.Href,
	}
	if out.Author == "" && c.Author.User != nil {
		out.Author = c.Author.User.DisplayName
	}
	for _, p := range c.Parents {
		out.Parents = append(out.Parents, p.Hash)
	}
	return out
}

func toBranch(b *bbBranch) *entity.Branch {
	return &entity.Branch{Name: b.Name, Target: *toCommit(&b.Target), URL: b.Links.HTML.Href}
}

func toFileChange(d *bbDiffStat) *entity.FileChange {
	out := &entity.FileChange{LinesAdded: d.LinesAdded, LinesRemoved: d.LinesRemoved}
	if d.New != nil {
		out.Path = d.New.Path
	}
	if d.Old != nil {
		out.OldPath = d.Old.Path
		if out.Path == "" {
			out.Path = d.Old.Path
		}
	}
	switch d.Status {
	case bbDiffAdded:
		out.Status = entity.ChangeAdded
	case bbDiffRemoved:
		out.Status = entity.ChangeRemoved
	case bbDiffRenamed:
		out.Status = entity.ChangeRenamed
	default:
		out.Status = entity.ChangeModified
	}
	if out.OldPath == out.Path {
		out.OldPath = ""
	}
	return out
}

func toTreeEntry(e *bbTreeEntry) *entity.TreeEntry {
	t := entity.EntryFile
	switch e.Type {
	case bbEntryDirectory:
		t = entity.EntryDir
	case bbEntryLink:
		t = entity.EntryLink
	}
	return &entity.TreeEntry{Path: e.Path, Type: t, Size: e.Size}
}

var repoFromHref = regexp.MustCompile(`/repositories/([^/]+/[^/]+)/`)

func toSearchHit(h *bbSearchHit) *entity.SearchHit {
	out := &entity.SearchHit{Path: h.File.Path, MatchCount: h.ContentMatchCount}
	if h.File.Commit != nil && h.File.Commit.Repository != nil {
		out.Repository = h.File.Commit.Repository.FullName
	}
	if out.Repository == "" {
		if m := repoFromHref.FindStringSubmatch(h.File.Links.Self.Href); m != nil {
			out.Repository = m[1]
		}
	}
	for _, cm := range h.ContentMatches {
		for _, l := range cm.Lines {
			var sb strings.Builder
			for _, s := range l.Segments {
				sb.WriteString(s.Text)
			}
			out.Lines = append(out.Lines, entity.SearchLine{Line: l.Line, Text: sb.String()})
		}
	}
	return out
}

func toActivity(a *bbActivity) *entity.Activity {
	switch {
	case a.Update != nil:
		return &entity.Activity{Type: entity.ActivityUpdate, Actor: toUser(a.Update.Author), Date: a.Update.Date,
			Detail: "state " + prState(a.Update.State) + ", title " + a.Update.Title}
	case a.Approval != nil:
		return &entity.Activity{Type: entity.ActivityApproval, Actor: toUser(a.Approval.User), Date: a.Approval.Date}
	case a.ChangesRequested != nil:
		return &entity.Activity{Type: entity.ActivityChangesRequested, Actor: toUser(a.ChangesRequested.User), Date: a.ChangesRequested.Date}
	case a.Comment != nil:
		body := a.Comment.Content.Raw
		if len(body) > maxActivityBody {
			body = body[:maxActivityBody] + "…"
		}
		return &entity.Activity{Type: entity.ActivityComment, Actor: toUser(a.Comment.User), Date: a.Comment.CreatedOn, Detail: body}
	default:
		return &entity.Activity{Type: entity.ActivityOther}
	}
}

func pageOf[T any](p *bbPage[T]) *entity.Page {
	out := &entity.Page{Next: cursorFrom(p.Next)}
	if p.Size != nil {
		out.Total = *p.Size
	}
	return out
}
