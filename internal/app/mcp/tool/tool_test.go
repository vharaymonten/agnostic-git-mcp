package tool_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appmcp "github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp/tool"
	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/bitbucket"
	"github.com/vharaymonten/agnostic-git-mcp/internal/service"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
)

// session runs the whole stack (tools, services, guard, Bitbucket provider) against a fake
// Bitbucket, and returns an MCP client session connected in memory.
func session(t *testing.T, mutate func(*configuration.Schema), routes map[string]http.HandlerFunc) *mcp.ClientSession {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h, ok := routes[r.Method+" "+r.URL.EscapedPath()]; ok {
			h(w, r)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	cfg := configuration.Default()
	cfg.Provider.Bitbucket.BaseURL = srv.URL
	cfg.Provider.Bitbucket.Workspace = "acme"
	cfg.Provider.Bitbucket.Email, cfg.Provider.Bitbucket.APIToken = "dev@example.com", "tok"
	cfg.Limits.MaxResultChars = 4000
	if mutate != nil {
		mutate(cfg)
	}

	domain := service.New(cfg, bitbucket.New(cfg.Provider.Bitbucket, srv.Client()))
	access := tool.Access{ReadOnly: cfg.App.ReadOnly, AllowComments: cfg.App.AllowComments}
	server, _ := appmcp.NewServer(tool.New(domain, "acme", cfg.Limits.MaxResultChars), access)

	ctx := context.Background()
	st, ct := mcp.NewInMemoryTransports()
	_, err := server.Connect(ctx, st, nil)
	require.NoError(t, err)
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = cs.Close() })
	return cs
}

func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) (string, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	require.NotEmpty(t, res.Content)
	return res.Content[0].(*mcp.TextContent).Text, res.IsError
}

func fixture(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, _ := os.ReadFile(filepath.Join("..", "..", "..", "provider", "bitbucket", "testdata", name))
		_, _ = w.Write(b)
	}
}

func TestTools_ReadOnlyHidesWrites(t *testing.T) {
	cs := session(t, nil, nil)
	res, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)

	names := map[string]*mcp.Tool{}
	for _, tl := range res.Tools {
		names[tl.Name] = tl
	}
	assert.Len(t, names, 18)
	assert.Contains(t, names, "get_pull_request")
	assert.NotContains(t, names, "merge_pull_request")
	assert.True(t, names["get_pull_request"].Annotations.ReadOnlyHint)
}

func TestTools_WritableRegistersAll(t *testing.T) {
	cs := session(t, func(c *configuration.Schema) { c.App.ReadOnly = false }, nil)
	res, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	assert.Len(t, res.Tools, 32)
	for _, tl := range res.Tools {
		if tl.Name == "merge_pull_request" {
			require.NotNil(t, tl.Annotations.DestructiveHint)
			assert.True(t, *tl.Annotations.DestructiveHint)
		}
	}
}

func TestTools_AllowCommentsInReadOnly(t *testing.T) {
	var posted string
	cs := session(t, func(c *configuration.Schema) { c.App.AllowComments = true }, map[string]http.HandlerFunc{
		"POST /repositories/acme/api/pullrequests/42/comments": func(w http.ResponseWriter, r *http.Request) {
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			posted = string(b)
			fixture("comment_inline.json")(w, r)
		},
	})

	res, err := cs.ListTools(context.Background(), nil)
	require.NoError(t, err)
	names := map[string]bool{}
	for _, tl := range res.Tools {
		names[tl.Name] = true
	}
	assert.Len(t, names, 23)
	for _, name := range []string{"add_pull_request_comment", "add_inline_comment", "reply_to_comment", "update_comment", "resolve_comment"} {
		assert.True(t, names[name], name)
	}
	for _, name := range []string{"delete_comment", "create_pull_request", "review_pull_request", "merge_pull_request", "create_commit"} {
		assert.False(t, names[name], name)
	}

	text, isErr := call(t, cs, "reply_to_comment", map[string]any{
		"repository": "acme/api", "pull_request_id": 42, "comment_id": 7, "body": "Agreed.",
	})
	require.False(t, isErr, text)
	assert.JSONEq(t, `{"content":{"raw":"Agreed."},"parent":{"id":7}}`, posted)
}

