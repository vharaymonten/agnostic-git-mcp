package service

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/mock"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"go.uber.org/mock/gomock"
)

var acme = entity.RepoRef{Owner: "acme", Name: "api"}

// mocks bundles a provider mock whose accessors return capability mocks.
type mocks struct {
	p        *mock.MockProviderItf
	repos    *mock.MockRepositoryProviderItf
	prs      *mock.MockPullRequestProviderItf
	comments *mock.MockCommentProviderItf
	commits  *mock.MockCommitProviderItf
	branches *mock.MockBranchProviderItf
	content  *mock.MockContentProviderItf
}

func newMocks(t *testing.T) *mocks {
	ctrl := gomock.NewController(t)
	m := &mocks{
		p:        mock.NewMockProviderItf(ctrl),
		repos:    mock.NewMockRepositoryProviderItf(ctrl),
		prs:      mock.NewMockPullRequestProviderItf(ctrl),
		comments: mock.NewMockCommentProviderItf(ctrl),
		commits:  mock.NewMockCommitProviderItf(ctrl),
		branches: mock.NewMockBranchProviderItf(ctrl),
		content:  mock.NewMockContentProviderItf(ctrl),
	}
	m.p.EXPECT().Name().Return("bitbucket").AnyTimes()
	m.p.EXPECT().Capabilities().Return(provider.Capabilities{
		AsyncMerge: true, CodeSearch: true,
		MergeStrategies: []string{entity.MergeCommit, entity.MergeSquash, entity.MergeFastForward},
	}).AnyTimes()
	m.p.EXPECT().Repositories().Return(m.repos).AnyTimes()
	m.p.EXPECT().PullRequests().Return(m.prs).AnyTimes()
	m.p.EXPECT().Comments().Return(m.comments).AnyTimes()
	m.p.EXPECT().Commits().Return(m.commits).AnyTimes()
	m.p.EXPECT().Branches().Return(m.branches).AnyTimes()
	m.p.EXPECT().Content().Return(m.content).AnyTimes()
	return m
}

var testPager = pager{def: 25, max: 100}

func TestPager(t *testing.T) {
	assert.Equal(t, 25, testPager.page(entity.PageRequest{}).Size)
	assert.Equal(t, 100, testPager.page(entity.PageRequest{Size: 500}).Size)
	assert.Equal(t, 7, testPager.page(entity.PageRequest{Size: 7, Cursor: "x"}).Size)
}

func TestFilterDiff(t *testing.T) {
	diff := "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n+one\n" +
		"diff --git a/old.md b/new.md\nrename\n" +
		"diff --git a/a.go.bak b/a.go.bak\n+bak\n"
	assert.Equal(t, "diff --git a/a.go b/a.go\n--- a/a.go\n+++ b/a.go\n+one\n", filterDiff(diff, "a.go"))
	assert.Equal(t, "diff --git a/old.md b/new.md\nrename\n", filterDiff(diff, "old.md"))
	assert.Equal(t, "diff --git a/old.md b/new.md\nrename\n", filterDiff(diff, "/new.md"))
	assert.Equal(t, diff, filterDiff(diff, ""))
	assert.Empty(t, filterDiff(diff, "missing.go"))
}

func TestPolicy_Allows(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		repo     entity.RepoRef
		want     bool
	}{
		{name: "star", patterns: []string{"*"}, repo: acme, want: true},
		{name: "owner wildcard", patterns: []string{"acme/*"}, repo: acme, want: true},
		{name: "case insensitive", patterns: []string{"ACME/API"}, repo: acme, want: true},
		{name: "other owner", patterns: []string{"other/*"}, repo: acme, want: false},
		{name: "empty list denies", patterns: nil, repo: acme, want: false},
		{name: "nested owner", patterns: []string{"org/*/*"}, repo: entity.RepoRef{Owner: "org/web", Name: "api"}, want: true},
		{name: "star does not cross a slash", patterns: []string{"org/*"}, repo: entity.RepoRef{Owner: "org/web", Name: "api"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Policy{AllowRepos: tt.patterns}.allows(tt.repo))
		})
	}
}

