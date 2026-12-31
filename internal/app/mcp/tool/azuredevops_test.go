package tool_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appmcp "github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp/tool"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/azuredevops"
	"github.com/vharaymonten/agnostic-git-mcp/internal/service"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
)

const (
	adoRepo = "/acme/web/_apis/git/repositories/api"
	adoMe   = "e5e5e5e5-0000-4000-8000-000000000005"
	headSHA = "1111111111111111111111111111111111111111"
	mainSHA = "2222222222222222222222222222222222222222"
)

// fakeAzureDevOps answers every endpoint the Azure DevOps provider uses, for repository
// acme/web/api, and records what it was sent.
type fakeAzureDevOps struct {
	mu   sync.Mutex
	seen []string // "METHOD /path"
	body map[string]string
}

func adoFixture(name string) string {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "provider", "azuredevops", "testdata", name))
	if err != nil {
		panic(err)
	}
	return string(b)
}

var adoRefs = []string{"refs/heads/main", "refs/heads/feature/retry", "refs/heads/topic"}

var adoBlobs = map[string]string{
	"aa01": "package client\n\nconst retries = 1\n",
	"aa02": "package client\n\nconst retries = 3\n",
	"bb01": "package client\n\nfunc backoff() {}\n",
	"cc01": "package client\n",
	"dd01": "# Guide\n",
	"ff01": "# api\n",
}