func TestTools_GetPullRequest(t *testing.T) {
	cs := session(t, nil, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42": fixture("pullrequest.json"),
	})
	text, isErr := call(t, cs, "get_pull_request", map[string]any{"repository": "api", "pull_request_id": 42})
	require.False(t, isErr, text)

	var pr map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &pr))
	assert.Equal(t, "42", pr["id"])
	assert.Equal(t, "open", pr["state"])
}

func TestTools_ErrorsAreReadable(t *testing.T) {
	cs := session(t, func(c *configuration.Schema) { c.Provider.AllowRepos = []string{"acme/api"} }, nil)

	text, isErr := call(t, cs, "get_pull_request", map[string]any{"repository": "acme/other", "pull_request_id": 1})
	assert.True(t, isErr)
	assert.Equal(t, "permission: repository acme/other is not in the server's allow_repos list", text)

	text, isErr = call(t, cs, "get_pull_request", map[string]any{"repository": "acme/api", "pull_request_id": 99})
	assert.True(t, isErr)
	assert.Equal(t, "not_found: not found on Bitbucket: acme/api pullrequests/99", text)
}

func TestTools_DestructiveNeedsOptIn(t *testing.T) {
	cs := session(t, func(c *configuration.Schema) { c.App.ReadOnly = false }, nil)
	text, isErr := call(t, cs, "merge_pull_request", map[string]any{"repository": "acme/api", "pull_request_id": 42})
	assert.True(t, isErr)
	assert.Contains(t, text, "AGM_ALLOW_DESTRUCTIVE")
}

func TestTools_LongDiffIsSliced(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("diff --git a/big.txt b/big.txt\n")
	for i := 0; i < 2000; i++ {
		sb.WriteString("+line with \"quotes\" and tabs\t\n")
	}
	full := sb.String()
	cs := session(t, nil, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42/diff": func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(full)) },
	})

	var got strings.Builder
	offset := 0
	for i := 0; i < 100; i++ {
		text, isErr := call(t, cs, "get_pull_request_diff", map[string]any{"repository": "acme/api", "pull_request_id": 42, "offset": offset})
		require.False(t, isErr, text)
		assert.LessOrEqual(t, len(text), 4000, "every slice fits max_result_chars")

		var out dto.TextOutput
		require.NoError(t, json.Unmarshal([]byte(text), &out))
		got.WriteString(out.Content)
		if !out.Truncated {
			break
		}
		offset = out.NextOffset
	}
	assert.Equal(t, full, got.String(), "slices join back into the full diff")
}

func TestTools_InlineCommentFlow(t *testing.T) {
	var posted string
	cs := session(t, func(c *configuration.Schema) { c.App.ReadOnly = false }, map[string]http.HandlerFunc{
		"GET /repositories/acme/api/pullrequests/42/diffstat": fixture("diffstat.json"),
		"POST /repositories/acme/api/pullrequests/42/comments": func(w http.ResponseWriter, r *http.Request) {
			b := make([]byte, r.ContentLength)
			_, _ = r.Body.Read(b)
			posted = string(b)
			fixture("comment_inline.json")(w, r)
		},
	})

	text, isErr := call(t, cs, "add_inline_comment", map[string]any{
		"repository": "acme/api", "pull_request_id": 42, "path": "src/api.go", "line": 118, "body": "Use a constant here.",
	})
	require.False(t, isErr, text)
	assert.JSONEq(t, `{"content":{"raw":"Use a constant here."},"inline":{"path":"src/api.go","to":118}}`, posted)
	assert.Contains(t, text, `"anchor":{"path":"src/api.go","line":118,"side":"new"}`)

	text, isErr = call(t, cs, "add_inline_comment", map[string]any{
		"repository": "acme/api", "pull_request_id": 42, "path": "README.md", "line": 1, "body": "x",
	})
	assert.True(t, isErr)
	assert.Contains(t, text, "README.md is not changed in pull request 42")
}