func TestGuard_Modes(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		pol     Policy
		call    func(p provider.ProviderItf) error
		expect  func(m *mocks)
		wantErr string
	}{
		{
			name:    "read-only blocks writes",
			pol:     Policy{ReadOnly: true, AllowRepos: []string{"*"}},
			call:    func(p provider.ProviderItf) error { return p.PullRequests().Review(ctx, acme, "1", "approve") },
			wantErr: "read-only",
		},
		{
			name: "allow_comments lets a comment through read-only",
			pol:  Policy{ReadOnly: true, AllowComments: true, AllowRepos: []string{"*"}},
			call: func(p provider.ProviderItf) error {
				_, err := p.Comments().Create(ctx, acme, "1", entity.NewComment{Body: "hi"})
				return err
			},
			expect: func(m *mocks) {
				m.comments.EXPECT().Create(ctx, acme, "1", entity.NewComment{Body: "hi"}).Return(&entity.Comment{}, nil)
			},
		},
		{
			name: "read-only without allow_comments blocks comments",
			pol:  Policy{ReadOnly: true, AllowRepos: []string{"*"}},
			call: func(p provider.ProviderItf) error {
				_, err := p.Comments().Create(ctx, acme, "1", entity.NewComment{Body: "hi"})
				return err
			},
			wantErr: "AGM_ALLOW_COMMENTS",
		},
		{
			name:    "allow_comments keeps other writes blocked",
			pol:     Policy{ReadOnly: true, AllowComments: true, AllowRepos: []string{"*"}},
			call:    func(p provider.ProviderItf) error { return p.PullRequests().Review(ctx, acme, "1", "approve") },
			wantErr: "read-only",
		},
		{
			name:    "allow_comments does not allow deleting a comment",
			pol:     Policy{ReadOnly: true, AllowComments: true, AllowDestructive: true, AllowRepos: []string{"*"}},
			call:    func(p provider.ProviderItf) error { return p.Comments().Delete(ctx, acme, "1", "2") },
			wantErr: "read-only",
		},
		{
			name: "allow_comments still honours allow_repos",
			pol:  Policy{ReadOnly: true, AllowComments: true, AllowRepos: []string{"other/*"}},
			call: func(p provider.ProviderItf) error {
				return p.Comments().SetResolved(ctx, acme, "1", "2", true)
			},
			wantErr: "allow_repos",
		},
		{
			name:    "destructive needs opt-in",
			pol:     Policy{AllowRepos: []string{"*"}},
			call:    func(p provider.ProviderItf) error { return p.Branches().Delete(ctx, acme, "old") },
			wantErr: "AGM_ALLOW_DESTRUCTIVE",
		},
		{
			name:    "allowlist blocks reads",
			pol:     Policy{AllowRepos: []string{"other/*"}},
			call:    func(p provider.ProviderItf) error { _, err := p.PullRequests().Get(ctx, acme, "1"); return err },
			wantErr: "allow_repos",
		},
		{
			name: "write allowed passes through",
			pol:  Policy{AllowRepos: []string{"acme/*"}},
			call: func(p provider.ProviderItf) error { return p.PullRequests().Review(ctx, acme, "1", "approve") },
			expect: func(m *mocks) {
				m.prs.EXPECT().Review(ctx, acme, "1", "approve").Return(nil)
			},
		},
		{
			name: "destructive allowed passes through",
			pol:  Policy{AllowDestructive: true, AllowRepos: []string{"*"}},
			call: func(p provider.ProviderItf) error { return p.Branches().Delete(ctx, acme, "old") },
			expect: func(m *mocks) {
				m.branches.EXPECT().Delete(ctx, acme, "old").Return(nil)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMocks(t)
			if tt.expect != nil {
				tt.expect(m)
			}
			err := tt.call(Guard(m.p, tt.pol))
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, errorx.CodePermission, errorx.GetCode(err))
			assert.Contains(t, errorx.GetMessage(err), tt.wantErr)
		})
	}
}