func (f *fakeAzureDevOps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	key := r.Method + " " + r.URL.EscapedPath()
	f.mu.Lock()
	f.seen = append(f.seen, key)
	f.body[key] = string(b)
	f.mu.Unlock()

	write := func(s string) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(s))
	}
	q := r.URL.Query()
	p := r.URL.EscapedPath()
	commit := `{"commitId":"` + headSHA + `","author":{"name":"Ana Dev","email":"ana@example.com","date":"2026-03-02T09:00:00Z"},` +
		`"comment":"retry","parents":["` + mainSHA + `"]}`

	switch {
	case key == "POST /login/tenant/oauth2/v2.0/token":
		write(`{"access_token":"tok","expires_in":3600}`)
	case key == "GET /acme/_apis/connectionData":
		write(`{"authenticatedUser":{"id":"` + adoMe + `"}}`)
	case key == "GET /vssps/acme/_apis/identities":
		write(`{"value":[{"id":"b2b2b2b2-0000-4000-8000-000000000002"}],"count":1}`)
	case key == "POST /search/acme/_apis/search/codesearchresults", key == "POST /search/acme/web/_apis/search/codesearchresults":
		write(`{"count":1,"results":[{"path":"/client/retry.go","project":{"name":"web"},"repository":{"name":"api"},"matches":{"content":[{"charOffset":1,"length":5}]}}]}`)
	case key == "GET /acme/_apis/git/repositories":
		write(adoFixture("repositories.json"))
	case key == "GET "+adoRepo:
		write(`{"name":"api","defaultBranch":"refs/heads/main","webUrl":"https://dev.azure.com/acme/web/_git/api","project":{"name":"web","visibility":"private"}}`)

	case key == "GET "+adoRepo+"/refs":
		var vals []string
		for _, ref := range adoRefs {
			if strings.HasPrefix(ref, "refs/"+q.Get("filter")) && strings.Contains(ref, q.Get("filterContains")) {
				sha := headSHA
				if ref == "refs/heads/main" {
					sha = mainSHA
				}
				vals = append(vals, `{"name":"`+ref+`","objectId":"`+sha+`"}`)
			}
		}
		write(`{"value":[` + strings.Join(vals, ",") + `]}`)
	case key == "POST "+adoRepo+"/refs":
		write(`{"value":[{"success":true,"updateStatus":"succeeded"}]}`)
	case key == "GET "+adoRepo+"/commits", key == "POST "+adoRepo+"/commitsbatch", key == "GET "+adoRepo+"/pullrequests/42/commits":
		write(`{"value":[` + commit + `],"count":1}`)
	case strings.HasPrefix(key, "GET "+adoRepo+"/commits/"):
		write(commit)
	case key == "GET "+adoRepo+"/diffs/commits":
		write(adoFixture("diffs.json"))
	case strings.HasPrefix(key, "GET "+adoRepo+"/blobs/"):
		_, _ = w.Write([]byte(adoBlobs[p[strings.LastIndex(p, "/")+1:]]))
	case key == "GET "+adoRepo+"/items" && q.Get("scopePath") != "":
		write(`{"value":[{"path":"/","gitObjectType":"tree","isFolder":true},{"path":"/README.md","gitObjectType":"blob"},` +
			`{"path":"/client","gitObjectType":"tree","isFolder":true},{"path":"/client/retry.go","gitObjectType":"blob"}]}`)
	case key == "GET "+adoRepo+"/items":
		if q.Get("path") == "/README.md" {
			write(`{"objectId":"ff01","gitObjectType":"blob","commitId":"` + headSHA + `","path":"/README.md"}`)
			return
		}
		w.WriteHeader(http.StatusNotFound)
		write(`{"message":"TF401174: The item could not be found."}`)
	case key == "POST "+adoRepo+"/pushes":
		w.WriteHeader(http.StatusCreated)
		write(`{"commits":[{"commitId":"` + headSHA + `"}]}`)

	case key == "GET "+adoRepo+"/pullrequests":
		write(`{"value":[` + adoFixture("pullrequest.json") + `],"count":1}`)
	case key == "POST "+adoRepo+"/pullrequests", key == "PATCH "+adoRepo+"/pullrequests/43":
		write(strings.Replace(adoFixture("pullrequest.json"), `"pullRequestId": 42`, `"pullRequestId": 43`, 1))
	case key == "GET "+adoRepo+"/pullrequests/42":
		write(adoFixture("pullrequest.json"))
	case key == "PATCH "+adoRepo+"/pullrequests/42":
		var patch map[string]any
		_ = json.Unmarshal(b, &patch)
		pr := adoFixture("pullrequest.json")
		switch patch["status"] {
		case "completed":
			pr = strings.Replace(pr, `"status": "active"`, `"status": "completed"`, 1)
		case "abandoned":
			pr = strings.Replace(pr, `"status": "active"`, `"status": "abandoned"`, 1)
		}
		write(pr)
	case key == "POST "+adoRepo+"/pullrequests/42/reviewers",
		strings.HasPrefix(key, "DELETE "+adoRepo+"/pullrequests/42/reviewers/"),
		key == "PUT "+adoRepo+"/pullrequests/42/reviewers/"+adoMe:
		write(`{}`)

	case key == "GET "+adoRepo+"/pullrequests/42/threads":
		write(adoFixture("threads.json"))
	case key == "POST "+adoRepo+"/pullrequests/42/threads":
		write(`{"id":8,"status":"active","comments":[{"id":1,"content":"posted"}]}`)
	case key == "GET "+adoRepo+"/pullrequests/42/threads/7":
		write(`{"id":7,"status":"active","threadContext":{"filePath":"/client/retry.go","rightFileStart":{"line":3,"offset":1}},"comments":[{"id":1,"content":"Cap?"}]}`)
	case key == "POST "+adoRepo+"/pullrequests/42/threads/7/comments", key == "PATCH "+adoRepo+"/pullrequests/42/threads/7/comments/1":
		write(`{"id":2,"parentCommentId":1,"content":"reply"}`)
	case key == "PATCH "+adoRepo+"/pullrequests/42/threads/7", key == "DELETE "+adoRepo+"/pullrequests/42/threads/7/comments/1":
		write(`{}`)
	default:
		w.WriteHeader(http.StatusNotFound)
		write(`{"message":"no fake route for ` + key + `"}`)
	}
}

func (f *fakeAzureDevOps) sent(key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.body[key]
}

