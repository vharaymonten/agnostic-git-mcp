package azuredevops

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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

// recorded is one request the fake Azure DevOps received.
type recorded struct {
	Method string
	Path   string
	Query  url.Values
	Body   string
	Header http.Header
}

type fakeADO struct {
	t      *testing.T
	url    string
	mu     sync.Mutex
	reqs   []recorded
	routes map[string]http.HandlerFunc // key: "METHOD /escaped/path"
}

const (
	tokenPath = "POST /login/tenant/oauth2/v2.0/token"
	repoBase  = "/acme/web/_apis/git/repositories/api"
)

var api = entity.RepoRef{Owner: "acme/web", Name: "api"}

// newFake serves routes, plus a token endpoint unless routes has its own. cfgFn may adjust
// the configuration before the provider is built.
func newFake(t *testing.T, routes map[string]http.HandlerFunc, cfgFn ...func(*configuration.AzureDevOps)) (*Provider, *fakeADO) {
	t.Helper()
	f := &fakeADO{t: t, routes: routes}
	if _, ok := routes[tokenPath]; !ok {
		routes[tokenPath] = jsonBody(`{"token_type":"Bearer","expires_in":3599,"access_token":"tok-1"}`)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.reqs = append(f.reqs, recorded{Method: r.Method, Path: r.URL.EscapedPath(), Query: r.URL.Query(), Body: string(b), Header: r.Header.Clone()})
		f.mu.Unlock()
		r.Body = io.NopCloser(strings.NewReader(string(b)))
		key := r.Method + " " + r.URL.EscapedPath()
		h, ok := routes[key]
		if !ok {
			t.Logf("no route for %s", key)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"TF401019: no route","typeKey":"GitRepositoryNotFoundException"}`))
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	f.url = srv.URL

	cfg := configuration.AzureDevOps{
		BaseURL: srv.URL, SearchURL: srv.URL + "/search", IdentityURL: srv.URL + "/vssps",
		AuthorityURL: srv.URL + "/login", AuthType: configuration.AuthServicePrincipal,
		TenantID: "tenant", ClientID: "app", ClientSecret: "secret", Timeout: 5 * time.Second,
	}
	for _, fn := range cfgFn {
		fn(&cfg)
	}
	p := New(cfg, srv.Client())
	p.c.sleep = func(context.Context, time.Duration) {}
	return p, f
}

// calls returns the recorded requests to one route key ("METHOD /path").
func (f *fakeADO) calls(key string) []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recorded
	for _, r := range f.reqs {
		if r.Method+" "+r.Path == key {
			out = append(out, r)
		}
	}
	return out
}

func (f *fakeADO) one(key string) recorded {
	f.t.Helper()
	c := f.calls(key)
	require.Len(f.t, c, 1, key)
	return c[0]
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

func jsonBody(body string) http.HandlerFunc { return status(http.StatusOK, body) }

func status(code int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}
}

func decode(t *testing.T, body string) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal([]byte(body), &m))
	return m
}

// --- auth and errors ---

func TestAuth_ServicePrincipalTokenIsCached(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase: jsonBody(`{"name":"api","project":{"name":"web"}}`),
	})
	for i := 0; i < 2; i++ {
		_, err := p.Repositories().Get(context.Background(), api)
		require.NoError(t, err)
	}

	tok := f.one(tokenPath)
	form, err := url.ParseQuery(tok.Body)
	require.NoError(t, err)
	assert.Equal(t, "client_credentials", form.Get("grant_type"))
	assert.Equal(t, "app", form.Get("client_id"))
	assert.Equal(t, devOpsScope, form.Get("scope"))
	for _, r := range f.calls("GET " + repoBase) {
		assert.Equal(t, "Bearer tok-1", r.Header.Get("Authorization"))
		assert.Equal(t, apiVersion, r.Query.Get("api-version"))
	}
}

func TestAuth_TokenErrorKeepsTheAADSTSLine(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		tokenPath: status(http.StatusUnauthorized, `{"error":"invalid_client","error_description":"AADSTS7000215: Invalid client secret provided.\r\nTrace ID: 0f3c\r\nCorrelation ID: 9a1b"}`),
	})
	_, err := p.Repositories().Get(context.Background(), api)
	require.Error(t, err)
	assert.Equal(t, errorx.CodePermission, errorx.GetCode(err))
	msg := errorx.GetMessage(err)
	assert.Contains(t, msg, "AADSTS7000215: Invalid client secret provided.")
	assert.NotContains(t, msg, "Trace ID")
}

func TestAuth_PAT(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase: jsonBody(`{"name":"api","project":{"name":"web"}}`),
	}, func(c *configuration.AzureDevOps) { c.AuthType, c.PAT = configuration.AuthPAT, "pat-1" })
	_, err := p.Repositories().Get(context.Background(), api)
	require.NoError(t, err)

	user, pass, ok := (&http.Request{Header: f.one("GET " + repoBase).Header}).BasicAuth()
	assert.True(t, ok)
	assert.Equal(t, "", user)
	assert.Equal(t, "pat-1", pass)
	assert.Empty(t, f.calls(tokenPath))
}

func TestAuth_OAuth(t *testing.T) {
	keyring.MockInit()
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase: jsonBody(`{"name":"api","project":{"name":"web"}}`),
	}, func(c *configuration.AzureDevOps) { c.AuthType = configuration.AuthOAuth })

	_, err := p.Repositories().Get(context.Background(), api)
	assert.Equal(t, errorx.CodePermission, errorx.GetCode(err))
	assert.Contains(t, errorx.GetMessage(err), "agnostic-git-mcp login azuredevops")
	assert.Empty(t, f.reqs)

	require.NoError(t, keyring.Set(configuration.AppName, "azuredevops:tenant:app", "refresh-1"))
	_, err = p.Repositories().Get(context.Background(), api)
	require.NoError(t, err)
	assert.Equal(t, "Bearer tok-1", f.one("GET "+repoBase).Header.Get("Authorization"))

	tok := f.one(tokenPath)
	form, err := url.ParseQuery(tok.Body)
	require.NoError(t, err)
	assert.Equal(t, "refresh_token", form.Get("grant_type"))
	assert.Equal(t, "refresh-1", form.Get("refresh_token"))
	assert.Equal(t, "app", form.Get("client_id"))
	assert.False(t, form.Has("client_secret"), "Entra ID refuses a secret from a public client")
	assert.Empty(t, tok.Header.Get("Authorization"))
}

func TestAuth_MissingCredentials(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{}, func(c *configuration.AzureDevOps) { c.ClientSecret = "" })
	_, err := p.Repositories().Get(context.Background(), api)
	require.Error(t, err)
	assert.Equal(t, errorx.CodePermission, errorx.GetCode(err))
	assert.Contains(t, errorx.GetMessage(err), "ENTRA_CLIENT_SECRET")
	assert.Empty(t, f.reqs)
}

func TestClient_Errors(t *testing.T) {
	tests := []struct {
		name      string
		handler   http.HandlerFunc
		wantCode  errorx.Code
		wantMsg   string
		wantCalls int
	}{
		{
			name:     "not a member of the organization",
			handler:  status(http.StatusUnauthorized, `{"message":"TF400813: The user 'x' is not authorized to access this resource."}`),
			wantCode: errorx.CodePermission, wantMsg: "not a user of organization acme (add it under Organization settings > Users)", wantCalls: 1,
		},
		{
			name:     "not found keeps the TF message",
			handler:  status(http.StatusNotFound, `{"message":"TF401019: The Git repository with name or identifier api does not exist."}`),
			wantCode: errorx.CodeNotFound, wantMsg: "TF401019", wantCalls: 1,
		},
		{
			name: "redirect to sign-in is not followed",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "https://login.example.invalid/signin", http.StatusFound)
			},
			wantCode: errorx.CodePermission, wantMsg: "sign-in page", wantCalls: 1,
		},
		{
			name:     "non-authoritative answer is a sign-in page",
			handler:  status(http.StatusNonAuthoritativeInfo, `<html></html>`),
			wantCode: errorx.CodePermission, wantMsg: "sign-in page", wantCalls: 1,
		},
		{
			name:     "rate limit is retried, then reported",
			handler:  status(http.StatusTooManyRequests, `{}`),
			wantCode: errorx.CodeGateway, wantMsg: "rate limit", wantCalls: 1 + maxRetries,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newFake(t, map[string]http.HandlerFunc{"GET " + repoBase: tt.handler})
			_, err := p.Repositories().Get(context.Background(), api)
			require.Error(t, err)
			assert.Equal(t, tt.wantCode, errorx.GetCode(err))
			assert.Contains(t, errorx.GetMessage(err), tt.wantMsg)
			assert.Len(t, f.calls("GET "+repoBase), tt.wantCalls)
		})
	}
}

func TestClient_RepoAddressing(t *testing.T) {
	tests := []struct {
		name     string
		repo     entity.RepoRef
		orgs     []string
		wantCode errorx.Code
	}{
		{name: "workspace style is rejected", repo: entity.RepoRef{Owner: "acme", Name: "api"}, wantCode: errorx.CodeInvalid},
		{name: "too many owner parts", repo: entity.RepoRef{Owner: "acme/web/x", Name: "api"}, wantCode: errorx.CodeInvalid},
		{name: "organization not configured", repo: entity.RepoRef{Owner: "other/web", Name: "api"}, orgs: []string{"acme"}, wantCode: errorx.CodePermission},
		{name: "organization match ignores case", repo: entity.RepoRef{Owner: "ACME/web", Name: "api"}, orgs: []string{"acme"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, _ := newFake(t, map[string]http.HandlerFunc{
				"GET /ACME/web/_apis/git/repositories/api": jsonBody(`{"name":"api","project":{"name":"web"}}`),
			}, func(c *configuration.AzureDevOps) { c.Organizations = tt.orgs })
			_, err := p.Repositories().Get(context.Background(), tt.repo)
			if tt.wantCode == "" {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Equal(t, tt.wantCode, errorx.GetCode(err))
		})
	}
}

// --- repositories and branches ---

func TestRepositories_List(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /acme/_apis/git/repositories": fixture("repositories.json"),
	})
	repos, page, err := p.Repositories().List(context.Background(), "acme", "", entity.PageRequest{Size: 2})
	require.NoError(t, err)
	f.one("GET /acme/_apis/git/repositories")

	require.Len(t, repos, 2)
	assert.Equal(t, "acme/ops/infra", repos[0].FullName, "most recently updated project first")
	assert.False(t, repos[0].Private)
	assert.Equal(t, "master", repos[0].DefaultBranch)
	assert.Equal(t, "acme/web/api", repos[1].FullName)
	assert.True(t, repos[1].Private)
	assert.Equal(t, &entity.Page{Next: "2", Total: 3}, page)

	repos, _, err = p.Repositories().List(context.Background(), "acme", "EMP", entity.PageRequest{Size: 10})
	require.NoError(t, err)
	require.Len(t, repos, 1)
	assert.Equal(t, "acme/ops/empty", repos[0].FullName)
	assert.Equal(t, "", repos[0].DefaultBranch)
	assert.Equal(t, f.url+"/acme/ops/_git/empty", repos[0].URL, "web URL is built when the API leaves it out")
}

func TestBranches_GetPicksExactName(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/refs": jsonBody(`{"value":[
			{"name":"refs/heads/feature/retry-later","objectId":"9999999999999999999999999999999999999999"},
			{"name":"refs/heads/feature/retry","objectId":"1111111111111111111111111111111111111111"}],"count":2}`),
		"GET " + repoBase + "/commits/1111111111111111111111111111111111111111": jsonBody(`{"commitId":"1111111111111111111111111111111111111111",
			"author":{"name":"Ana Dev","email":"ana@example.com","date":"2026-03-02T09:00:00Z"},"comment":"retry\n","parents":["2222222222222222222222222222222222222222"]}`),
	})
	b, err := p.Branches().Get(context.Background(), api, "feature/retry")
	require.NoError(t, err)
	assert.Equal(t, "heads/feature/retry", f.one("GET "+repoBase+"/refs").Query.Get("filter"))
	assert.Equal(t, "feature/retry", b.Name)
	assert.Equal(t, "1111111111111111111111111111111111111111", b.Target.Hash)
	assert.Equal(t, "retry", b.Target.Message)
	assert.Equal(t, "Ana Dev <ana@example.com>", b.Target.Author)
}

func TestBranches_CreateAndDelete(t *testing.T) {
	var updates [][]adoRefUpdate
	refs := `{"value":[{"name":"refs/heads/topic","objectId":"1111111111111111111111111111111111111111"}],"count":1}`
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/refs": jsonBody(refs),
		"POST " + repoBase + "/refs": func(w http.ResponseWriter, r *http.Request) {
			var u []adoRefUpdate
			_ = json.NewDecoder(r.Body).Decode(&u)
			updates = append(updates, u)
			jsonBody(`{"value":[{"name":"refs/heads/topic","success":true,"updateStatus":"succeeded"}]}`)(w, r)
		},
		"GET " + repoBase + "/commits/1111111111111111111111111111111111111111": jsonBody(`{"commitId":"1111111111111111111111111111111111111111"}`),
	})
	_, err := p.Branches().Create(context.Background(), api, "topic", "1111111111111111111111111111111111111111")
	require.NoError(t, err)
	require.NoError(t, p.Branches().Delete(context.Background(), api, "topic"))

	require.Len(t, updates, 2)
	assert.Equal(t, adoRefUpdate{Name: "refs/heads/topic", OldObjectID: zeroID, NewObjectID: "1111111111111111111111111111111111111111"}, updates[0][0])
	assert.Equal(t, adoRefUpdate{Name: "refs/heads/topic", OldObjectID: "1111111111111111111111111111111111111111", NewObjectID: zeroID}, updates[1][0])
}

func TestBranches_RefusedUpdateIsAConflict(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"POST " + repoBase + "/refs": jsonBody(`{"value":[{"name":"refs/heads/topic","success":false,"updateStatus":"rejectedByPolicy","customMessage":"needs a pull request"}]}`),
	})
	_, err := p.Branches().Create(context.Background(), api, "topic", "1111111111111111111111111111111111111111")
	require.Error(t, err)
	assert.Equal(t, errorx.CodeConflict, errorx.GetCode(err))
	assert.Contains(t, errorx.GetMessage(err), "rejectedByPolicy (needs a pull request)")
}

// --- pull requests ---

func TestPullRequests_Get_MapsFields(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/pullrequests/42": fixture("pullrequest.json"),
	})
	pr, err := p.PullRequests().Get(context.Background(), api, "42")
	require.NoError(t, err)

	assert.Equal(t, "42", pr.ID)
	assert.Equal(t, entity.PRStateOpen, pr.State)
	assert.Equal(t, entity.BranchRef{Branch: "feature/retry", Commit: "1111111111111111111111111111111111111111"}, pr.Source)
	assert.Equal(t, entity.BranchRef{Branch: "main", Commit: "2222222222222222222222222222222222222222"}, pr.Destination)
	assert.Equal(t, entity.User{ID: "a1a1a1a1-0000-4000-8000-000000000001", Username: "ana@example.com", DisplayName: "Ana Dev"}, pr.Author)
	assert.Equal(t, []string{entity.ReviewApproved, entity.ReviewPending, entity.ReviewChangesRequested},
		[]string{pr.Reviewers[0].Status, pr.Reviewers[1].Status, pr.Reviewers[2].Status})
	assert.True(t, pr.CloseSourceBranch)
	assert.Empty(t, pr.MergeCommit, "an open pull request has no merge commit yet")
	assert.True(t, strings.HasSuffix(pr.URL, "/acme/web/_git/api/pullrequest/42"), pr.URL)
	assert.Equal(t, time.Date(2026, 3, 2, 10, 15, 0, 123456700, time.UTC), pr.CreatedAt)
}

func TestPullRequests_List_FiltersStatesAndTitle(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/pullrequests": jsonBody(`{"value":[
			{"pullRequestId":1,"status":"active","title":"Retry client"},
			{"pullRequestId":2,"status":"completed","title":"Retry docs"},
			{"pullRequestId":3,"status":"abandoned","title":"Retry old"},
			{"pullRequestId":4,"status":"active","title":"Other"}],"count":4}`),
	})
	prs, page, err := p.PullRequests().List(context.Background(), api, entity.PullRequestFilter{
		States: []string{entity.PRStateOpen, entity.PRStateMerged}, Query: "retry", DestinationBranch: "main",
	}, entity.PageRequest{Size: 4, Cursor: "8"})
	require.NoError(t, err)

	q := f.one("GET " + repoBase + "/pullrequests").Query
	assert.Equal(t, "all", q.Get("searchCriteria.status"))
	assert.Equal(t, "refs/heads/main", q.Get("searchCriteria.targetRefName"))
	assert.Equal(t, "4", q.Get("$top"))
	assert.Equal(t, "8", q.Get("$skip"))
	require.Len(t, prs, 2)
	assert.Equal(t, []string{"1", "2"}, []string{prs[0].ID, prs[1].ID})
	assert.Equal(t, "12", page.Next, "the cursor moves by what the server returned, not by what survived the filter")
}

func TestPullRequests_MergeThenPoll(t *testing.T) {
	var polls int
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/pullrequests/42": func(w http.ResponseWriter, r *http.Request) {
			polls++
			if polls == 1 {
				fixture("pullrequest.json")(w, r)
				return
			}
			jsonBody(`{"pullRequestId":42,"status":"completed","lastMergeCommit":{"commitId":"3333333333333333333333333333333333333333"}}`)(w, r)
		},
		"PATCH " + repoBase + "/pullrequests/42": jsonBody(`{"pullRequestId":42,"status":"active","mergeStatus":"queued"}`),
	})
	res, err := p.PullRequests().Merge(context.Background(), api, "42", entity.MergeOptions{Strategy: entity.MergeFastForward, Message: "ship"})
	require.NoError(t, err)
	assert.Equal(t, &entity.MergeResult{Status: entity.MergeStatusPending, TaskID: mergeTaskID}, res)

	body := decode(t, f.one("PATCH "+repoBase+"/pullrequests/42").Body)
	assert.Equal(t, "completed", body["status"])
	assert.Equal(t, map[string]any{"commitId": "1111111111111111111111111111111111111111"}, body["lastMergeSourceCommit"])
	assert.Equal(t, map[string]any{"deleteSourceBranch": true, "mergeStrategy": "rebase", "mergeCommitMessage": "ship"}, body["completionOptions"])

	res, err = p.PullRequests().MergeStatus(context.Background(), api, "42", res.TaskID)
	require.NoError(t, err)
	assert.Equal(t, entity.MergeStatusMerged, res.Status)
	assert.Equal(t, "3333333333333333333333333333333333333333", res.PullRequest.MergeCommit)
}

func TestPullRequests_MergeStatusReportsConflicts(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/pullrequests/42": jsonBody(`{"pullRequestId":42,"status":"active","mergeStatus":"conflicts","mergeFailureMessage":"client/retry.go"}`),
	})
	_, err := p.PullRequests().MergeStatus(context.Background(), api, "42", mergeTaskID)
	require.Error(t, err)
	assert.Equal(t, errorx.CodeConflict, errorx.GetCode(err))
	assert.Equal(t, "merge failed: conflicts: client/retry.go", errorx.GetMessage(err))
}

func TestPullRequests_ReviewVotesAsTheCaller(t *testing.T) {
	me := "e5e5e5e5-0000-4000-8000-000000000005"
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET /acme/_apis/connectionData":                       jsonBody(`{"authenticatedUser":{"id":"` + me + `"}}`),
		"PUT " + repoBase + "/pullrequests/42/reviewers/" + me: jsonBody(`{}`),
	})
	tests := []struct {
		action string
		vote   float64
	}{
		{entity.ReviewActionApprove, voteApprove},
		{entity.ReviewActionRequestChanges, voteWaitOnAuthor},
		{entity.ReviewActionUnapprove, voteNone},
	}
	for _, tt := range tests {
		require.NoError(t, p.PullRequests().Review(context.Background(), api, "42", tt.action))
	}
	puts := f.calls("PUT " + repoBase + "/pullrequests/42/reviewers/" + me)
	require.Len(t, puts, len(tests))
	for i, tt := range tests {
		assert.Equal(t, tt.vote, decode(t, puts[i].Body)["vote"], tt.action)
	}
	assert.Len(t, f.calls("GET /acme/_apis/connectionData"), 1, "the caller's id is cached per organization")
}

func TestPullRequests_CreateResolvesReviewerEmails(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase:                        jsonBody(`{"name":"api","defaultBranch":"refs/heads/main","project":{"name":"web"}}`),
		"GET /vssps/acme/_apis/identities":       jsonBody(`{"value":[{"id":"b2b2b2b2-0000-4000-8000-000000000002"}],"count":1}`),
		"POST " + repoBase + "/pullrequests":     jsonBody(`{"pullRequestId":43,"status":"active"}`),
		"PATCH " + repoBase + "/pullrequests/43": jsonBody(`{"pullRequestId":43,"status":"active","completionOptions":{"deleteSourceBranch":true}}`),
	})
	pr, err := p.PullRequests().Create(context.Background(), api, entity.NewPullRequest{
		Title: "Retry", SourceBranch: "feature/retry", Reviewers: []string{"bo@example.com"}, CloseSourceBranch: true,
	})
	require.NoError(t, err)
	assert.True(t, pr.CloseSourceBranch)

	assert.Equal(t, "bo@example.com", f.one("GET /vssps/acme/_apis/identities").Query.Get("filterValue"))
	body := decode(t, f.one("POST "+repoBase+"/pullrequests").Body)
	assert.Equal(t, "refs/heads/feature/retry", body["sourceRefName"])
	assert.Equal(t, "refs/heads/main", body["targetRefName"], "an empty destination is the default branch")
	assert.Equal(t, []any{map[string]any{"id": "b2b2b2b2-0000-4000-8000-000000000002"}}, body["reviewers"])
	assert.Equal(t, map[string]any{"deleteSourceBranch": true}, decode(t, f.one("PATCH "+repoBase+"/pullrequests/43").Body)["completionOptions"])
}

func TestPullRequests_DiffAndDiffStat(t *testing.T) {
	blobs := map[string]string{
		"aa01": "package client\n\nconst retries = 1\n",
		"aa02": "package client\n\nconst retries = 3\n",
		"bb01": "package client\n\nfunc backoff() {}\n",
		"cc01": "package client\n",
		"dd01": "# Guide\n",
	}
	routes := map[string]http.HandlerFunc{
		"GET " + repoBase + "/pullrequests/42": fixture("pullrequest.json"),
		"GET " + repoBase + "/diffs/commits":   fixture("diffs.json"),
	}
	for id, content := range blobs {
		routes["GET "+repoBase+"/blobs/"+id] = func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(content)) }
	}
	p, f := newFake(t, routes)

	d, err := p.PullRequests().Diff(context.Background(), api, "42")
	require.NoError(t, err)
	q := f.one("GET " + repoBase + "/diffs/commits").Query
	assert.Equal(t, "2222222222222222222222222222222222222222", q.Get("baseVersion"))
	assert.Equal(t, "1111111111111111111111111111111111111111", q.Get("targetVersion"))
	assert.Equal(t, "commit", q.Get("targetVersionType"))
	assert.Equal(t, "true", q.Get("diffCommonCommit"))

	assert.Equal(t, strings.Join([]string{
		"diff --git a/client/retry.go b/client/retry.go",
		"--- a/client/retry.go",
		"+++ b/client/retry.go",
		"@@ -1,3 +1,3 @@",
		" package client",
		" ",
		"-const retries = 1",
		"+const retries = 3",
		"diff --git a/client/backoff.go b/client/backoff.go",
		"new file mode 100644",
		"--- /dev/null",
		"+++ b/client/backoff.go",
		"@@ -0,0 +1,3 @@",
		"+package client",
		"+",
		"+func backoff() {}",
		"diff --git a/client/old.go b/client/old.go",
		"deleted file mode 100644",
		"--- a/client/old.go",
		"+++ /dev/null",
		"@@ -1 +0,0 @@",
		"-package client",
		"diff --git a/docs/howto.md b/docs/guide.md",
		"rename from docs/howto.md",
		"rename to docs/guide.md",
		"",
	}, "\n"), d)

	stat, page, err := p.PullRequests().DiffStat(context.Background(), api, "42", entity.PageRequest{Size: 10})
	require.NoError(t, err)
	assert.Equal(t, []*entity.FileChange{
		{Path: "client/retry.go", Status: entity.ChangeModified, LinesAdded: 1, LinesRemoved: 1},
		{Path: "client/backoff.go", Status: entity.ChangeAdded, LinesAdded: 3},
		{Path: "client/old.go", Status: entity.ChangeRemoved, LinesRemoved: 1},
		{Path: "docs/guide.md", OldPath: "docs/howto.md", Status: entity.ChangeRenamed},
	}, stat)
	assert.Equal(t, &entity.Page{Total: 4}, page)
	assert.Len(t, f.calls("GET "+repoBase+"/blobs/aa01"), 1, "blobs are cached between the diff and the diffstat")
}

// --- comments ---

func TestComments_List(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/pullrequests/42/threads": fixture("threads.json"),
	})
	comments, _, err := p.Comments().List(context.Background(), api, "42", entity.PageRequest{Size: 10})
	require.NoError(t, err)
	require.Len(t, comments, 3, "the system vote thread is left to the activity list")

	assert.Equal(t, "70001", comments[0].ID)
	assert.Equal(t, &entity.Anchor{Path: "client/retry.go", Line: 12, Side: entity.SideNew}, comments[0].Anchor)
	assert.False(t, comments[0].Resolved)
	assert.True(t, strings.HasSuffix(comments[0].URL, "/pullrequest/42?discussionId=7"), comments[0].URL)

	assert.Equal(t, "70002", comments[1].ID)
	assert.Equal(t, "70001", comments[1].ParentID)

	assert.Equal(t, "90001", comments[2].ID)
	assert.Equal(t, &entity.Anchor{Path: "client/old.go", Line: 3, Side: entity.SideOld}, comments[2].Anchor)
	assert.True(t, comments[2].Resolved)
}

func TestComments_Writes(t *testing.T) {
	thread7 := `{"id":7,"status":"active","threadContext":{"filePath":"/client/retry.go","rightFileStart":{"line":12,"offset":1}},
		"comments":[{"id":1,"content":"Cap the backoff?"}]}`
	p, f := newFake(t, map[string]http.HandlerFunc{
		"POST " + repoBase + "/pullrequests/42/threads":                jsonBody(`{"id":8,"status":"active","comments":[{"id":1,"content":"Nit"}]}`),
		"POST " + repoBase + "/pullrequests/42/threads/7/comments":     jsonBody(`{"id":3,"parentCommentId":1,"content":"Agreed"}`),
		"GET " + repoBase + "/pullrequests/42/threads/7":               jsonBody(thread7),
		"PATCH " + repoBase + "/pullrequests/42/threads/7":             jsonBody(`{}`),
		"PATCH " + repoBase + "/pullrequests/42/threads/7/comments/3":  jsonBody(`{"id":3,"parentCommentId":1,"content":"Agreed, 10s"}`),
		"DELETE " + repoBase + "/pullrequests/42/threads/7/comments/3": status(http.StatusOK, ``),
	})
	ctx := context.Background()

	c, err := p.Comments().Create(ctx, api, "42", entity.NewComment{Body: "Nit", Anchor: &entity.Anchor{Path: "client/retry.go", Line: 12, Side: entity.SideNew}})
	require.NoError(t, err)
	assert.Equal(t, "80001", c.ID)
	body := decode(t, f.one("POST "+repoBase+"/pullrequests/42/threads").Body)
	assert.Equal(t, map[string]any{
		"filePath":       "/client/retry.go",
		"rightFileStart": map[string]any{"line": float64(12), "offset": float64(1)},
		"rightFileEnd":   map[string]any{"line": float64(12), "offset": float64(1)},
	}, body["threadContext"])

	reply, err := p.Comments().Create(ctx, api, "42", entity.NewComment{Body: "Agreed", ParentID: "70001"})
	require.NoError(t, err)
	assert.Equal(t, "70003", reply.ID)
	assert.Equal(t, "70001", reply.ParentID)
	assert.Equal(t, "client/retry.go", reply.Anchor.Path, "a reply carries its thread's anchor")
	assert.Equal(t, float64(1), decode(t, f.one("POST "+repoBase+"/pullrequests/42/threads/7/comments").Body)["parentCommentId"])

	_, err = p.Comments().Update(ctx, api, "42", "70003", "Agreed, 10s")
	require.NoError(t, err)
	require.NoError(t, p.Comments().SetResolved(ctx, api, "42", "70003", true))
	assert.Equal(t, "fixed", decode(t, f.one("PATCH "+repoBase+"/pullrequests/42/threads/7").Body)["status"])
	require.NoError(t, p.Comments().Delete(ctx, api, "42", "70003"))
}

func TestSplitCommentID(t *testing.T) {
	tests := []struct {
		in              string
		thread, comment int
		wantErr         bool
	}{
		{in: "1380003", thread: 138, comment: 3},
		{in: "70001", thread: 7, comment: 1},
		{in: "138", thread: 138, comment: 1},
		{in: "0", wantErr: true},
		{in: "abc", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			th, cm, err := splitCommentID(tt.in)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []int{tt.thread, tt.comment}, []int{th, cm})
			assert.Equal(t, commentID(th, cm), commentID(tt.thread, tt.comment))
		})
	}
}

// --- commits ---

func TestCommits_ListExcludeUsesCommitsBatch(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"POST " + repoBase + "/commitsbatch": jsonBody(`{"value":[{"commitId":"1111111111111111111111111111111111111111","comment":"retry"}],"count":1}`),
	})
	commits, page, err := p.Commits().List(context.Background(), api, entity.CommitFilter{Revision: "feature/retry", Exclude: "main"}, entity.PageRequest{Size: 25})
	require.NoError(t, err)
	require.Len(t, commits, 1)
	assert.Empty(t, page.Next)

	call := f.one("POST " + repoBase + "/commitsbatch")
	assert.Equal(t, "25", call.Query.Get("$top"))
	body := decode(t, call.Body)
	assert.Equal(t, map[string]any{"version": "main", "versionType": "branch"}, body["itemVersion"])
	assert.Equal(t, map[string]any{"version": "feature/retry", "versionType": "branch"}, body["compareVersion"])
}

func TestCommits_CreatePushesAddsEditsAndDeletes(t *testing.T) {
	head := "1111111111111111111111111111111111111111"
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/refs": jsonBody(`{"value":[{"name":"refs/heads/main","objectId":"` + head + `"}]}`),
		"GET " + repoBase + "/items": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("path") == "/README.md" {
				jsonBody(`{"objectId":"ab","gitObjectType":"blob","path":"/README.md"}`)(w, r)
				return
			}
			status(http.StatusNotFound, `{"message":"TF401174: The item could not be found."}`)(w, r)
		},
		"POST " + repoBase + "/pushes":                                          status(http.StatusCreated, `{"commits":[{"commitId":"4444444444444444444444444444444444444444"}]}`),
		"GET " + repoBase + "/commits/4444444444444444444444444444444444444444": jsonBody(`{"commitId":"4444444444444444444444444444444444444444","comment":"docs"}`),
	})
	c, err := p.Commits().Create(context.Background(), api, entity.NewCommit{
		Branch: "main", Message: "docs", Author: "Ana Dev <ana@example.com>",
		Files:   []entity.FileWrite{{Path: "README.md", Content: "hi\n"}, {Path: "docs/new.md", Content: "new\n"}},
		Deletes: []string{"old.txt"},
	})
	require.NoError(t, err)
	assert.Equal(t, "4444444444444444444444444444444444444444", c.Hash)

	for _, it := range f.calls("GET " + repoBase + "/items") {
		assert.Equal(t, head, it.Query.Get("versionDescriptor.version"), "file existence is checked at the branch head")
	}
	var push struct {
		RefUpdates []adoRefUpdate `json:"refUpdates"`
		Commits    []struct {
			Comment string            `json:"comment"`
			Author  map[string]string `json:"author"`
			Changes []struct {
				ChangeType string            `json:"changeType"`
				Item       map[string]string `json:"item"`
			} `json:"changes"`
		} `json:"commits"`
	}
	require.NoError(t, json.Unmarshal([]byte(f.one("POST "+repoBase+"/pushes").Body), &push))
	assert.Equal(t, []adoRefUpdate{{Name: "refs/heads/main", OldObjectID: head}}, push.RefUpdates)
	require.Len(t, push.Commits, 1)
	assert.Equal(t, "Ana Dev", push.Commits[0].Author["name"])
	var kinds []string
	for _, ch := range push.Commits[0].Changes {
		kinds = append(kinds, ch.ChangeType+" "+ch.Item["path"])
	}
	assert.Equal(t, []string{"edit /README.md", "add /docs/new.md", "delete /old.txt"}, kinds)
}

func TestCommits_CreateOnMissingBranchNeedsParent(t *testing.T) {
	p, _ := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/refs": jsonBody(`{"value":[]}`),
	})
	_, err := p.Commits().Create(context.Background(), api, entity.NewCommit{Branch: "topic", Message: "m", Files: []entity.FileWrite{{Path: "a", Content: "b"}}})
	require.Error(t, err)
	assert.Equal(t, errorx.CodeInvalid, errorx.GetCode(err))
}

// --- content ---

func TestContent_GetFile(t *testing.T) {
	tests := []struct {
		name       string
		item       string
		blob       string
		wantErr    errorx.Code
		wantBinary bool
	}{
		{name: "text", item: `{"objectId":"ab","gitObjectType":"blob","commitId":"5555555555555555555555555555555555555555"}`, blob: "hello\n"},
		{name: "binary", item: `{"objectId":"ab","gitObjectType":"blob","commitId":"5555555555555555555555555555555555555555"}`, blob: "\x00\x01", wantBinary: true},
		{name: "directory", item: `{"objectId":"ab","gitObjectType":"tree","isFolder":true}`, wantErr: errorx.CodeInvalid},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newFake(t, map[string]http.HandlerFunc{
				"GET " + repoBase + "/items":    jsonBody(tt.item),
				"GET " + repoBase + "/blobs/ab": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(tt.blob)) },
			})
			file, err := p.Content().GetFile(context.Background(), api, "feature/retry", "/src/a.txt")
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Equal(t, tt.wantErr, errorx.GetCode(err))
				return
			}
			require.NoError(t, err)
			q := f.one("GET " + repoBase + "/items").Query
			assert.Equal(t, "/src/a.txt", q.Get("path"))
			assert.Equal(t, "feature/retry", q.Get("versionDescriptor.version"))
			assert.Equal(t, "branch", q.Get("versionDescriptor.versionType"))
			assert.Equal(t, "5555555555555555555555555555555555555555", file.Ref)
			assert.Equal(t, tt.wantBinary, file.Binary)
			if !tt.wantBinary {
				assert.Equal(t, tt.blob, file.Content)
			}
		})
	}
}

func TestContent_ListDirectoryDepth(t *testing.T) {
	p, f := newFake(t, map[string]http.HandlerFunc{
		"GET " + repoBase + "/items": jsonBody(`{"value":[
			{"path":"/src","gitObjectType":"tree","isFolder":true},
			{"path":"/src/a.go","gitObjectType":"blob"},
			{"path":"/src/pkg","gitObjectType":"tree","isFolder":true},
			{"path":"/src/pkg/b.go","gitObjectType":"blob"},
			{"path":"/src/pkg/deep/c.go","gitObjectType":"blob"},
			{"path":"/src/vendor","gitObjectType":"commit"}]}`),
	})
	entries, _, err := p.Content().ListDirectory(context.Background(), api, "", "src", 2, entity.PageRequest{Size: 10})
	require.NoError(t, err)
	assert.Equal(t, "Full", f.one("GET "+repoBase+"/items").Query.Get("recursionLevel"))
	assert.Equal(t, []*entity.TreeEntry{
		{Path: "src/a.go", Type: entity.EntryFile},
		{Path: "src/pkg", Type: entity.EntryDir},
		{Path: "src/pkg/b.go", Type: entity.EntryFile},
		{Path: "src/vendor", Type: entity.EntryLink},
	}, entries)
}

func TestContent_SearchCode(t *testing.T) {
	tests := []struct {
		name     string
		body     string
		wantHits int
		wantCode errorx.Code
	}{
		{
			name: "hits",
			body: `{"count":3,"results":[{"path":"/client/retry.go","project":{"name":"web"},"repository":{"name":"api"},
				"matches":{"content":[{"charOffset":10,"length":5},{"charOffset":40,"length":5}]}}],"infoCode":0}`,
			wantHits: 1,
		},
		{name: "still indexing", body: `{"count":0,"results":[],"infoCode":6}`, wantCode: errorx.CodeGateway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, f := newFake(t, map[string]http.HandlerFunc{
				"POST /search/acme/web/_apis/search/codesearchresults": jsonBody(tt.body),
			})
			hits, page, err := p.Content().SearchCode(context.Background(), "acme/web", "retry repo:api", entity.PageRequest{Size: 1})
			if tt.wantCode != "" {
				require.Error(t, err)
				assert.Equal(t, tt.wantCode, errorx.GetCode(err))
				assert.Contains(t, errorx.GetMessage(err), "indexing")
				return
			}
			require.NoError(t, err)
			require.Len(t, hits, tt.wantHits)
			assert.Equal(t, &entity.SearchHit{Repository: "acme/web/api", Path: "client/retry.go", MatchCount: 2}, hits[0])
			assert.Equal(t, &entity.Page{Next: "1", Total: 3}, page)
			assert.Equal(t, "retry repo:api", decode(t, f.one("POST /search/acme/web/_apis/search/codesearchresults").Body)["searchText"])
		})
	}
}
