package bitbucket

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"path"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

type commitAPI struct{ c *Client }

func (a *commitAPI) List(ctx context.Context, repo entity.RepoRef, f entity.CommitFilter, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	p := repoPath(repo.Owner, repo.Name, "commits")
	if f.Revision != "" {
		p += "/" + esc(f.Revision)
	}
	q := pageQuery(nil, pg.Size, pg.Cursor)
	if f.Exclude != "" {
		q.Set("exclude", f.Exclude)
	}
	var page bbPage[bbCommit]
	if err := a.c.getJSON(ctx, p, q, &page); err != nil {
		return nil, nil, err
	}
	out := make([]*entity.Commit, 0, len(page.Values))
	for i := range page.Values {
		out = append(out, toCommit(&page.Values[i]))
	}
	return out, pageOf(&page), nil
}

func (a *commitAPI) Get(ctx context.Context, repo entity.RepoRef, hash string) (*entity.Commit, error) {
	var c bbCommit
	if err := a.c.getJSON(ctx, repoPath(repo.Owner, repo.Name, "commit", esc(hash)), nil, &c); err != nil {
		return nil, err
	}
	return toCommit(&c), nil
}

func (a *commitAPI) Diff(ctx context.Context, repo entity.RepoRef, spec string) (string, error) {
	resp, err := a.c.getText(ctx, repoPath(repo.Owner, repo.Name, "diff", esc(spec)), nil)
	if err != nil {
		return "", err
	}
	return string(resp.body), nil
}

// Create commits file contents through POST /src (multipart form). Each file is a form
// part named by its path; deletions go in repeated "files" fields. Bitbucket answers 201
// with the new commit in the Location header.
func (a *commitAPI) Create(ctx context.Context, repo entity.RepoRef, in entity.NewCommit) (*entity.Commit, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := [][2]string{{"message", in.Message}, {"branch", in.Branch}}
	if in.Author != "" {
		fields = append(fields, [2]string{"author", in.Author})
	}
	if len(in.Parents) > 0 {
		fields = append(fields, [2]string{"parents", strings.Join(in.Parents, ",")})
	}
	for _, d := range in.Deletes {
		fields = append(fields, [2]string{"files", d})
	}
	for _, f := range fields {
		if err := w.WriteField(f[0], f[1]); err != nil {
			return nil, errorx.E(err, errorx.CodeInternal)
		}
	}
	for _, f := range in.Files {
		part, err := w.CreateFormFile(f.Path, path.Base(f.Path))
		if err != nil {
			return nil, errorx.E(err, errorx.CodeInternal)
		}
		if _, err := part.Write([]byte(f.Content)); err != nil {
			return nil, errorx.E(err, errorx.CodeInternal)
		}
	}
	if err := w.Close(); err != nil {
		return nil, errorx.E(err, errorx.CodeInternal)
	}

	resp, err := a.c.call(ctx, request{
		method:      http.MethodPost,
		path:        repoPath(repo.Owner, repo.Name, "src"),
		rawBody:     buf.Bytes(),
		contentType: w.FormDataContentType(),
	}, nil)
	if err != nil {
		return nil, err
	}
	hash := path.Base(strings.TrimRight(resp.header.Get(constant.HeaderLocation), "/"))
	if !isHash(hash) {
		return nil, errorx.E(errorx.CodeGateway, errorx.Message("Bitbucket created the commit but did not return its hash"))
	}
	return a.Get(ctx, repo, hash)
}
