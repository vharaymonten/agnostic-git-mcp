//go:build integration

package azuredevops

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
)

// TestIntegration_ReadOnly calls a live Azure DevOps organization. It only reads. Run with
//
//	AGM_ENV_FILE=$PWD/.env AZDO_IT_REPO=org/project/repo AZDO_IT_PR=42 \
//	  go test -tags integration -run Integration -v ./internal/provider/azuredevops/
//
// Credentials come from the environment or the .env file, as for the server.
func TestIntegration_ReadOnly(t *testing.T) {
	repoArg, prID := os.Getenv("AZDO_IT_REPO"), os.Getenv("AZDO_IT_PR")
	if repoArg == "" {
		t.Skip("set AZDO_IT_REPO=org/project/repo (and optionally AZDO_IT_PR)")
	}
	empty := t.TempDir() + "/config.yaml"
	require.NoError(t, os.WriteFile(empty, []byte("app: {}\n"), 0o600))
	cfg, err := configuration.Load(empty, "")
	require.NoError(t, err)
	az := cfg.Provider.AzureDevOps
	require.True(t, az.HasCredentials(), "no Azure DevOps credentials in the environment or .env")

	p := New(az, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	repo, err := entity.ParseRepoRef(repoArg, "")
	require.NoError(t, err)
	org, _, _ := strings.Cut(repo.Owner, "/")
	pg := entity.PageRequest{Size: 5}

	repos, _, err := p.Repositories().List(ctx, org, "", entity.PageRequest{Size: 100})
	require.NoError(t, err)
	t.Logf("organization %s: %d repositories, first %s", org, len(repos), repos[0].FullName)

	r, err := p.Repositories().Get(ctx, repo)
	require.NoError(t, err)
	t.Logf("repository %s default=%s url=%s", r.FullName, r.DefaultBranch, r.URL)
	assert.Equal(t, repoArg, r.FullName)

	branches, page, err := p.Branches().List(ctx, repo, "", pg)
	require.NoError(t, err)
	t.Logf("branches: %d, next=%q", len(branches), page.Next)
	b, err := p.Branches().Get(ctx, repo, r.DefaultBranch)
	require.NoError(t, err)
	t.Logf("default branch head %s %q", b.Target.Hash[:8], b.Target.Message)

	commits, page, err := p.Commits().List(ctx, repo, entity.CommitFilter{}, pg)
	require.NoError(t, err)
	t.Logf("commits: %d, next=%q", len(commits), page.Next)
	c, err := p.Commits().Get(ctx, repo, commits[0].Hash)
	require.NoError(t, err)
	t.Logf("commit %s parents=%v author=%s", c.Hash[:8], c.Parents, c.Author)
	if len(c.Parents) > 0 {
		d, err := p.Commits().Diff(ctx, repo, c.Hash)
		require.NoError(t, err)
		t.Logf("commit diff: %d bytes, starts %q", len(d), firstLine(d))
	}

	entries, _, err := p.Content().ListDirectory(ctx, repo, "", "", 1, entity.PageRequest{Size: 100})
	require.NoError(t, err)
	t.Logf("root entries: %d", len(entries))
	for _, e := range entries {
		if e.Type == entity.EntryFile {
			f, err := p.Content().GetFile(ctx, repo, "", e.Path)
			require.NoError(t, err)
			t.Logf("file %s: %d bytes at %s binary=%v", f.Path, f.Size, f.Ref[:8], f.Binary)
			hist, _, err := p.Content().FileHistory(ctx, repo, "", e.Path, pg)
			require.NoError(t, err)
			t.Logf("history of %s: %d commits", e.Path, len(hist))
			break
		}
	}
	found, _, err := p.Content().FindFiles(ctx, repo, "", ".go", pg)
	require.NoError(t, err)
	t.Logf("find .go: %d hits", len(found))

	prs, _, err := p.PullRequests().List(ctx, repo, entity.PullRequestFilter{States: []string{entity.PRStateOpen, entity.PRStateMerged}}, pg)
	require.NoError(t, err)
	t.Logf("pull requests (open+merged): %d", len(prs))

	if prID == "" {
		return
	}
	pr, err := p.PullRequests().Get(ctx, repo, prID)
	require.NoError(t, err)
	t.Logf("pr %s %q state=%s %s -> %s url=%s", pr.ID, pr.Title, pr.State, pr.Source.Branch, pr.Destination.Branch, pr.URL)

	stat, statPage, err := p.PullRequests().DiffStat(ctx, repo, prID, entity.PageRequest{Size: 10})
	require.NoError(t, err)
	for _, s := range stat[:min(3, len(stat))] {
		t.Logf("  %s %s +%d -%d", s.Status, s.Path, s.LinesAdded, s.LinesRemoved)
	}
	t.Logf("diffstat page: %d files, total %d", len(stat), statPage.Total)

	d, err := p.PullRequests().Diff(ctx, repo, prID)
	require.NoError(t, err)
	t.Logf("pr diff: %d bytes, files %d", len(d), strings.Count(d, "diff --git "))
	if out := os.Getenv("AZDO_IT_DIFF_OUT"); out != "" {
		require.NoError(t, os.WriteFile(out, []byte(d), 0o600))
	}

	prCommits, page, err := p.PullRequests().Commits(ctx, repo, prID, pg)
	require.NoError(t, err)
	t.Logf("pr commits: %d next=%q", len(prCommits), page.Next)

	acts, _, err := p.PullRequests().Activity(ctx, repo, prID, pg)
	require.NoError(t, err)
	for _, a := range acts {
		t.Logf("  activity %s by %s: %q", a.Type, a.Actor.DisplayName, a.Detail)
	}
	comments, _, err := p.Comments().List(ctx, repo, prID, pg)
	require.NoError(t, err)
	t.Logf("comments: %d", len(comments))

	if len(prCommits) > 0 {
		excl, _, err := p.Commits().List(ctx, repo, entity.CommitFilter{Revision: pr.Source.Commit, Exclude: pr.Destination.Commit}, entity.PageRequest{Size: 100})
		require.NoError(t, err)
		t.Logf("commits on source not on target: %d", len(excl))
	}

	me, err := p.prs.ids.me(ctx, org)
	require.NoError(t, err)
	t.Logf("authenticated identity id %s", me)

	hits, _, err := p.Content().SearchCode(ctx, org, "func main", pg)
	if err != nil {
		t.Logf("code search: %v", err)
	} else {
		t.Logf("code search hits: %d", len(hits))
	}
}

func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return l
}
