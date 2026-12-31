package bitbucket

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/zalando/go-keyring"
)

// recorded is one request the fake Bitbucket received.
type recorded struct {
	Method string
	Path   string
	Query  string
	Body   string
	Header http.Header
}

type fakeBB struct {
	t      *testing.T
	mu     sync.Mutex
	reqs   []recorded
	routes map[string]http.HandlerFunc // key: "METHOD /escaped/path"
}

func newFake(t *testing.T, routes map[string]http.HandlerFunc) (*Provider, *fakeBB) {
	t.Helper()
	f := &fakeBB{t: t, routes: routes}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, recorded{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.RawQuery, Body: string(b), Header: r.Header.Clone()})
		f.mu.Unlock()
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		key := r.Method + " " + r.URL.EscapedPath()
		h, ok := routes[key]
		if !ok {
			t.Logf("no route for %s", key)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"type":"error","error":{"message":"no route"}}`))
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)

	p := New(configuration.Bitbucket{
		BaseURL: srv.URL, AuthType: configuration.AuthAPIToken,
		Email: "dev@example.com", APIToken: "secret-token", Timeout: 5 * time.Second,
	}, srv.Client())
	p.prs.c.sleep = func(context.Context, time.Duration) {}
	return p, f
}

func (f *fakeBB) last() recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	require.NotEmpty(f.t, f.reqs)
	return f.reqs[len(f.reqs)-1]
}

func fixture(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
	}
}

func status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

var acme = entity.RepoRef{Owner: "acme", Name: "api"}

func TestPullRequests_Get_MapsFields(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42": fixture("pullrequest.json"),
	})

	pr, err := p.PullRequests().Get(context.Background(), acme, "42")
	require.NoError(t, err)

	assert.Equal(t, "42", pr.ID)
	assert.Equal(t, entity.PRStateOpen, pr.State)
	assert.Equal(t, "feature/retry", pr.Source.Branch)
	assert.Equal(t, "main", pr.Destination.Branch)
	assert.Equal(t, "Ana Dev", pr.Author.DisplayName)
	assert.Equal(t, []entity.Reviewer{
		{User: entity.User{ID: "{b2}", Username: "bo", DisplayName: "Bo Lee"}, Status: entity.ReviewApproved},
		{User: entity.User{ID: "{c3}", Username: "cy", DisplayName: "Cy Tan"}, Status: entity.ReviewPending},
		{User: entity.User{ID: "{d4}", DisplayName: "Di Ng"}, Status: entity.ReviewChangesRequested},
	}, pr.Reviewers)

	user, pass, ok := (&http.Request{Header: f.last().Header}).BasicAuth()
	assert.True(t, ok)
	assert.Equal(t, "dev@example.com", user)
	assert.Equal(t, "secret-token", pass)
}

func TestPullRequests_List_QueryAndCursor(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests": fixture("pullrequests.json"),
	})

	prs, page, err := p.PullRequests().List(context.Background(), acme, entity.PullRequestFilter{
		States: []string{entity.PRStateOpen, entity.PRStateClosed}, Query: `fix "x"`, DestinationBranch: "main",
	}, entity.PageRequest{Size: 2})
	require.NoError(t, err)

	assert.Len(t, prs, 2)
	assert.Equal(t, entity.PRStateClosed, prs[1].State, "DECLINED maps to closed")
	assert.Equal(t, "2", page.Next)
	assert.Equal(t, 3, page.Total)

	q := f.last().Query
	assert.Contains(t, q, "state=OPEN")
	assert.Contains(t, q, "state=DECLINED")
	assert.Contains(t, q, "state=SUPERSEDED")
	assert.Contains(t, q, "pagelen=2")
	assert.Contains(t, q, "q=title+~+%22fix+%5C%22x%5C%22%22+AND+destination.branch.name+%3D+%22main%22")
}

func TestPullRequests_Create_Body(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"POST /repositories/acme/api/pullrequests": fixture("pullrequest.json"),
	})

	_, err := p.PullRequests().Create(context.Background(), acme, entity.NewPullRequest{
		Title: "Add retry", SourceBranch: "feature/retry", DestinationBranch: "main",
		Reviewers: []string{"{b2}", "557058:c3"}, CloseSourceBranch: true,
	})
	require.NoError(t, err)

	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(f.last().Body), &body))
	assert.Equal(t, "Add retry", body["title"])
	assert.Equal(t, map[string]any{"branch": map[string]any{"name": "feature/retry"}}, body["source"])
	assert.Equal(t, map[string]any{"branch": map[string]any{"name": "main"}}, body["destination"])
	assert.Equal(t, []any{map[string]any{"uuid": "{b2}"}, map[string]any{"account_id": "557058:c3"}}, body["reviewers"])
	assert.Equal(t, true, body["close_source_branch"])
}

func TestPullRequests_Update_KeepsTitleAndReviewers(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42": fixture("pullrequest.json"),
		"PUT /repositories/acme/api/pullrequests/42": fixture("pullrequest.json"),
	})
	desc := "new description"
	_, err := p.PullRequests().Update(context.Background(), acme, "42", entity.PullRequestPatch{Description: &desc})
	require.NoError(t, err)

	var body map[string]any
	require.NoError(t, json.Unmarshal([]byte(f.last().Body), &body))
	assert.Equal(t, "Add retry to payment client", body["title"])
	assert.Equal(t, "new description", body["description"])
	assert.Len(t, body["reviewers"], 2)
}

func TestPullRequests_Merge(t *testing.T) {
	t.Run("pending returns task id", func(t *testing.T) {
		p, f := newFake(t, map[string]http.HandlerFunc{
			"POST /repositories/acme/api/pullrequests/42/merge": func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Location", "https://api.bitbucket.org/2.0/repositories/acme/api/pullrequests/42/merge/task-status/abc-123")
				w.WriteHeader(http.StatusAccepted)
			},
		})
		res, err := p.PullRequests().Merge(context.Background(), acme, "42", entity.MergeOptions{Strategy: entity.MergeSquash})
		require.NoError(t, err)
		assert.Equal(t, entity.MergeStatusPending, res.Status)
		assert.Equal(t, "abc-123", res.TaskID)
		assert.Equal(t, "async=true", f.last().Query)
		assert.Contains(t, f.last().Body, `"merge_strategy":"squash"`)
	})

	t.Run("status success", func(t *testing.T) {
		pr, _ := os.ReadFile(filepath.Join("testdata", "pullrequest.json"))
		p, _ := newFake(t, map[string]http.HandlerFunc{
			"GET /repositories/acme/api/pullrequests/42/merge/task-status/abc-123": status(200,
				`{"task_status":"SUCCESS","merge_result":`+string(pr)+`}`),
		})
		res, err := p.PullRequests().MergeStatus(context.Background(), acme, "42", "abc-123")
		require.NoError(t, err)
		assert.Equal(t, entity.MergeStatusMerged, res.Status)
		assert.Equal(t, "42", res.PullRequest.ID)
	})

	t.Run("conflict", func(t *testing.T) {
		p, _ := newFake(t, map[string]http.HandlerFunc{
			"POST /repositories/acme/api/pullrequests/42/merge": status(409, `{"type":"error","error":{"message":"conflict"}}`),
		})
		_, err := p.PullRequests().Merge(context.Background(), acme, "42", entity.MergeOptions{})
		assert.Equal(t, errorx.CodeConflict, errorx.GetCode(err))
	})
}

func TestPullRequests_ReviewAndClose(t *testing.T) {
	tests := []struct {
		action string
		route  string
	}{
		{entity.ReviewActionApprove, "POST /repositories/acme/api/pullrequests/42/approve"},
		{entity.ReviewActionUnapprove, "DELETE /repositories/acme/api/pullrequests/42/approve"},
		{entity.ReviewActionRequestChanges, "POST /repositories/acme/api/pullrequests/42/request-changes"},
		{entity.ReviewActionRemoveRequestChanges, "DELETE /repositories/acme/api/pullrequests/42/request-changes"},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			p, _ := newFake(t, map[string]http.HandlerFunc{tt.route: status(200, `{}`)})
			assert.NoError(t, p.PullRequests().Review(context.Background(), acme, "42", tt.action))
		})
	}

	p, f := newFake(t, map[string]http.HandlerFunc{
		"POST /repositories/acme/api/pullrequests/42/decline": fixture("pullrequest.json"),
	})
	_, err := p.PullRequests().Close(context.Background(), acme, "42", "superseded by #43")
	require.NoError(t, err)
	assert.JSONEq(t, `{"message":"superseded by #43"}`, f.last().Body)
}

func TestPullRequests_DiffFollowsRedirect(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42/diff": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/repositories/acme/api/diff/1a2b..9f8e?topic=true", http.StatusFound)
		},
		"GET /repositories/acme/api/diff/1a2b..9f8e": status(200, "diff --git a/x b/x\n+hi\n"),
	})
	d, err := p.PullRequests().Diff(context.Background(), acme, "42")
	require.NoError(t, err)
	assert.Equal(t, "diff --git a/x b/x\n+hi\n", d)
	assert.NotEmpty(t, f.last().Header.Get("Authorization"), "auth survives same-host redirect")
}

func TestPullRequests_DiffStat(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42/diffstat": fixture("diffstat.json"),
	})
	got, _, err := p.PullRequests().DiffStat(context.Background(), acme, "42", entity.PageRequest{})
	require.NoError(t, err)
	assert.Equal(t, []*entity.FileChange{
		{Path: "src/api.go", Status: entity.ChangeModified, LinesAdded: 10, LinesRemoved: 2},
		{Path: "src/retry.go", Status: entity.ChangeAdded, LinesAdded: 40},
		{Path: "docs/b.md", OldPath: "docs/a.md", Status: entity.ChangeRenamed},
	}, got)
}

func TestComments_CreateVariants(t *testing.T) {
	tests := []struct {
		name string
		in   entity.NewComment
		want string
	}{
		{name: "general", in: entity.NewComment{Body: "LGTM"}, want: `{"content":{"raw":"LGTM"}}`},
		{name: "file", in: entity.NewComment{Body: "b", Anchor: &entity.Anchor{Path: "a.go"}}, want: `{"content":{"raw":"b"},"inline":{"path":"a.go"}}`},
		{name: "new line", in: entity.NewComment{Body: "b", Anchor: &entity.Anchor{Path: "a.go", Line: 118, Side: entity.SideNew}}, want: `{"content":{"raw":"b"},"inline":{"path":"a.go","to":118}}`},
		{name: "old line", in: entity.NewComment{Body: "b", Anchor: &entity.Anchor{Path: "a.go", Line: 7, Side: entity.SideOld}}, want: `{"content":{"raw":"b"},"inline":{"path":"a.go","from":7}}`},
		{name: "reply", in: entity.NewComment{Body: "b", ParentID: "9001"}, want: `{"content":{"raw":"b"},"parent":{"id":9001}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newFake(t, map[string]http.HandlerFunc{
				"POST /repositories/acme/api/pullrequests/42/comments": fixture("comment_inline.json"),
			})
			c, err := p.Comments().Create(context.Background(), acme, "42", tt.in)
			require.NoError(t, err)
			assert.JSONEq(t, tt.want, f.last().Body)
			assert.Equal(t, &entity.Anchor{Path: "src/api.go", Line: 118, Side: entity.SideNew}, c.Anchor)
			assert.True(t, c.Resolved)
		})
	}
}

