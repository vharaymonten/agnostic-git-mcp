package bitbucket

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

type pullRequestAPI struct{ c *Client }

func (a *pullRequestAPI) prPath(repo entity.RepoRef, id string, parts ...string) string {
	return repoPath(repo.Owner, repo.Name, append([]string{"pullrequests", esc(id)}, parts...)...)
}

func (a *pullRequestAPI) List(ctx context.Context, repo entity.RepoRef, f entity.PullRequestFilter, pg entity.PageRequest) ([]*entity.PullRequest, *entity.Page, error) {
	q := pageQuery(nil, pg.Size, pg.Cursor)
	for _, s := range bbStates(f.States) {
		q.Add("state", s)
	}
	var conds []string
	if f.Query != "" {
		conds = append(conds, "title ~ "+bbql(f.Query))
	}
	if f.SourceBranch != "" {
		conds = append(conds, "source.branch.name = "+bbql(f.SourceBranch))
	}
	if f.DestinationBranch != "" {
		conds = append(conds, "destination.branch.name = "+bbql(f.DestinationBranch))
	}
	if len(conds) > 0 {
		q.Set("q", strings.Join(conds, " AND "))
	}
	var page bbPage[bbPR]
	if err := a.c.getJSON(ctx, repoPath(repo.Owner, repo.Name, "pullrequests"), q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.PullRequest, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toPullRequest(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *pullRequestAPI) Get(ctx context.Context, repo entity.RepoRef, id string) (*entity.PullRequest, error) {
	var p bbPR
	if err := a.c.getJSON(ctx, a.prPath(repo, id), nil, &p); err != nil {
		return nil, err
	}
	return toPullRequest(&p), nil
}

func reviewerRefs(ids []string) []map[string]string {
	out := make([]map[string]string, 0, len(ids))
	for _, id := range ids {
		if strings.HasPrefix(id, "{") {
			out = append(out, map[string]string{"uuid": id})
		} else {
			out = append(out, map[string]string{"account_id": id})
		}
	}
	return out
}

func (a *pullRequestAPI) Create(ctx context.Context, repo entity.RepoRef, in entity.NewPullRequest) (*entity.PullRequest, error) {
	body := map[string]any{
		"title":               in.Title,
		"description":         in.Description,
		"source":              map[string]any{"branch": map[string]string{"name": in.SourceBranch}},
		"close_source_branch": in.CloseSourceBranch,
		"draft":               in.Draft,
	}
	if in.DestinationBranch != "" {
		body["destination"] = map[string]any{"branch": map[string]string{"name": in.DestinationBranch}}
	}
	if len(in.Reviewers) > 0 {
		body["reviewers"] = reviewerRefs(in.Reviewers)
	}
	var p bbPR
	if _, err := a.c.sendJSON(ctx, http.MethodPost, repoPath(repo.Owner, repo.Name, "pullrequests"), nil, body, &p); err != nil {
		return nil, err
	}
	return toPullRequest(&p), nil
}

// Update reads the pull request first and sends title and reviewers back, because
// Bitbucket's PUT treats the body as the new state for those fields.
func (a *pullRequestAPI) Update(ctx context.Context, repo entity.RepoRef, id string, in entity.PullRequestPatch) (*entity.PullRequest, error) {
	var cur bbPR
	if err := a.c.getJSON(ctx, a.prPath(repo, id), nil, &cur); err != nil {
		return nil, err
	}
	body := map[string]any{"title": cur.Title}
	if in.Title != nil {
		body["title"] = *in.Title
	}
	if in.Description != nil {
		body["description"] = *in.Description
	}
	if in.DestinationBranch != nil {
		body["destination"] = map[string]any{"branch": map[string]string{"name": *in.DestinationBranch}}
	}
	if in.Draft != nil {
		body["draft"] = *in.Draft
	}
	if in.Reviewers != nil {
		body["reviewers"] = reviewerRefs(*in.Reviewers)
	} else {
		ids := make([]string, 0, len(cur.Reviewers))
		for _, r := range cur.Reviewers {
			ids = append(ids, r.UUID)
		}
		body["reviewers"] = reviewerRefs(ids)
	}
	var p bbPR
	if _, err := a.c.sendJSON(ctx, http.MethodPut, a.prPath(repo, id), nil, body, &p); err != nil {
		return nil, err
	}
	return toPullRequest(&p), nil
}

// Close declines the pull request. Bitbucket Cloud has no delete.
func (a *pullRequestAPI) Close(ctx context.Context, repo entity.RepoRef, id, message string) (*entity.PullRequest, error) {
	var body any
	if message != "" {
		body = map[string]string{"message": message}
	}
	var p bbPR
	if _, err := a.c.sendJSON(ctx, http.MethodPost, a.prPath(repo, id, "decline"), nil, body, &p); err != nil {
		return nil, err
	}
	return toPullRequest(&p), nil
}

// Merge starts an asynchronous merge. Bitbucket answers 200 with the merged pull request
// when it finishes quickly, or 202 with a task-status Location to poll.
func (a *pullRequestAPI) Merge(ctx context.Context, repo entity.RepoRef, id string, in entity.MergeOptions) (*entity.MergeResult, error) {
	body := map[string]any{"type": bbTypePullRequest}
	if in.Strategy != "" {
		body["merge_strategy"] = in.Strategy
	}
	if in.Message != "" {
		body["message"] = in.Message
	}
	if in.CloseSourceBranch != nil {
		body["close_source_branch"] = *in.CloseSourceBranch
	}
	q := map[string][]string{"async": {"true"}}
	resp, err := a.c.sendJSON(ctx, http.MethodPost, a.prPath(repo, id, "merge"), q, body, nil)
	if err != nil {
		return nil, err
	}
	if resp.status == http.StatusAccepted {
		loc := resp.header.Get(constant.HeaderLocation)
		taskID := path.Base(strings.TrimRight(loc, "/"))
		if loc == "" || taskID == "" {
			return nil, errorx.E(errorx.CodeGateway, errorx.Message("Bitbucket accepted the merge but returned no task id"))
		}
		return &entity.MergeResult{Status: entity.MergeStatusPending, TaskID: taskID}, nil
	}
	var p bbPR
	if err := json.Unmarshal(resp.body, &p); err != nil {
		return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("unexpected merge response from Bitbucket"))
	}
	return &entity.MergeResult{Status: entity.MergeStatusMerged, PullRequest: toPullRequest(&p)}, nil
}

func (a *pullRequestAPI) MergeStatus(ctx context.Context, repo entity.RepoRef, id, taskID string) (*entity.MergeResult, error) {
	var t bbMergeTask
	if err := a.c.getJSON(ctx, a.prPath(repo, id, "merge", "task-status", esc(taskID)), nil, &t); err != nil {
		return nil, err
	}
	if t.TaskStatus != bbMergeTaskSuccess {
		return &entity.MergeResult{Status: entity.MergeStatusPending, TaskID: taskID}, nil
	}
	var res struct {
		bbPR
		Type  string `json:"type"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(t.MergeResult, &res); err != nil {
		return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("unexpected merge status from Bitbucket"))
	}
	if res.Type == bbTypeError || res.Error != nil {
		msg := "merge failed"
		if res.Error != nil && res.Error.Message != "" {
			msg = "merge failed: " + res.Error.Message
		}
		return nil, errorx.E(errorx.CodeConflict, errorx.Message(msg))
	}
	return &entity.MergeResult{Status: entity.MergeStatusMerged, PullRequest: toPullRequest(&res.bbPR)}, nil
}

func (a *pullRequestAPI) Review(ctx context.Context, repo entity.RepoRef, id, action string) error {
	var method, endpoint string
	switch action {
	case entity.ReviewActionApprove:
		method, endpoint = http.MethodPost, bbReviewApprove
	case entity.ReviewActionUnapprove:
		method, endpoint = http.MethodDelete, bbReviewApprove
	case entity.ReviewActionRequestChanges:
		method, endpoint = http.MethodPost, bbReviewRequestChanges
	case entity.ReviewActionRemoveRequestChanges:
		method, endpoint = http.MethodDelete, bbReviewRequestChanges
	default:
		return errorx.E(errorx.CodeInvalid, errorx.Message("unknown review action: "+action))
	}
	_, err := a.c.sendJSON(ctx, method, a.prPath(repo, id, endpoint), nil, nil, nil)
	return err
}

// Diff follows Bitbucket's 302 to /diff/{spec}; net/http keeps the auth header because
// the redirect stays on the same host.
func (a *pullRequestAPI) Diff(ctx context.Context, repo entity.RepoRef, id string) (string, error) {
	resp, err := a.c.getText(ctx, a.prPath(repo, id, "diff"), nil)
	if err != nil {
		return "", err
	}
	return string(resp.body), nil
}

func (a *pullRequestAPI) DiffStat(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.FileChange, *entity.Page, error) {
	var page bbPage[bbDiffStat]
	if err := a.c.getJSON(ctx, a.prPath(repo, id, "diffstat"), pageQuery(nil, pg.Size, pg.Cursor), &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.FileChange, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toFileChange(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *pullRequestAPI) Commits(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	var page bbPage[bbCommit]
	if err := a.c.getJSON(ctx, a.prPath(repo, id, "commits"), pageQuery(nil, pg.Size, pg.Cursor), &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Commit, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toCommit(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *pullRequestAPI) Activity(ctx context.Context, repo entity.RepoRef, id string, pg entity.PageRequest) ([]*entity.Activity, *entity.Page, error) {
	var page bbPage[bbActivity]
	if err := a.c.getJSON(ctx, a.prPath(repo, id, "activity"), pageQuery(nil, pg.Size, pg.Cursor), &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Activity, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toActivity(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}