func TestPolicy_AllowsOwner(t *testing.T) {
	tests := []struct {
		name     string
		patterns []string
		owner    string
		want     bool
	}{
		{name: "workspace", patterns: []string{"acme/*"}, owner: "acme", want: true},
		{name: "other workspace", patterns: []string{"acme/*"}, owner: "other", want: false},
		{name: "organization of a project pattern", patterns: []string{"org/web/*"}, owner: "org", want: true},
		{name: "project of a project pattern", patterns: []string{"org/*/*"}, owner: "org/web", want: true},
		{name: "other project", patterns: []string{"org/web/*"}, owner: "org/ops", want: false},
		{name: "a two-part pattern names a repo, not a project", patterns: []string{"org/web"}, owner: "org/web", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, Policy{AllowRepos: tt.patterns}.allowsOwner(tt.owner))
		})
	}
}

// TestGuard_ListFiltersByFullName covers an Azure DevOps organization listing, whose
// repositories sit in different projects under one owner.
func TestGuard_ListFiltersByFullName(t *testing.T) {
	m := newMocks(t)
	m.repos.EXPECT().List(gomock.Any(), "org", "", gomock.Any()).Return([]*entity.Repository{
		{FullName: "org/web/api", Name: "api"}, {FullName: "org/ops/api", Name: "api"},
	}, &entity.Page{}, nil)
	repos, _, err := Guard(m.p, Policy{AllowRepos: []string{"org/web/*"}}).Repositories().List(context.Background(), "org", "", entity.PageRequest{})
	require.NoError(t, err)
	require.Len(t, repos, 1)
	assert.Equal(t, "org/web/api", repos[0].FullName)
}

func TestGuard_SearchFiltersHits(t *testing.T) {
	m := newMocks(t)
	m.content.EXPECT().SearchCode(gomock.Any(), "acme", "q", gomock.Any()).Return([]*entity.SearchHit{
		{Repository: "acme/api"}, {Repository: "acme/secret"},
	}, &entity.Page{}, nil)
	hits, _, err := Guard(m.p, Policy{AllowRepos: []string{"acme/api"}}).Content().SearchCode(context.Background(), "acme", "q", entity.PageRequest{})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, "acme/api", hits[0].Repository)
}

func TestCommentService_Add(t *testing.T) {
	ctx := context.Background()
	stat := []*entity.FileChange{
		{Path: "src/api.go", Status: entity.ChangeModified},
		{Path: "src/new.go", Status: entity.ChangeAdded},
		{Path: "docs/new.md", OldPath: "docs/old.md", Status: entity.ChangeRenamed},
	}
	tests := []struct {
		name     string
		in       entity.NewComment
		posted   *entity.NewComment
		wantErr  string
		diffstat bool
	}{
		{name: "general", in: entity.NewComment{Body: "LGTM"}, posted: &entity.NewComment{Body: "LGTM"}},
		{name: "line defaults to new side", diffstat: true,
			in:     entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "/src/api.go", Line: 10}},
			posted: &entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "src/api.go", Line: 10, Side: entity.SideNew}}},
		{name: "old side on renamed file", diffstat: true,
			in:     entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "docs/old.md", Line: 3, Side: entity.SideOld}},
			posted: &entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "docs/old.md", Line: 3, Side: entity.SideOld}}},
		{name: "file not in diff", diffstat: true, in: entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "README.md", Line: 1}}, wantErr: "not changed"},
		{name: "old side of added file", diffstat: true, in: entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "src/new.go", Line: 1, Side: entity.SideOld}}, wantErr: "new file"},
		{name: "reply with anchor", in: entity.NewComment{Body: "x", ParentID: "1", Anchor: &entity.Anchor{Path: "a"}}, wantErr: "reply"},
		{name: "empty body", in: entity.NewComment{}, wantErr: "body is required"},
		{name: "bad side", in: entity.NewComment{Body: "x", Anchor: &entity.Anchor{Path: "a", Line: 1, Side: "left"}}, wantErr: "side"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMocks(t)
			if tt.diffstat {
				m.prs.EXPECT().DiffStat(ctx, acme, "42", gomock.Any()).Return(stat, &entity.Page{}, nil)
			}
			if tt.posted != nil {
				m.comments.EXPECT().Create(ctx, acme, "42", *tt.posted).Return(&entity.Comment{ID: "1"}, nil)
			}
			_, err := NewCommentService(m.p, testPager).Add(ctx, acme, "42", tt.in)
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.Equal(t, errorx.CodeInvalid, errorx.GetCode(err))
			assert.Contains(t, errorx.GetMessage(err), tt.wantErr)
		})
	}
}

