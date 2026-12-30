package azuredevops

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"agnostic-git-mcp/internal/entity"
	"agnostic-git-mcp/pkg/errorx"
)

// mergeTaskID is the task id a pending merge reports. Azure DevOps completes a pull request
// in the background with no task resource, so MergeStatus polls the pull request itself.
const mergeTaskID = "completion"

type pullRequestAPI struct {
	c        *Client
	d        *differ
	ids      *identities
	repos    *repositoryAPI
	comments *commentAPI
}

func (a *pullRequestAPI) prURL(rr repoRef, id string, parts ...string) string {
	return a.c.repoURL(rr, append([]string{"pullrequests", esc(id)}, parts...)...)
}

func (a *pullRequestAPI) List(ctx context.Context, repo entity.RepoRef, f entity.PullRequestFilter, pg entity.PageRequest) ([]*entity.PullRequest, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	q := url.Values{"searchCriteria.status": {adoStatus(f.States)}}
	if f.SourceBranch != "" {
		q.Set("searchCriteria.sourceRefName", branchRef(f.SourceBranch))
	}
	if f.DestinationBranch != "" {
		q.Set("searchCriteria.targetRefName", branchRef(f.DestinationBranch))
	}
	skip, err := skipPage(q, "", pg)
	if err != nil {
		return nil, nil, err
	}
	var list adoList[adoPR]
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "pullrequests"), q, &list); err != nil {
		return nil, nil, err
	}
	// More than one state, and a title query, have no server-side filter.
	needle := strings.ToLower(f.Query)
	out := make([]*entity.PullRequest, 0, len(list.Value))
	for i := range list.Value {
		pr := a.c.toPullRequest(rr, &list.Value[i])
		if len(f.States) > 1 && !slices.Contains(f.States, pr.State) {
			continue
		}
		if needle != "" && !strings.Contains(strings.ToLower(pr.Title), needle) {
			continue
		}
		out = append(out, pr)
	}
	return out, nextSkip(skip, len(list.Value), pg.Size), nil
}

func (a *pullRequestAPI) get(ctx context.Context, rr repoRef, id string) (*adoPR, error) {
	var p adoPR
	if _, err := a.c.getJSON(ctx, a.prURL(rr, id), nil, &p); err != nil {
		return nil, err
	}
	return &p, nil
}

func (a *pullRequestAPI) Get(ctx context.Context, repo entity.RepoRef, id string) (*entity.PullRequest, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	p, err := a.get(ctx, rr, id)
	if err != nil {
		return nil, err
	}
	return a.c.toPullRequest(rr, p), nil
}

