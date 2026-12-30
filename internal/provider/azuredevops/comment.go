package azuredevops

import (
	"context"
	"net/http"
	"slices"
	"strconv"

	"agnostic-git-mcp/internal/entity"
	"agnostic-git-mcp/pkg/errorx"
)

// Azure DevOps keeps pull request comments in threads: a thread has a file anchor and a
// status (active, fixed, ...), and its comments reply to each other by id. Comment ids are
// packed with the thread id (see commentID), so tools keep one number per comment.
type commentAPI struct{ c *Client }

const (
	threadActive    = "active"
	threadFixed     = "fixed"
	commentTypeText = 1
)

func (a *commentAPI) threadsURL(rr repoRef, prID string, parts ...string) string {
	return a.c.repoURL(rr, append([]string{"pullrequests", esc(prID), "threads"}, parts...)...)
}

func (a *commentAPI) threads(ctx context.Context, rr repoRef, prID string) ([]adoThread, error) {
	var list adoList[adoThread]
	if _, err := a.c.getJSON(ctx, a.threadsURL(rr, prID), nil, &list); err != nil {
		return nil, err
	}
	slices.SortStableFunc(list.Value, func(x, y adoThread) int { return x.PublishedDate.Compare(y.PublishedDate.Time) })
	return list.Value, nil
}

func (a *commentAPI) thread(ctx context.Context, rr repoRef, prID string, id int) (*adoThread, error) {
	var t adoThread
	if _, err := a.c.getJSON(ctx, a.threadsURL(rr, prID, strconv.Itoa(id)), nil, &t); err != nil {
		return nil, err
	}
	return &t, nil
}

// List flattens every thread's comments, oldest thread first. System comments (status
// changes, votes, pushes) are left to list_pull_request_activity.
func (a *commentAPI) List(ctx context.Context, repo entity.RepoRef, prID string, pg entity.PageRequest) ([]*entity.Comment, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	threads, err := a.threads(ctx, rr, prID)
	if err != nil {
		return nil, nil, err
	}
	var out []*entity.Comment
	for i := range threads {
		t := &threads[i]
		for j := range t.Comments {
			if cm := &t.Comments[j]; !isSystem(cm) {
				out = append(out, a.c.toComment(rr, prID, t, cm))
			}
		}
	}
	return pageOf(out, pg)
}

func (a *commentAPI) Get(ctx context.Context, repo entity.RepoRef, prID, commentID string) (*entity.Comment, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	tid, cid, err := splitCommentID(commentID)
	if err != nil {
		return nil, err
	}
	t, err := a.thread(ctx, rr, prID, tid)
	if err != nil {
		return nil, err
	}
	for j := range t.Comments {
		if t.Comments[j].ID == cid {
			return a.c.toComment(rr, prID, t, &t.Comments[j]), nil
		}
	}
	return nil, errorx.E(errorx.CodeNotFound, errorx.Message("comment "+commentID+" not found"))
}

// Create starts a thread (general, file or line comment) or replies in one.
func (a *commentAPI) Create(ctx context.Context, repo entity.RepoRef, prID string, in entity.NewComment) (*entity.Comment, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	if in.ParentID != "" {
		tid, cid, err := splitCommentID(in.ParentID)
		if err != nil {
			return nil, err
		}
		body := map[string]any{"parentCommentId": cid, "content": in.Body, "commentType": commentTypeText}
		var cm adoComment
		if _, err := a.c.sendJSON(ctx, http.MethodPost, a.threadsURL(rr, prID, strconv.Itoa(tid), "comments"), nil, body, &cm); err != nil {
			return nil, err
		}
		t, err := a.thread(ctx, rr, prID, tid)
		if err != nil {
			return nil, err
		}
		return a.c.toComment(rr, prID, t, &cm), nil
	}

	body := map[string]any{
		"comments": []map[string]any{{"parentCommentId": 0, "content": in.Body, "commentType": commentTypeText}},
		"status":   threadActive,
	}
	if tc := toThreadContext(in.Anchor); tc != nil {
		body["threadContext"] = tc
	}
	var t adoThread
	if _, err := a.c.sendJSON(ctx, http.MethodPost, a.threadsURL(rr, prID), nil, body, &t); err != nil {
		return nil, err
	}
	if len(t.Comments) == 0 {
		return nil, errorx.E(errorx.CodeGateway, errorx.Message("Azure DevOps created the thread but returned no comment"))
	}
	return a.c.toComment(rr, prID, &t, &t.Comments[0]), nil
}

func (a *commentAPI) Update(ctx context.Context, repo entity.RepoRef, prID, commentID, body string) (*entity.Comment, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	tid, cid, err := splitCommentID(commentID)
	if err != nil {
		return nil, err
	}
	u := a.threadsURL(rr, prID, strconv.Itoa(tid), "comments", strconv.Itoa(cid))
	var cm adoComment
	if _, err := a.c.sendJSON(ctx, http.MethodPatch, u, nil, map[string]string{"content": body}, &cm); err != nil {
		return nil, err
	}
	t, err := a.thread(ctx, rr, prID, tid)
	if err != nil {
		return nil, err
	}
	return a.c.toComment(rr, prID, t, &cm), nil
}

func (a *commentAPI) Delete(ctx context.Context, repo entity.RepoRef, prID, commentID string) error {
	rr, err := a.c.repo(repo)
	if err != nil {
		return err
	}
	tid, cid, err := splitCommentID(commentID)
	if err != nil {
		return err
	}
	_, err = a.c.sendJSON(ctx, http.MethodDelete, a.threadsURL(rr, prID, strconv.Itoa(tid), "comments", strconv.Itoa(cid)), nil, nil, nil)
	return err
}

// SetResolved sets the comment's thread to fixed, or back to active.
func (a *commentAPI) SetResolved(ctx context.Context, repo entity.RepoRef, prID, commentID string, resolved bool) error {
	rr, err := a.c.repo(repo)
	if err != nil {
		return err
	}
	tid, _, err := splitCommentID(commentID)
	if err != nil {
		return err
	}
	status := threadActive
	if resolved {
		status = threadFixed
	}
	_, err = a.c.sendJSON(ctx, http.MethodPatch, a.threadsURL(rr, prID, strconv.Itoa(tid)), nil, map[string]string{"status": status}, nil)
	return err
}
