package bitbucket

import (
	"bytes"
	"context"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

type contentAPI struct {
	c        *Client
	repos    *repositoryAPI
	branches *branchAPI
}

func (a *contentAPI) srcPath(repo entity.RepoRef, hash, p string) string {
	sp := repoPath(repo.Owner, repo.Name, "src", esc(hash))
	if ep := escPath(p); ep != "" {
		sp += "/" + ep
	}
	return sp
}

// GetFile reads metadata first (to reject directories and report size), then the raw bytes.
func (a *contentAPI) GetFile(ctx context.Context, repo entity.RepoRef, ref, p string) (*entity.File, error) {
	hash, err := resolveRef(ctx, a.repos, a.branches, repo, ref)
	if err != nil {
		return nil, err
	}
	var meta bbTreeEntry
	if err := a.c.getJSON(ctx, a.srcPath(repo, hash, p), map[string][]string{"format": {bbFormatMeta}}, &meta); err != nil {
		return nil, err
	}
	if meta.Type == bbEntryDirectory {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message(p+" is a directory; use list_directory"))
	}
	resp, err := a.c.getText(ctx, a.srcPath(repo, hash, p), nil)
	if err != nil {
		return nil, err
	}
	f := &entity.File{Path: strings.Trim(p, "/"), Ref: hash, Size: int64(len(resp.body))}
	if meta.Size > 0 {
		f.Size = meta.Size
	}
	if isBinary(resp.body) {
		f.Binary = true
		return f, nil
	}
	f.Content = string(resp.body)
	return f, nil
}

func isBinary(b []byte) bool {
	head := b
	if len(head) > binarySniffBytes {
		head = head[:binarySniffBytes]
	}
	return bytes.IndexByte(head, 0) >= 0 || !utf8.Valid(head)
}

func (a *contentAPI) ListDirectory(ctx context.Context, repo entity.RepoRef, ref, p string, depth int, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	hash, err := resolveRef(ctx, a.repos, a.branches, repo, ref)
	if err != nil {
		return nil, nil, err
	}
	q := pageQuery(nil, pg.Size, pg.Cursor)
	if depth > 1 {
		q.Set("max_depth", strconv.Itoa(depth))
	}
	var page bbPage[bbTreeEntry]
	if err := a.c.getJSON(ctx, a.srcPath(repo, hash, p)+"/", q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.TreeEntry, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toTreeEntry(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

// FindFiles lists the tree recursively with a BBQL path filter. Results are filtered again
// here, so a host that ignores q still returns only matching paths.
func (a *contentAPI) FindFiles(ctx context.Context, repo entity.RepoRef, ref, pattern string, pg entity.PageRequest) ([]*entity.TreeEntry, *entity.Page, error) {
	hash, err := resolveRef(ctx, a.repos, a.branches, repo, ref)
	if err != nil {
		return nil, nil, err
	}
	q := pageQuery(nil, pg.Size, pg.Cursor)
	q.Set("max_depth", strconv.Itoa(findFilesDepth))
	q.Set("q", "path ~ "+bbql(pattern)+` AND type = `+bbql(bbEntryFile))
	var page bbPage[bbTreeEntry]
	if err := a.c.getJSON(ctx, a.srcPath(repo, hash, "")+"/", q, &page); err != nil {
		return nil, nil, err
	}
	needle := strings.ToLower(pattern)
	out := make([]*entity.TreeEntry, 0, len(page.Values))
	for i := range page.Values {
		e := &page.Values[i]
		if e.Type == bbEntryFile && strings.Contains(strings.ToLower(e.Path), needle) {
			out = append(out, toTreeEntry(e))
		}
	}
	return out, pageOf(&page), nil
}

func (a *contentAPI) FileHistory(ctx context.Context, repo entity.RepoRef, ref, p string, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	hash, err := resolveRef(ctx, a.repos, a.branches, repo, ref)
	if err != nil {
		return nil, nil, err
	}
	q := pageQuery(nil, pg.Size, pg.Cursor)
	q.Set("fields", "next,size,values.path,values.commit.hash,values.commit.date,values.commit.message,values.commit.author.raw,values.commit.links.html")
	var page bbPage[bbTreeEntry]
	fp := repoPath(repo.Owner, repo.Name, "filehistory", esc(hash), escPath(p))
	if err := a.c.getJSON(ctx, fp, q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Commit, 0, len(page.Values))
	for i := range page.Values {
		if c := page.Values[i].Commit; c != nil {
			out = append(out, toCommit(c))
		}
	}
	return out, pageOf(&page), nil
}

func (a *contentAPI) SearchCode(ctx context.Context, owner, query string, pg entity.PageRequest) ([]*entity.SearchHit, *entity.Page, error) {
	q := pageQuery(nil, pg.Size, pg.Cursor)
	q.Set("search_query", query)
	var page bbPage[bbSearchHit]
	if err := a.c.getJSON(ctx, "/workspaces/"+esc(owner)+"/search/code", q, &page); err != nil {
		if errorx.Is(err, errorx.CodeNotFound) {
			return nil, nil, errorx.E(err, errorx.CodeNotFound,
				errorx.Message("code search unavailable: workspace not found or code search is not enabled for it"))
		}
		return nil, nil, err
	}
	out := make([]*entity.SearchHit, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toSearchHit(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}
