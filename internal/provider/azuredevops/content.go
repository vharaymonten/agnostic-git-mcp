package azuredevops

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

type contentAPI struct{ c *Client }

func (a *contentAPI) item(ctx context.Context, rr repoRef, ref, p string) (*adoItem, error) {
	q := url.Values{"path": {itemPath(p)}, "$format": {formatJSON}}
	setVersion(q, prefixVersionDescriptor, ref)
	var it adoItem
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "items"), q, &it); err != nil {
		return nil, err
	}
	return &it, nil
}

// GetFile reads the item's metadata (to reject directories and learn the commit), then
// the blob bytes.
func (a *contentAPI) GetFile(ctx context.Context, repo entity.RepoRef, ref, p string) (*entity.File, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	it, err := a.item(ctx, rr, ref, p)
	if err != nil {
		return nil, err
	}
	if it.IsFolder || it.GitObjectType == objectTree {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message(p+" is a directory; use list_directory"))
	}
	resp, err := a.c.call(ctx, request{
		method: http.MethodGet,
		url:    a.c.repoURL(rr, "blobs", esc(it.ObjectID)),
		query:  url.Values{"$format": {formatOctetStream}},
		raw:    true,
	}, nil)
	if err != nil {
		return nil, err
	}
	f := &entity.File{Path: strings.Trim(p, "/"), Ref: it.CommitID, Size: int64(len(resp.body))}
	if binary(resp.body) {
		f.Binary = true
		return f, nil
	}
	f.Content = string(resp.body)
	return f, nil
}

// tree lists items under p, one level or recursively. Azure DevOps returns the whole
// listing in one response, with the scope item itself first.
func (a *contentAPI) tree(ctx context.Context, rr repoRef, ref, p string, full bool) ([]adoItem, error) {
	level := recursionOneLevel
	if full {
		level = recursionFull
	}
	q := url.Values{"scopePath": {itemPath(p)}, "recursionLevel": {level}}
	setVersion(q, prefixVersionDescriptor, ref)
	var list adoList[adoItem]
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "items"), q, &list); err != nil {
		return nil, err
	}
	scope := itemPath(p)
	out := list.Value[:0]
	for _, it := range list.Value {
		if it.Path != scope {
			out = append(out, it)
		}
	}
	return out, nil
}

func (a *contentAPI) ListDirectory(ctx context.Context, repo entity.RepoRef, ref, p string, depth int, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	items, err := a.tree(ctx, rr, ref, p, depth > 1)
	if err != nil {
		return nil, nil, err
	}
	base := strings.Count(itemPath(p), "/")
	if itemPath(p) == "/" {
		base = 0
	}
	out := make([]*entity.TreeEntry, 0, len(items))
	for i := range items {
		if strings.Count(items[i].Path, "/")-base <= depth {
			out = append(out, toTreeEntry(&items[i]))
		}
	}
	return pageOf(out, pg)
}

// FindFiles lists the tree recursively and keeps files whose path contains pattern.
func (a *contentAPI) FindFiles(ctx context.Context, repo entity.RepoRef, ref, pattern string, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	items, err := a.tree(ctx, rr, ref, "", true)
	if err != nil {
		return nil, nil, err
	}
	needle := strings.ToLower(pattern)
	var out []*entity.TreeEntry
	for i := range items {
		e := toTreeEntry(&items[i])
		if e.Type == entity.EntryFile && strings.Contains(strings.ToLower(e.Path), needle) {
			out = append(out, e)
		}
	}
	return pageOf(out, pg)
}

func (a *contentAPI) FileHistory(ctx context.Context, repo entity.RepoRef, ref, p string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	q := url.Values{"searchCriteria.itemPath": {itemPath(p)}}
	setVersion(q, prefixCriteriaItemVersion, ref)
	skip, err := skipPage(q, prefixCriteria, pg)
	if err != nil {
		return nil, nil, err
	}
	var list adoList[adoCommit]
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "commits"), q, &list); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Commit, 0, len(list.Value))
	for i := range list.Value {
		out = append(out, toCommit(&list.Value[i]))
	}
	return out, nextSkip(skip, len(list.Value), pg.Size), nil
}

// SearchCode uses Azure DevOps Code Search, an organization extension with its own host.
// owner is an organization or organization/project; query takes Code Search filters such
// as repo:, path:, ext: and file:.
func (a *contentAPI) SearchCode(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.SearchHit, *entity.Page, error) {
	org, project, err := a.c.owner(owner)
	if err != nil {
		return nil, nil, err
	}
	skip, err := offset(pg.Cursor)
	if err != nil {
		return nil, nil, err
	}
	u := strings.TrimRight(a.c.cfg.SearchURL, "/") + "/" + esc(org)
	if project != "" {
		u += "/" + esc(project)
	}
	u += "/_apis/search/codesearchresults"
	body := map[string]any{"searchText": query, "$skip": skip, "$top": pg.Size, "includeFacets": false}
	var res adoSearchResults
	if _, err := a.c.call(ctx, request{method: http.MethodPost, url: u, body: body, retry: true}, &res); err != nil {
		if errorx.Is(err, errorx.CodeNotFound) {
			return nil, nil, errorx.E(err, errorx.CodeNotFound,
				errorx.Message("code search unavailable: install the Code Search extension in organization "+org+", or use mode path"))
		}
		return nil, nil, err
	}
	if len(res.Results) == 0 && res.InfoCode != 0 {
		return nil, nil, errorx.E(errorx.CodeGateway, errorx.Message(searchInfo(res.InfoCode)))
	}
	out := make([]*entity.SearchHit, 0, len(res.Results))
	for i := range res.Results {
		out = append(out, toSearchHit(org, &res.Results[i]))
	}
	page := &entity.Page{Total: res.Count}
	if skip+len(res.Results) < res.Count {
		page.Next = strconv.Itoa(skip + len(res.Results))
	}
	return out, page, nil
}

// searchInfo explains Code Search's infoCode, which it sets instead of an error status
// when it cannot answer yet.
func searchInfo(code int) string {
	switch code {
	case searchReindexing, searchIndexingNotStarted, searchOnboarding, searchTopTrimmed:
		return "code search is still indexing this organization (infoCode " + strconv.Itoa(code) + "); try again later, or use mode path"
	default:
		return "code search could not run this query (infoCode " + strconv.Itoa(code) + "); simplify it, or use mode path"
	}
}
