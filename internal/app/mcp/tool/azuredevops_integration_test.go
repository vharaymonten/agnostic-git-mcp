//go:build integration

package tool_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/require"
	appmcp "github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp/tool"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/azuredevops"
	"github.com/vharaymonten/agnostic-git-mcp/internal/service"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
)

// TestIntegration_AzureDevOpsReadTools calls every read tool through MCP against live
// organizations. It only reads. For each organization it picks the first repository with
// a default branch and, when there is one, its most recent pull request. Run with
//
//	AGM_ENV_FILE=$PWD/.env AZDO_IT_ORGS=org1,org2 \
//	  go test -tags integration -run Integration -v ./internal/app/mcp/tool/
func TestIntegration_AzureDevOpsReadTools(t *testing.T) {
	orgs := os.Getenv("AZDO_IT_ORGS")
	if orgs == "" {
		t.Skip("set AZDO_IT_ORGS=org1,org2")
	}
	empty := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(empty, []byte("app: {}\n"), 0o600))
	cfg, err := configuration.Load(empty, "")
	require.NoError(t, err)
	cfg.Provider.Default = configuration.ProviderAzureDevOps
	cfg.Provider.AzureDevOps.Organizations = strings.Split(orgs, ",")
	require.NoError(t, cfg.Validate())
	require.True(t, cfg.Provider.AzureDevOps.HasCredentials())

	for _, org := range cfg.Provider.AzureDevOps.Organizations {
		t.Run(org, func(t *testing.T) {
			az := cfg.Provider.AzureDevOps
			az.Organizations = []string{org}
			domain := service.New(cfg, azuredevops.New(az, nil))
			server, _ := appmcp.NewServer(tool.New(domain, org, cfg.Limits.MaxResultChars), tool.Access{ReadOnly: true})
			ctx := context.Background()
			st, ct := mcp.NewInMemoryTransports()
			_, err := server.Connect(ctx, st, nil)
			require.NoError(t, err)
			cs, err := mcp.NewClient(&mcp.Implementation{Name: "it", Version: "0"}, nil).Connect(ctx, ct, nil)
			require.NoError(t, err)
			defer cs.Close()
			liveReadTools(t, cs)
		})
	}
}

func liveCall(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: args})
	require.NoError(t, err)
	text := res.Content[0].(*mcp.TextContent).Text
	require.False(t, res.IsError, "%s %v: %s", name, args, text)
	short := text
	if len(short) > 160 {
		short = short[:160] + "…"
	}
	t.Logf("%-27s ok  %s", name, short)
	return text
}

type liveList struct {
	Items []map[string]any `json:"items"`
}

func items(t *testing.T, text string) []map[string]any {
	t.Helper()
	var l liveList
	require.NoError(t, json.Unmarshal([]byte(text), &l))
	return l.Items
}

func liveReadTools(t *testing.T, cs *mcp.ClientSession) {
	repos := items(t, liveCall(t, cs, "list_repositories", map[string]any{"page_size": 100}))
	require.NotEmpty(t, repos)
	// Prefer a repository with pull requests, so the pull request tools run too.
	var repo, branch string
	for _, r := range repos {
		b, _ := r["default_branch"].(string)
		if b == "" {
			continue
		}
		if repo == "" {
			repo, branch = r["full_name"].(string), b
		}
		prs := items(t, liveCall(t, cs, "list_pull_requests", map[string]any{
			"repository": r["full_name"], "states": []string{"open", "merged", "closed"}, "page_size": 1,
		}))
		if len(prs) > 0 {
			repo, branch = r["full_name"].(string), b
			break
		}
	}
	require.NotEmpty(t, repo, "no repository with a default branch")
	t.Logf("using %s (%s)", repo, branch)

	liveCall(t, cs, "get_repository", map[string]any{"repository": repo})
	liveCall(t, cs, "list_branches", map[string]any{"repository": repo, "page_size": 5})
	liveCall(t, cs, "get_branch", map[string]any{"repository": repo, "branch": branch})

	commits := items(t, liveCall(t, cs, "list_commits", map[string]any{"repository": repo, "page_size": 3}))
	require.NotEmpty(t, commits)
	hash := commits[0]["hash"].(string)
	liveCall(t, cs, "get_commit", map[string]any{"repository": repo, "hash": hash})
	if parents, _ := commits[0]["parents"].([]any); len(parents) > 0 || len(commits) > 1 {
		liveCall(t, cs, "get_diff", map[string]any{"repository": repo, "spec": hash})
	}

	entries := items(t, liveCall(t, cs, "list_directory", map[string]any{"repository": repo, "depth": 2, "page_size": 50}))
	var file string
	for _, e := range entries {
		if e["type"] == "file" {
			file = e["path"].(string)
			break
		}
	}
	require.NotEmpty(t, file, "no file in the first two levels")
	liveCall(t, cs, "get_file", map[string]any{"repository": repo, "path": file})
	liveCall(t, cs, "get_file_history", map[string]any{"repository": repo, "path": file, "page_size": 3})
	ext := file[strings.LastIndex(file, "/")+1:]
	liveCall(t, cs, "search_code", map[string]any{"repository": repo, "query": ext, "mode": "path"})

	// Content search may still be indexing; report it, but it must not be a transport error.
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "search_code", Arguments: map[string]any{"query": "func"}})
	require.NoError(t, err)
	t.Logf("%-27s %v %s", "search_code (content)", map[bool]string{true: "err", false: "ok "}[res.IsError], res.Content[0].(*mcp.TextContent).Text)

	prs := items(t, liveCall(t, cs, "list_pull_requests", map[string]any{"repository": repo, "states": []string{"open", "merged", "closed"}, "page_size": 5}))
	if len(prs) == 0 {
		t.Logf("no pull requests in %s: pull request tools skipped", repo)
		return
	}
	id, _ := prs[0]["id"].(string)
	pr := map[string]any{"repository": repo, "pull_request_id": atoi(t, id)}
	liveCall(t, cs, "get_pull_request", pr)
	stat := liveCall(t, cs, "get_pull_request_diffstat", pr)
	liveCall(t, cs, "get_pull_request_diff", pr)
	if paths := items(t, stat); len(paths) > 0 {
		liveCall(t, cs, "get_pull_request_diff", map[string]any{"repository": repo, "pull_request_id": atoi(t, id), "path": paths[0]["path"]})
	}
	liveCall(t, cs, "list_pull_request_commits", pr)
	liveCall(t, cs, "list_pull_request_activity", pr)
	liveCall(t, cs, "list_pull_request_comments", pr)
}

func atoi(t *testing.T, s string) int {
	t.Helper()
	n := 0
	for _, r := range s {
		require.True(t, r >= '0' && r <= '9', "not a number: %s", s)
		n = n*10 + int(r-'0')
	}
	return n
}
