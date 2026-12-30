package azuredevops

import (
	"bytes"
	"context"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"agnostic-git-mcp/internal/entity"
	"agnostic-git-mcp/pkg/unidiff"
)

// Azure DevOps reports which files changed between two commits but not the patch, so diffs
// are built here from the two blob versions of each file.
const (
	diffPageSize    = 1000
	maxDiffFiles    = 1000
	maxDiffBlob     = 1 << 20 // larger files are listed but not diffed
	blobCacheBytes  = 32 << 20
	blobConcurrency = 4
)

// versionPair is a comparison: changes on target since base. common compares target with
// the merge base of the two, as a pull request does.
type versionPair struct {
	base, target string
	common       bool
}

type differ struct {
	c     *Client
	blobs *blobCache
}

// fileChange is one changed file with the blob ids on each side ("" when absent).
type fileChange struct {
	entity.FileChange
	oldID, newID string
}

// changes lists the files that differ, following pages up to maxDiffFiles.
func (d *differ) changes(ctx context.Context, rr repoRef, v versionPair) ([]fileChange, error) {
	var out []fileChange
	for skip := 0; skip < maxDiffFiles; skip += diffPageSize {
		q := url.Values{"$top": {itoa(diffPageSize)}, "$skip": {itoa(skip)}}
		bv, bt := version(v.base)
		tv, tt := version(v.target)
		q.Set("baseVersion", bv)
		q.Set("baseVersionType", bt)
		q.Set("targetVersion", tv)
		q.Set("targetVersionType", tt)
		if v.common {
			q.Set("diffCommonCommit", "true")
		}
		var res adoCommitDiffs
		if _, err := d.c.getJSON(ctx, d.c.repoURL(rr, "diffs", "commits"), q, &res); err != nil {
			return nil, err
		}
		for i := range res.Changes {
			if fc, ok := toFileChange(&res.Changes[i]); ok {
				out = append(out, fc)
			}
		}
		if res.AllChangesIncluded || len(res.Changes) < diffPageSize {
			break
		}
	}
	return out, nil
}