func TestPullRequestService_Merge(t *testing.T) {
	ctx := context.Background()
	orig := sleepCtx
	sleepCtx = func(context.Context, time.Duration) error { return nil }
	t.Cleanup(func() { sleepCtx = orig })

	t.Run("polls until merged", func(t *testing.T) {
		m := newMocks(t)
		pending := &entity.MergeResult{Status: entity.MergeStatusPending, TaskID: "t1"}
		done := &entity.MergeResult{Status: entity.MergeStatusMerged, PullRequest: &entity.PullRequest{ID: "42"}}
		gomock.InOrder(
			m.prs.EXPECT().Merge(ctx, acme, "42", entity.MergeOptions{Strategy: entity.MergeSquash}).Return(pending, nil),
			m.prs.EXPECT().MergeStatus(ctx, acme, "42", "t1").Return(pending, nil),
			m.prs.EXPECT().MergeStatus(ctx, acme, "42", "t1").Return(done, nil),
		)
		got, err := NewPullRequestService(m.p, testPager, time.Minute).Merge(ctx, acme, "42", entity.MergeOptions{Strategy: entity.MergeSquash}, "")
		require.NoError(t, err)
		assert.Equal(t, done, got)
	})

	t.Run("task id only checks status", func(t *testing.T) {
		m := newMocks(t)
		m.prs.EXPECT().MergeStatus(ctx, acme, "42", "t1").Return(&entity.MergeResult{Status: entity.MergeStatusPending, TaskID: "t1"}, nil)
		got, err := NewPullRequestService(m.p, testPager, time.Minute).Merge(ctx, acme, "42", entity.MergeOptions{}, "t1")
		require.NoError(t, err)
		assert.Equal(t, entity.MergeStatusPending, got.Status)
	})

	t.Run("unknown strategy", func(t *testing.T) {
		m := newMocks(t)
		_, err := NewPullRequestService(m.p, testPager, time.Minute).Merge(ctx, acme, "42", entity.MergeOptions{Strategy: "octopus"}, "")
		assert.Equal(t, errorx.CodeInvalid, errorx.GetCode(err))
	})
}

func TestPullRequestService_Validation(t *testing.T) {
	ctx := context.Background()
	m := newMocks(t)
	s := NewPullRequestService(m.p, testPager, time.Minute)

	_, err := s.Create(ctx, acme, entity.NewPullRequest{SourceBranch: "a"})
	assert.Contains(t, errorx.GetMessage(err), "title is required")

	_, err = s.Create(ctx, acme, entity.NewPullRequest{Title: "t", SourceBranch: "a", DestinationBranch: "a"})
	assert.Contains(t, errorx.GetMessage(err), "same")

	_, err = s.Update(ctx, acme, "1", entity.PullRequestPatch{})
	assert.Contains(t, errorx.GetMessage(err), "nothing to update")

	_, _, err = s.List(ctx, acme, entity.PullRequestFilter{States: []string{"declined"}}, entity.PageRequest{})
	assert.Contains(t, errorx.GetMessage(err), "state must be")

	assert.Error(t, s.Review(ctx, acme, "1", "lgtm"))
}