func TestComments_Resolve(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"POST /repositories/acme/api/pullrequests/42/comments/9001/resolve":   status(200, `{}`),
		"DELETE /repositories/acme/api/pullrequests/42/comments/9001/resolve": status(204, ``),
	})
	require.NoError(t, p.Comments().SetResolved(context.Background(), acme, "42", "9001", true))
	assert.Equal(t, http.MethodPost, f.last().Method)
	require.NoError(t, p.Comments().SetResolved(context.Background(), acme, "42", "9001", false))
	assert.Equal(t, http.MethodDelete, f.last().Method)
}

func TestBranches_GetEscapesSlash(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/refs/branches/feature%2Fretry": fixture("branch.json"),
	})
	b, err := p.Branches().Get(context.Background(), acme, "feature/retry")
	require.NoError(t, err)
	assert.Equal(t, "feature/retry", b.Name)
	assert.Equal(t, "Add retry", b.Target.Message)
	assert.Equal(t, "Ana Dev <ana@example.com>", b.Target.Author)
}

func TestContent_GetFile(t *testing.T) {
	hash := "1a2b3c4d5e6f7a8b9c0d1e2f3a4b5c6d7e8f9a0b"
	t.Run("file by branch", func(t *testing.T) {
		p, _ := newFake(t, map[string]http.HandlerFunc{
			"GET /repositories/acme/api/refs/branches/feature%2Fretry": fixture("branch.json"),
			"GET /repositories/acme/api/src/" + hash + "/src/retry.go": func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("format") == "meta" {
					_, _ = w.Write([]byte(`{"type":"commit_file","path":"src/retry.go","size":12}`))
					return
				}
				_, _ = w.Write([]byte("package src\n"))
			},
		})
		f, err := p.Content().GetFile(context.Background(), acme, "feature/retry", "src/retry.go")
		require.NoError(t, err)
		assert.Equal(t, "package src\n", f.Content)
		assert.Equal(t, hash, f.Ref)
		assert.EqualValues(t, 12, f.Size)
	})

	t.Run("directory is rejected", func(t *testing.T) {
		p, _ := newFake(t, map[string]http.HandlerFunc{
			"GET /repositories/acme/api/src/" + hash + "/src": status(200, `{"type":"commit_directory","path":"src"}`),
		})
		_, err := p.Content().GetFile(context.Background(), acme, hash, "src")
		assert.Equal(t, errorx.CodeInvalid, errorx.GetCode(err))
		assert.Contains(t, errorx.GetMessage(err), "list_directory")
	})

	t.Run("binary", func(t *testing.T) {
		p, _ := newFake(t, map[string]http.HandlerFunc{
			"GET /repositories/acme/api/src/" + hash + "/logo.png": func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("format") == "meta" {
					_, _ = w.Write([]byte(`{"type":"commit_file","path":"logo.png","size":4}`))
					return
				}
				_, _ = w.Write([]byte{0x89, 0x50, 0x00, 0x01})
			},
		})
		f, err := p.Content().GetFile(context.Background(), acme, hash, "logo.png")
		require.NoError(t, err)
		assert.True(t, f.Binary)
		assert.Empty(t, f.Content)
	})
}