// adoSession runs the whole stack with the Azure DevOps provider, writable and with
// destructive tools allowed, so every tool is registered.
func adoSession(t *testing.T) (*mcp.ClientSession, *fakeAzureDevOps) {
	t.Helper()
	fake := &fakeAzureDevOps{body: map[string]string{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)

	cfg := configuration.Default()
	cfg.App.ReadOnly, cfg.App.AllowDestructive = false, true
	cfg.Provider.Default = configuration.ProviderAzureDevOps
	cfg.Provider.AllowRepos = []string{"acme/*/*"}
	az := &cfg.Provider.AzureDevOps
	az.BaseURL, az.SearchURL, az.IdentityURL, az.AuthorityURL = srv.URL, srv.URL+"/search", srv.URL+"/vssps", srv.URL+"/login"
	az.Organizations = []string{"acme"}
	az.TenantID, az.ClientID, az.ClientSecret = "tenant", "app", "secret"
	require.NoError(t, cfg.Validate())

	domain := service.New(cfg, azuredevops.New(*az, srv.Client()))
	server, _ := appmcp.NewServer(tool.New(domain, az.DefaultOwner(), cfg.Limits.MaxResultChars), tool.Access{})

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	_, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs, fake
}

// TestAzureDevOps_EveryTool calls each of the 32 tools once through MCP and checks that it
// succeeds and returns what the fake host holds.
func TestAzureDevOps_EveryTool(t *testing.T) {
	cs, fake := adoSession(t)
	repo := "acme/web/api"
	pr := map[string]any{"repository": repo, "pull_request_id": 42}
	with := func(base map[string]any, kv ...any) map[string]any {
		out := map[string]any{}
		for k, v := range base {
			out[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			out[kv[i].(string)] = kv[i+1]
		}
		return out
	}

	tests := []struct {
		tool string
		args map[string]any
		want string // a fragment the result must contain
	}{
		{"list_repositories", map[string]any{}, `"full_name":"acme/web/api"`},
		{"get_repository", map[string]any{"repository": repo}, `"default_branch":"main"`},
		{"get_repository", map[string]any{"repository": "web/api"}, `"full_name":"acme/web/api"`},
		{"list_branches", map[string]any{"repository": repo}, `"is_default":true`},
		{"get_branch", map[string]any{"repository": repo, "branch": "feature/retry"}, `"message":"retry"`},
		{"create_branch", map[string]any{"repository": repo, "name": "topic", "from": "main"}, `"name":"topic"`},
		{"delete_branch", map[string]any{"repository": repo, "name": "topic"}, `deleted branch topic`},
		{"get_file", map[string]any{"repository": repo, "path": "README.md"}, `"content":"# api\n"`},
		{"list_directory", map[string]any{"repository": repo}, `"path":"README.md"`},
		{"get_file_history", map[string]any{"repository": repo, "path": "README.md"}, headSHA},
		{"search_code", map[string]any{"query": "retry"}, `"repository":"acme/web/api"`},
		{"search_code", map[string]any{"repository": repo, "query": "retry"}, `"path":"client/retry.go"`},
		{"search_code", map[string]any{"repository": repo, "query": "retry", "mode": "path"}, `"path":"client/retry.go"`},
		{"list_commits", map[string]any{"repository": repo, "revision": "feature/retry", "exclude": "main"}, headSHA},
		{"get_commit", map[string]any{"repository": repo, "hash": headSHA}, `"author":"Ana Dev \u003cana@example.com\u003e"`},
		{"get_diff", map[string]any{"repository": repo, "spec": headSHA}, `+const retries = 3`},
		{"get_diff", map[string]any{"repository": repo, "spec": "feature/retry..main", "path": "client/old.go"}, `-package client`},
		{"create_commit", map[string]any{"repository": repo, "branch": "main", "message": "docs",
			"files": []map[string]any{{"path": "README.md", "content": "# api v2\n"}}}, headSHA},
		{"list_pull_requests", map[string]any{"repository": repo}, `"id":"42"`},
		{"get_pull_request", pr, `"title":"Add retry to the client"`},
		{"get_pull_request_diff", pr, `diff --git a/client/retry.go b/client/retry.go`},
		{"get_pull_request_diffstat", pr, `"lines_added":3`},
		{"list_pull_request_commits", pr, headSHA},
		{"list_pull_request_activity", pr, `"type":"vote"`},
		{"create_pull_request", map[string]any{"repository": repo, "title": "Retry", "source_branch": "feature/retry",
			"reviewers": []string{"bo@example.com"}, "close_source_branch": true}, `"id":"43"`},
		{"update_pull_request", with(pr, "title", "Retry v2", "reviewers", []string{"b2b2b2b2-0000-4000-8000-000000000002"}), `"id":"42"`},
		{"review_pull_request", with(pr, "action", "approve"), `approve done`},
		{"merge_pull_request", with(pr, "strategy", "squash"), `"status":"merged"`},
		{"close_pull_request", with(pr, "message", "superseded"), `"state":"closed"`},
		{"list_pull_request_comments", pr, `"id":"70001"`},
		{"add_pull_request_comment", with(pr, "body", "LGTM"), `"id":"80001"`},
		{"add_inline_comment", with(pr, "path", "client/retry.go", "line", 3, "body", "nit"), `"id":"80001"`},
		{"reply_to_comment", with(pr, "comment_id", 70001, "body", "reply"), `"parent_id":"70001"`},
		{"update_comment", with(pr, "comment_id", 70001, "body", "edited"), `"id":"70002"`},
		{"resolve_comment", with(pr, "comment_id", 70001), `resolved comment 70001`},
		{"delete_comment", with(pr, "comment_id", 70001), `deleted comment 70001`},
	}

	called := map[string]bool{}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			text, isErr := call(t, cs, tt.tool, tt.args)
			require.False(t, isErr, "%s failed: %s", tt.tool, text)
			assert.Contains(t, text, tt.want)
			called[tt.tool] = true
		})
	}

	res, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	for _, tl := range res.Tools {
		assert.True(t, called[tl.Name], "tool %s has no case in this test", tl.Name)
	}

	// Spot-check what reached the host.
	assert.Contains(t, fake.sent("POST "+adoRepo+"/pushes"), `"changeType":"edit"`)
	assert.Contains(t, fake.sent("POST "+adoRepo+"/pullrequests/42/threads"), `"rightFileStart":{"line":3,"offset":1}`)
	assert.Contains(t, fake.sent("PUT "+adoRepo+"/pullrequests/42/reviewers/"+adoMe), `"vote":10`)
	assert.Contains(t, fake.sent("PATCH "+adoRepo+"/pullrequests/42/threads/7"), `"status":"fixed"`)
}

func TestAzureDevOps_GuardAndAddressing(t *testing.T) {
	cs, _ := adoSession(t)
	tests := []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{"repo outside the allowlist", "get_repository", map[string]any{"repository": "other/web/api"}, "allow_repos"},
		{"short name expands to a project that does not exist", "get_repository", map[string]any{"repository": "other/api"}, "not found"},
		{"too many parts", "get_repository", map[string]any{"repository": "a/b/c/d"}, "repository must be organization/project/repo"},
		{"inline comment on an unchanged file", "add_inline_comment",
			map[string]any{"repository": "acme/web/api", "pull_request_id": 42, "path": "nope.go", "line": 1, "body": "x"}, "not changed"},
		{"unsupported merge strategy", "merge_pull_request",
			map[string]any{"repository": "acme/web/api", "pull_request_id": 42, "strategy": "octopus"}, "not supported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, isErr := call(t, cs, tt.tool, tt.args)
			assert.True(t, isErr, text)
			assert.Contains(t, text, tt.want)
		})
	}
}