func (a *pullRequestAPI) reviewerIDs(ctx context.Context, org string, who []string) ([]string, error) {
	out := make([]string, 0, len(who))
	for _, w := range who {
		id, err := a.ids.resolve(ctx, org, w)
		if err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

func (a *pullRequestAPI) Create(ctx context.Context, repo entity.RepoRef, in entity.NewPullRequest) (*entity.PullRequest, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	target := in.DestinationBranch
	if target == "" {
		if target, err = a.repos.defaultBranch(ctx, rr); err != nil {
			return nil, err
		}
	}
	ids, err := a.reviewerIDs(ctx, rr.org, in.Reviewers)
	if err != nil {
		return nil, err
	}
	body := map[string]any{
		"title":         in.Title,
		"description":   in.Description,
		"sourceRefName": branchRef(in.SourceBranch),
		"targetRefName": branchRef(target),
		"isDraft":       in.Draft,
	}
	if len(ids) > 0 {
		rs := make([]map[string]string, 0, len(ids))
		for _, id := range ids {
			rs = append(rs, map[string]string{"id": id})
		}
		body["reviewers"] = rs
	}
	var p adoPR
	if _, err := a.c.sendJSON(ctx, http.MethodPost, a.c.repoURL(rr, "pullrequests"), nil, body, &p); err != nil {
		return nil, err
	}
	// Completion options are set with the documented update call rather than in the create
	// body, so delete-source-branch takes effect the same way the web UI sets it.
	if in.CloseSourceBranch {
		id := strconv.Itoa(p.PullRequestID)
		patch := map[string]any{"completionOptions": adoCompletion{DeleteSourceBranch: true}}
		if _, err := a.c.sendJSON(ctx, http.MethodPatch, a.prURL(rr, id), nil, patch, &p); err != nil {
			return nil, err
		}
	}
	return a.c.toPullRequest(rr, &p), nil
}

// Update patches title, description, draft and target branch in one call, then adds and
// removes reviewers one by one, as Azure DevOps keeps reviewers in their own resource.
func (a *pullRequestAPI) Update(ctx context.Context, repo entity.RepoRef, id string, in entity.PullRequestPatch) (*entity.PullRequest, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	body := map[string]any{}
	if in.Title != nil {
		body["title"] = *in.Title
	}
	if in.Description != nil {
		body["description"] = *in.Description
	}
	if in.Draft != nil {
		body["isDraft"] = *in.Draft
	}
	if in.DestinationBranch != nil {
		body["targetRefName"] = branchRef(*in.DestinationBranch)
	}
	if len(body) > 0 {
		if _, err := a.c.sendJSON(ctx, http.MethodPatch, a.prURL(rr, id), nil, body, nil); err != nil {
			return nil, err
		}
	}
	if in.Reviewers != nil {
		if err := a.setReviewers(ctx, rr, id, *in.Reviewers); err != nil {
			return nil, err
		}
	}
	return a.Get(ctx, repo, id)
}

func (a *pullRequestAPI) setReviewers(ctx context.Context, rr repoRef, id string, who []string) error {
	want, err := a.reviewerIDs(ctx, rr.org, who)
	if err != nil {
		return err
	}
	cur, err := a.get(ctx, rr, id)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, r := range cur.Reviewers {
		have[strings.ToLower(r.ID)] = true
	}
	wantSet := map[string]bool{}
	var add []map[string]string
	for _, w := range want {
		wantSet[strings.ToLower(w)] = true
		if !have[strings.ToLower(w)] {
			add = append(add, map[string]string{"id": w})
		}
	}
	if len(add) > 0 {
		if _, err := a.c.sendJSON(ctx, http.MethodPost, a.prURL(rr, id, "reviewers"), nil, add, nil); err != nil {
			return err
		}
	}
	for _, r := range cur.Reviewers {
		if !wantSet[strings.ToLower(r.ID)] {
			if _, err := a.c.sendJSON(ctx, http.MethodDelete, a.prURL(rr, id, "reviewers", esc(r.ID)), nil, nil, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// Close abandons the pull request; Azure DevOps has no delete. A message is posted as a
// comment first, as abandoning takes none.
func (a *pullRequestAPI) Close(ctx context.Context, repo entity.RepoRef, id, message string) (*entity.PullRequest, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(message) != "" {
		if _, err := a.comments.Create(ctx, repo, id, entity.NewComment{Body: message}); err != nil {
			return nil, err
		}
	}
	var p adoPR
	if _, err := a.c.sendJSON(ctx, http.MethodPatch, a.prURL(rr, id), nil, map[string]any{"status": "abandoned"}, &p); err != nil {
		return nil, err
	}
	return a.c.toPullRequest(rr, &p), nil
}

// adoStrategy maps neutral merge strategies. fast_forward is "rebase": Azure DevOps rebases
// the source onto the target and fast-forwards, which leaves no merge commit.
func adoStrategy(s string) string {
	switch s {
	case entity.MergeCommit:
		return "noFastForward"
	case entity.MergeSquash:
		return "squash"
	case entity.MergeFastForward:
		return "rebase"
	}
	return ""
}

// Merge completes the pull request. Azure DevOps needs the source commit it is completing,
// so a push that lands meanwhile makes the call fail instead of merging unseen code.
func (a *pullRequestAPI) Merge(ctx context.Context, repo entity.RepoRef, id string, in entity.MergeOptions) (*entity.MergeResult, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	cur, err := a.get(ctx, rr, id)
	if err != nil {
		return nil, err
	}
	if prState(cur.Status) != entity.PRStateOpen {
		return nil, errorx.E(errorx.CodeConflict, errorx.Message("pull request "+id+" is already "+prState(cur.Status)))
	}
	if cur.LastMergeSourceCommit == nil {
		return nil, errorx.E(errorx.CodeConflict, errorx.Message("Azure DevOps has not computed this pull request's merge yet; try again shortly"))
	}
	opts := adoCompletion{MergeStrategy: adoStrategy(in.Strategy), MergeCommitMessage: in.Message}
	if cur.CompletionOptions != nil {
		opts.DeleteSourceBranch = cur.CompletionOptions.DeleteSourceBranch
	}
	if in.CloseSourceBranch != nil {
		opts.DeleteSourceBranch = *in.CloseSourceBranch
	}
	body := map[string]any{
		"status":                "completed",
		"lastMergeSourceCommit": cur.LastMergeSourceCommit,
		"completionOptions":     opts,
	}
	var p adoPR
	if _, err := a.c.sendJSON(ctx, http.MethodPatch, a.prURL(rr, id), nil, body, &p); err != nil {
		return nil, err
	}
	return a.mergeResult(rr, &p)
}

func (a *pullRequestAPI) MergeStatus(ctx context.Context, repo entity.RepoRef, id, _ string) (*entity.MergeResult, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	p, err := a.get(ctx, rr, id)
	if err != nil {
		return nil, err
	}
	return a.mergeResult(rr, p)
}

// mergeResult reads a pull request after a completion request: completed is merged, a
// failed merge status is an error, anything else is still running.
func (a *pullRequestAPI) mergeResult(rr repoRef, p *adoPR) (*entity.MergeResult, error) {
	switch prState(p.Status) {
	case entity.PRStateMerged:
		return &entity.MergeResult{Status: entity.MergeStatusMerged, PullRequest: a.c.toPullRequest(rr, p)}, nil
	case entity.PRStateClosed:
		return nil, errorx.E(errorx.CodeConflict, errorx.Message("pull request was abandoned, not merged"))
	}
	switch p.MergeStatus {
	case "conflicts", "failure", "rejectedByPolicy":
		msg := "merge failed: " + p.MergeStatus
		if p.MergeFailureMessage != "" {
			msg += ": " + p.MergeFailureMessage
		}
		return nil, errorx.E(errorx.CodeConflict, errorx.Message(msg))
	}
	return &entity.MergeResult{Status: entity.MergeStatusPending, TaskID: mergeTaskID}, nil
}

func (a *pullRequestAPI) Review(ctx context.Context, repo entity.RepoRef, id, action string) error {
	rr, err := a.c.repo(repo)
	if err != nil {
		return err
	}
	var vote int
	switch action {
	case entity.ReviewActionApprove:
		vote = voteApprove
	case entity.ReviewActionRequestChanges:
		vote = voteWaitOnAuthor
	case entity.ReviewActionUnapprove, entity.ReviewActionRemoveRequestChanges:
		vote = voteNone
	default:
		return errorx.E(errorx.CodeInvalid, errorx.Message("unknown review action: "+action))
	}
	me, err := a.ids.me(ctx, rr.org)
	if err != nil {
		return err
	}
	_, err = a.c.sendJSON(ctx, http.MethodPut, a.prURL(rr, id, "reviewers", esc(me)), nil, map[string]int{"vote": vote}, nil)
	return err
}

// versions is what a pull request compares: its source against the merge base with its
// target. The last merge commits are used when Azure DevOps has them, so a completed pull
// request still diffs after its source branch is deleted.
func (a *pullRequestAPI) versions(ctx context.Context, rr repoRef, id string) (versionPair, error) {
	p, err := a.get(ctx, rr, id)
	if err != nil {
		return versionPair{}, err
	}
	v := versionPair{base: commitOf(p.LastMergeTargetCommit), target: commitOf(p.LastMergeSourceCommit), common: true}
	if v.base == "" || v.target == "" {
		v.base, v.target = shortRef(p.TargetRefName), shortRef(p.SourceRefName)
	}
	return v, nil
}

func (a *pullRequestAPI) Diff(ctx context.Context, repo entity.RepoRef, id string) (string, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return "", err
	}
	v, err := a.versions(ctx, rr, id)
	if err != nil {
		return "", err
	}
	return a.d.diff(ctx, rr, v)
}

func (a *pullRequestAPI) DiffStat(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.FileChange, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	v, err := a.versions(ctx, rr, id)
	if err != nil {
		return nil, nil, err
	}
	return a.d.diffStat(ctx, rr, v, pg)
}

func (a *pullRequestAPI) Commits(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	q := url.Values{}
	if pg.Size > 0 {
		q.Set("$top", itoa(pg.Size))
	}
	if pg.Cursor != "" {
		q.Set("continuationToken", pg.Cursor)
	}
	var list adoList[adoCommit]
	resp, err := a.c.getJSON(ctx, a.prURL(rr, id, "commits"), q, &list)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Commit, 0, len(list.Value))
	for i := range list.Value {
		out = append(out, toCommit(&list.Value[i]))
	}
	return out, &entity.Page{Next: resp.header.Get(continuationHeader)}, nil
}

// Activity lists the pull request's threads in order: system threads (status, votes,
// pushes, reviewer changes) and the first comment of each discussion.
func (a *pullRequestAPI) Activity(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Activity, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	threads, err := a.comments.threads(ctx, rr, id)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Activity, 0, len(threads))
	for i := range threads {
		if act := toActivity(&threads[i]); act != nil {
			out = append(out, act)
		}
	}
	return pageOf(out, pg)
}