func TestContent_SearchCode(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /workspaces/acme/search/code": fixture("search.json"),
	})
	hits, _, err := p.Content().SearchCode(context.Background(), "acme", "Retry repo:api", entity.PageRequest{Size: 10})
	require.NoError(t, err)
	require.Len(t, hits, 1)
	assert.Equal(t, "acme/api", hits[0].Repository, "repository derived from file link")
	assert.Equal(t, []entity.SearchLine{{Line: 12, Text: "func Retry(n int) {"}, {Line: 30, Text: "return Retry(3)"}}, hits[0].Lines)
	assert.Contains(t, f.last().Query, "search_query=Retry+repo%3Aapi")
}

func TestCommits_CreateMultipart(t *testing.T) {
	hash := "abcdef1234567890abcdef1234567890abcdef12"
	p, f := newFake(t, map[string]http.HandlerFunc{
		"POST /repositories/acme/api/src": func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "https://api.bitbucket.org/2.0/repositories/acme/api/commit/"+hash)
			w.WriteHeader(http.StatusCreated)
		},
		"GET /repositories/acme/api/commit/" + hash: status(200, `{"hash":"`+hash+`","message":"chore: bump"}`),
	})

	c, err := p.Commits().Create(context.Background(), acme, entity.NewCommit{
		Branch: "feature/x", Message: "chore: bump", Author: "Bot <bot@example.com>",
		Files:   []entity.FileWrite{{Path: "docs/readme.md", Content: "hello"}},
		Deletes: []string{"old.txt"},
	})
	require.NoError(t, err)
	assert.Equal(t, hash, c.Hash)

	var post recorded
	for _, r := range f.reqs {
		if r.Method == http.MethodPost {
			post = r
		}
	}
	_, params, err := mime.ParseMediaType(post.Header.Get("Content-Type"))
	require.NoError(t, err)
	mr := multipart.NewReader(strings.NewReader(post.Body), params["boundary"])
	got := map[string]string{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		require.NoError(t, err)
		b, _ := io.ReadAll(part)
		got[part.FormName()] = string(b)
	}
	assert.Equal(t, map[string]string{
		"message": "chore: bump", "branch": "feature/x", "author": "Bot <bot@example.com>",
		"files": "old.txt", "docs/readme.md": "hello",
	}, got)
}

