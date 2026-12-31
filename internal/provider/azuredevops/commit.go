package azuredevops

import (
	"context"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

type commitAPI struct {
	c *Client
	d *differ
}

// List lists commits from f.Revision (the default branch when empty). With f.Exclude it
// uses commitsbatch, whose itemVersion/compareVersion pair returns the commits of
// compareVersion that itemVersion lacks; the commits GET has no such filter.
func (a *commitAPI) List(ctx context.Context, repo entity.RepoRef, f entity.CommitFilter, pg entity.PageRequest) ([]*entity.Commit, *entity.Page, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, nil, err
	}
	var list adoList[adoCommit]
	var skip int
	if f.Exclude != "" {
		q := url.Values{}
		if skip, err = skipPage(q, "", pg); err != nil {
			return nil, nil, err
		}
		body := map[string]any{"itemVersion": descriptor(f.Exclude)}
		if f.Revision != "" {
			body["compareVersion"] = descriptor(f.Revision)
		} else {
			def, err := (&repositoryAPI{c: a.c}).defaultBranch(ctx, rr)
			if err != nil {
				return nil, nil, err
			}
			body["compareVersion"] = descriptor(def)
		}
		if _, err := a.c.call(ctx, request{method: http.MethodPost, url: a.c.repoURL(rr, "commitsbatch"), query: q, body: body, retry: true}, &list); err != nil {
			return nil, nil, err
		}
	} else {
		q := url.Values{}
		setVersion(q, prefixCriteriaItemVersion, f.Revision)
		if skip, err = skipPage(q, prefixCriteria, pg); err != nil {
			return nil, nil, err
		}
		if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "commits"), q, &list); err != nil {
			return nil, nil, err
		}
	}
	out := make([]*entity.Commit, 0, len(list.Value))
	for i := range list.Value {
		out = append(out, toCommit(&list.Value[i]))
	}
	return out, nextSkip(skip, len(list.Value), pg.Size), nil
}

func descriptor(ref string) map[string]string {
	v, t := version(ref)
	return map[string]string{"version": v, "versionType": t}
}

func (a *commitAPI) get(ctx context.Context, rr repoRef, hash string) (*adoCommit, error) {
	var c adoCommit
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "commits", esc(hash)), nil, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func (a *commitAPI) Get(ctx context.Context, repo entity.RepoRef, hash string) (*entity.Commit, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	c, err := a.get(ctx, rr, hash)
	if err != nil {
		return nil, err
	}
	return toCommit(c), nil
}

// Diff renders a..b as the changes on a since it diverged from b, and one commit against
// its first parent.
func (a *commitAPI) Diff(ctx context.Context, repo entity.RepoRef, spec string) (string, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return "", err
	}
	if from, to, ok := strings.Cut(spec, ".."); ok {
		return a.d.diff(ctx, rr, versionPair{base: to, target: from, common: true})
	}
	c, err := a.get(ctx, rr, spec)
	if err != nil {
		return "", err
	}
	if len(c.Parents) == 0 {
		return "", provider.ErrNotSupported("the first commit of a repository has no parent to diff against on Azure DevOps; read its files with get_file")
	}
	return a.d.diff(ctx, rr, versionPair{base: c.Parents[0], target: c.CommitID})
}

// Create commits file contents with one push. The push names the commit it expects the
// branch to be at, so a concurrent push makes this fail instead of being overwritten.
func (a *commitAPI) Create(ctx context.Context, repo entity.RepoRef, in entity.NewCommit) (*entity.Commit, error) {
	rr, err := a.c.repo(repo)
	if err != nil {
		return nil, err
	}
	head, exists, err := (&branchAPI{c: a.c}).head(ctx, rr, in.Branch)
	if err != nil {
		return nil, err
	}

	commit := map[string]any{"comment": in.Message}
	var base, old string
	switch {
	case exists && len(in.Parents) > 0:
		base, old = in.Parents[0], in.Parents[0]
	case exists:
		base, old = head.ObjectID, head.ObjectID
	case len(in.Parents) > 0:
		base, old = in.Parents[0], zeroID
		commit["parents"] = []string{base}
	default:
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("branch "+in.Branch+" does not exist; pass parent to create it"))
	}
	if in.Author != "" {
		addr, err := mail.ParseAddress(in.Author)
		if err != nil {
			return nil, errorx.E(err, errorx.CodeInvalid, errorx.Message("author must be Name <email>"))
		}
		commit["author"] = map[string]any{"name": addr.Name, "email": addr.Address, "date": time.Now().UTC().Format(time.RFC3339)}
	}

	changes := make([]map[string]any, 0, len(in.Files)+len(in.Deletes))
	for _, f := range in.Files {
		kind := changeEdit
		found, err := a.exists(ctx, rr, base, f.Path)
		if err != nil {
			return nil, err
		}
		if !found {
			kind = changeAdd
		}
		changes = append(changes, map[string]any{
			"changeType": kind,
			"item":       map[string]string{"path": itemPath(f.Path)},
			"newContent": map[string]string{"content": f.Content, "contentType": contentRawText},
		})
	}
	for _, p := range in.Deletes {
		changes = append(changes, map[string]any{"changeType": changeDelete, "item": map[string]string{"path": itemPath(p)}})
	}
	commit["changes"] = changes

	body := map[string]any{
		"refUpdates": []adoRefUpdate{{Name: branchRef(in.Branch), OldObjectID: old}},
		"commits":    []map[string]any{commit},
	}
	var push adoPush
	if _, err := a.c.sendJSON(ctx, http.MethodPost, a.c.repoURL(rr, "pushes"), nil, body, &push); err != nil {
		return nil, err
	}
	if len(push.Commits) == 0 || push.Commits[0].CommitID == "" {
		return nil, errorx.E(errorx.CodeGateway, errorx.Message("Azure DevOps accepted the push but returned no commit"))
	}
	return a.Get(ctx, repo, push.Commits[0].CommitID)
}

// exists reports whether path is a file at commit; a push must say add or edit.
func (a *commitAPI) exists(ctx context.Context, rr repoRef, commit, path string) (bool, error) {
	q := url.Values{"path": {itemPath(path)}, "$format": {formatJSON}}
	setVersion(q, prefixVersionDescriptor, commit)
	var it adoItem
	if _, err := a.c.getJSON(ctx, a.c.repoURL(rr, "items"), q, &it); err != nil {
		if errorx.Is(err, errorx.CodeNotFound) {
			return false, nil
		}
		return false, err
	}
	if it.GitObjectType == objectTree || it.IsFolder {
		return false, errorx.E(errorx.CodeInvalid, errorx.Message(path+" is a directory"))
	}
	return true, nil
}