func TestPullRequestService_DiffStatFollowsPages(t *testing.T) {
	ctx := context.Background()
	m := newMocks(t)
	gomock.InOrder(
		m.prs.EXPECT().DiffStat(ctx, acme, "42", entity.PageRequest{Size: 100}).
			Return([]*entity.FileChange{{Path: "a"}}, &entity.Page{Next: "2"}, nil),
		m.prs.EXPECT().DiffStat(ctx, acme, "42", entity.PageRequest{Size: 100, Cursor: "2"}).
			Return([]*entity.FileChange{{Path: "b"}}, &entity.Page{}, nil),
	)
	got, err := NewPullRequestService(m.p, testPager, 0).DiffStat(ctx, acme, "42")
	require.NoError(t, err)
	assert.Len(t, got, 2)
}

func TestBranchService(t *testing.T) {
	ctx := context.Background()

	t.Run("create from default branch", func(t *testing.T) {
		m := newMocks(t)
		m.repos.EXPECT().Get(ctx, acme).Return(&entity.Repository{DefaultBranch: "main"}, nil)
		m.branches.EXPECT().Get(ctx, acme, "main").Return(&entity.Branch{Name: "main", Target: entity.Commit{Hash: "abc1234"}}, nil)
		m.branches.EXPECT().Create(ctx, acme, "feature/x", "abc1234").Return(&entity.Branch{Name: "feature/x"}, nil)
		_, err := NewBranchService(m.p, testPager).Create(ctx, acme, "feature/x", "")
		assert.NoError(t, err)
	})

	t.Run("create from hash skips lookup", func(t *testing.T) {
		m := newMocks(t)
		m.branches.EXPECT().Create(ctx, acme, "x", "deadbeef").Return(&entity.Branch{Name: "x"}, nil)
		_, err := NewBranchService(m.p, testPager).Create(ctx, acme, "x", "deadbeef")
		assert.NoError(t, err)
	})

	t.Run("refuses to delete default", func(t *testing.T) {
		m := newMocks(t)
		m.repos.EXPECT().Get(ctx, acme).Return(&entity.Repository{DefaultBranch: "main"}, nil)
		err := NewBranchService(m.p, testPager).Delete(ctx, acme, "main")
		assert.Contains(t, errorx.GetMessage(err), "default branch")
	})
}

func TestCommitService_CreateValidation(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		in      entity.NewCommit
		wantErr string
	}{
		{name: "no branch", in: entity.NewCommit{Message: "m", Files: []entity.FileWrite{{Path: "a"}}}, wantErr: "branch"},
		{name: "no files", in: entity.NewCommit{Branch: "b", Message: "m"}, wantErr: "at least one file"},
		{name: "absolute path", in: entity.NewCommit{Branch: "b", Message: "m", Files: []entity.FileWrite{{Path: "/etc/x"}}}, wantErr: "invalid file path"},
		{name: "dot dot", in: entity.NewCommit{Branch: "b", Message: "m", Deletes: []string{"../x"}}, wantErr: "invalid file path"},
		{name: "duplicate", in: entity.NewCommit{Branch: "b", Message: "m", Files: []entity.FileWrite{{Path: "a"}}, Deletes: []string{"a"}}, wantErr: "twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newMocks(t)
			_, err := NewCommitService(m.p, testPager).Create(ctx, acme, tt.in)
			assert.Contains(t, errorx.GetMessage(err), tt.wantErr)
		})
	}
}

func TestContentService_SearchScopesToRepo(t *testing.T) {
	ctx := context.Background()
	m := newMocks(t)
	m.content.EXPECT().SearchCode(ctx, "acme", "Retry repo:api", entity.PageRequest{Size: 25}).Return(nil, &entity.Page{}, nil)
	_, _, err := NewContentService(m.p, testPager).SearchCode(ctx, "", &acme, "Retry", entity.PageRequest{})
	assert.NoError(t, err)
}