func TestClient_Errors(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		body     string
		wantCode errorx.Code
		wantMsg  string
	}{
		{name: "400 keeps api message", status: 400, body: `{"error":{"message":"source branch not found"}}`, wantCode: errorx.CodeInvalid, wantMsg: "Bitbucket: source branch not found"},
		{name: "401 hint", status: 401, body: ``, wantCode: errorx.CodePermission, wantMsg: "lacks a scope"},
		{name: "404 names resource", status: 404, body: `{}`, wantCode: errorx.CodeNotFound, wantMsg: "acme/api pullrequests/42"},
		{name: "503 after retries", status: 503, body: ``, wantCode: errorx.CodeGateway, wantMsg: "unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newFake(t, map[string]http.HandlerFunc{
				"GET /repositories/acme/api/pullrequests/42": status(tt.status, tt.body),
			})
			_, err := p.PullRequests().Get(context.Background(), acme, "42")
			assert.Equal(t, tt.wantCode, errorx.GetCode(err))
			assert.Contains(t, errorx.GetMessage(err), tt.wantMsg)
			assert.NotContains(t, errorx.GetMessage(err), "secret-token")
			if tt.status == 503 {
				assert.Len(t, f.reqs, 1+maxRetries)
			}
		})
	}
}

func TestClient_MissingCredentials(t *testing.T) {
	p := New(configuration.Bitbucket{BaseURL: "http://127.0.0.1:1", AuthType: configuration.AuthAPIToken}, nil)
	_, err := p.Repositories().Get(context.Background(), acme)
	assert.Equal(t, errorx.CodePermission, errorx.GetCode(err))
	assert.Contains(t, errorx.GetMessage(err), "BITBUCKET_API_TOKEN")
}

