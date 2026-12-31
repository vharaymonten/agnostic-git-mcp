package bitbucket

import (
	"context"
	"net/http"
	"strconv"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

type commentAPI struct{ c *Client }

func (a *commentAPI) path(repo entity.RepoRef, prID string, parts ...string) string {
	return repoPath(repo.Owner, repo.Name, append([]string{"pullrequests", esc(prID), "comments"}, parts...)...)
}

func (a *commentAPI) List(ctx context.Context, repo entity.RepoRef, prID string, pg entity.PageRequest) ([]*entity.Comment, *entity.Page, error) {
	q := pageQuery(nil, pg.Size, pg.Cursor)
	q.Set("sort", bbSortCreatedAsc)
	var page bbPage[bbComment]
	if err := a.c.getJSON(ctx, a.path(repo, prID), q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Comment, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toComment(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *commentAPI) Get(ctx context.Context, repo entity.RepoRef, prID, commentID string) (*entity.Comment, error) {
	var c bbComment
	if err := a.c.getJSON(ctx, a.path(repo, prID, esc(commentID)), nil, &c); err != nil {
		return nil, err
	}
	return toComment(&c), nil
}

// Create posts a general comment (no anchor), a file comment (anchor without line),
// a line comment (anchor with line; side old uses inline.from) or a reply (parent id).
func (a *commentAPI) Create(ctx context.Context, repo entity.RepoRef, prID string, in entity.NewComment) (*entity.Comment, error) {
	body := map[string]any{"content": bbContent{Raw: in.Body}}
	if inline := toInline(in.Anchor); inline != nil {
		body["inline"] = inline
	}
	if in.ParentID != "" {
		pid, err := strconv.Atoi(in.ParentID)
		if err != nil {
			return nil, errorx.E(err, errorx.CodeInvalid, errorx.Message("comment id must be a number on Bitbucket"))
		}
		body["parent"] = map[string]int{"id": pid}
	}
	var c bbComment
	if _, err := a.c.sendJSON(ctx, http.MethodPost, a.path(repo, prID), nil, body, &c); err != nil {
		return nil, err
	}
	return toComment(&c), nil
}

func (a *commentAPI) Update(ctx context.Context, repo entity.RepoRef, prID, commentID, body string) (*entity.Comment, error) {
	var c bbComment
	payload := map[string]any{"content": bbContent{Raw: body}}
	if _, err := a.c.sendJSON(ctx, http.MethodPut, a.path(repo, prID, esc(commentID)), nil, payload, &c); err != nil {
		return nil, err
	}
	return toComment(&c), nil
}

func (a *commentAPI) Delete(ctx context.Context, repo entity.RepoRef, prID, commentID string) error {
	_, err := a.c.sendJSON(ctx, http.MethodDelete, a.path(repo, prID, esc(commentID)), nil, nil, nil)
	return err
}

func (a *commentAPI) SetResolved(ctx context.Context, repo entity.RepoRef, prID, commentID string, resolved bool) error {
	method := http.MethodPost
	if !resolved {
		method = http.MethodDelete
	}
	_, err := a.c.sendJSON(ctx, method, a.path(repo, prID, esc(commentID), "resolve"), nil, nil, nil)
	return err
}