// toFileChange maps one change; folders are skipped. changeType is a comma list such as
// "edit" or "rename, edit".
func toFileChange(ch *adoChange) (fileChange, bool) {
	it := ch.Item
	if it.IsFolder || it.GitObjectType == "tree" {
		return fileChange{}, false
	}
	types := strings.ToLower(ch.ChangeType)
	fc := fileChange{FileChange: entity.FileChange{Path: strings.TrimPrefix(it.Path, "/")}}
	from := cmpOr(ch.SourceServerItem, ch.OriginalPath)
	switch {
	case strings.Contains(types, "delete"):
		fc.Status = entity.ChangeRemoved
		fc.oldID = cmpOr(it.OriginalObjectID, it.ObjectID)
	case strings.Contains(types, "add"):
		fc.Status = entity.ChangeAdded
		fc.newID = it.ObjectID
	case strings.Contains(types, "rename") && from != "":
		fc.Status = entity.ChangeRenamed
		fc.OldPath = strings.TrimPrefix(from, "/")
		fc.oldID, fc.newID = cmpOr(it.OriginalObjectID, it.ObjectID), it.ObjectID
	default:
		fc.Status = entity.ChangeModified
		fc.oldID, fc.newID = it.OriginalObjectID, it.ObjectID
	}
	return fc, true
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// fileDiff is one rendered file.
type fileDiff struct {
	added, removed int
	text           string
}

// render diffs every change, fetching blobs concurrently. withText false only counts lines.
func (d *differ) render(ctx context.Context, rr repoRef, changes []fileChange, withText bool) ([]fileDiff, error) {
	out := make([]fileDiff, len(changes))
	errs := make([]error, len(changes))
	sem := make(chan struct{}, blobConcurrency)
	var wg sync.WaitGroup
	for i := range changes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			out[i], errs[i] = d.file(ctx, rr, &changes[i], withText)
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (d *differ) file(ctx context.Context, rr repoRef, fc *fileChange, withText bool) (fileDiff, error) {
	oldPath, newPath := fc.Path, fc.Path
	if fc.OldPath != "" {
		oldPath = fc.OldPath
	}
	var head strings.Builder
	head.WriteString("diff --git a/" + oldPath + " b/" + newPath + "\n")
	// git apply needs the mode lines to see a create or delete. Azure DevOps does not
	// report modes without a tree call per directory, so regular-file mode is assumed.
	switch fc.Status {
	case entity.ChangeAdded:
		head.WriteString("new file mode 100644\n")
	case entity.ChangeRemoved:
		head.WriteString("deleted file mode 100644\n")
	case entity.ChangeRenamed:
		head.WriteString("rename from " + oldPath + "\nrename to " + newPath + "\n")
	}

	oldB, oldBig, err := d.blob(ctx, rr, fc.oldID)
	if err != nil {
		return fileDiff{}, err
	}
	newB, newBig, err := d.blob(ctx, rr, fc.newID)
	if err != nil {
		return fileDiff{}, err
	}
	if oldBig || newBig {
		head.WriteString("File too large to diff here; read it with get_file\n")
		return fileDiff{text: head.String()}, nil
	}
	if binary(oldB) || binary(newB) {
		head.WriteString("Binary files a/" + oldPath + " and b/" + newPath + " differ\n")
		return fileDiff{text: head.String()}, nil
	}

	res := unidiff.Diff(string(oldB), string(newB), unidiff.DefaultContext)
	fd := fileDiff{added: res.Added, removed: res.Removed}
	if !withText {
		return fd, nil
	}
	if res.Hunks != "" {
		from, to := "a/"+oldPath, "b/"+newPath
		if fc.Status == entity.ChangeAdded {
			from = "/dev/null"
		}
		if fc.Status == entity.ChangeRemoved {
			to = "/dev/null"
		}
		head.WriteString("--- " + from + "\n+++ " + to + "\n" + res.Hunks)
	}
	fd.text = head.String()
	return fd, nil
}

// blob reads a blob by id; "" is an empty side. big reports a blob past maxDiffBlob, whose
// bytes are not kept.
func (d *differ) blob(ctx context.Context, rr repoRef, id string) (b []byte, big bool, err error) {
	if id == "" {
		return nil, false, nil
	}
	id = strings.ToLower(id)
	if b, ok := d.blobs.get(id); ok {
		return b, b == nil, nil
	}
	resp, err := d.c.call(ctx, request{
		method: "GET",
		url:    d.c.repoURL(rr, "blobs", esc(id)),
		query:  url.Values{"$format": {"octetstream"}},
		raw:    true,
	}, nil)
	if err != nil {
		return nil, false, err
	}
	if len(resp.body) > maxDiffBlob {
		d.blobs.put(id, nil)
		return nil, true, nil
	}
	d.blobs.put(id, resp.body)
	return resp.body, false, nil
}

func binary(b []byte) bool {
	head := b
	if len(head) > 8000 {
		head = head[:8000]
	}
	return bytes.IndexByte(head, 0) >= 0 || !utf8.Valid(head)
}

// diff renders the full unified diff of a comparison.
func (d *differ) diff(ctx context.Context, rr repoRef, v versionPair) (string, error) {
	changes, err := d.changes(ctx, rr, v)
	if err != nil {
		return "", err
	}
	files, err := d.render(ctx, rr, changes, true)
	if err != nil {
		return "", err
	}
	var sb strings.Builder
	for _, f := range files {
		sb.WriteString(f.text)
	}
	if len(changes) >= maxDiffFiles {
		sb.WriteString("# diff stopped after " + strconv.Itoa(maxDiffFiles) + " files\n")
	}
	return sb.String(), nil
}

// diffStat lists changed files with line counts, one page at a time so only that page's
// blobs are read.
func (d *differ) diffStat(ctx context.Context, rr repoRef, v versionPair, pg entity.PageRequest) ([]*entity.FileChange, *entity.Page, error) {
	changes, err := d.changes(ctx, rr, v)
	if err != nil {
		return nil, nil, err
	}
	page, next, err := pageOf(changes, pg)
	if err != nil {
		return nil, nil, err
	}
	files, err := d.render(ctx, rr, page, false)
	if err != nil {
		return nil, nil, err
	}
	out := make([]*entity.FileChange, len(page))
	for i := range page {
		fc := page[i].FileChange
		fc.LinesAdded, fc.LinesRemoved = files[i].added, files[i].removed
		out[i] = &fc
	}
	return out, next, nil
}

// blobCache keeps recently read blobs. Blob ids name their content, so entries never go
// stale; the cache is dropped whole when it passes its size, which is simple and enough
// for the repeated reads of one review. A nil entry marks a blob too large to keep.
type blobCache struct {
	mu    sync.Mutex
	max   int
	size  int
	items map[string][]byte
}

func newBlobCache(max int) *blobCache { return &blobCache{max: max, items: map[string][]byte{}} }

func (c *blobCache) get(id string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, ok := c.items[id]
	return b, ok
}

func (c *blobCache) put(id string, b []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.size+len(b) > c.max {
		c.items, c.size = map[string][]byte{}, 0
	}
	c.items[id] = b
	c.size += len(b)
}