func TestClient_OAuth(t *testing.T) {
	keyring.MockInit()
	var tokens, calls int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/oauth/access_token" {
			tokens++
			user, pass, _ := r.BasicAuth()
			assert.Equal(t, "key:secret", user+":"+pass)
			assert.Equal(t, "refresh_token", r.FormValue("grant_type"))
			_, _ = w.Write([]byte(`{"access_token":"tok-1","expires_in":7200,"refresh_token":"refresh-1"}`))
			return
		}
		calls++
		assert.Equal(t, "Bearer tok-1", r.Header.Get("Authorization"))
		if calls == 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"full_name":"acme/api","name":"api"}`))
	}))
	defer srv.Close()
	p := New(configuration.Bitbucket{
		BaseURL: srv.URL, OAuthURL: srv.URL + "/oauth", AuthType: configuration.AuthOAuth,
		OAuthClientID: "key", OAuthClientSecret: "secret",
	}, srv.Client())

	_, err := p.Repositories().Get(context.Background(), acme)
	assert.Contains(t, errorx.GetMessage(err), "agnostic-git-mcp login bitbucket")

	require.NoError(t, keyring.Set(configuration.AppName, "bitbucket:key", "refresh-1"))
	_, err = p.Repositories().Get(context.Background(), acme)
	assert.Contains(t, errorx.GetMessage(err), "OAuth consumer")
	for range 2 {
		_, err = p.Repositories().Get(context.Background(), acme)
		require.NoError(t, err)
	}
	assert.Equal(t, 2, tokens, "a 401 drops the cached token, a success keeps it")
}
