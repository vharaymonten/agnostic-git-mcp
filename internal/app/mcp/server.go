// Package mcp wires the tool handlers into an MCP server and runs it over stdio or
// streamable HTTP.
package mcp

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp/tool"
	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/logx"
)

// HTTP transport paths and timeouts.
const (
	pathMCP           = "/mcp"
	pathHealth        = "/healthz"
	readHeaderTimeout = 10 * time.Second
	shutdownTimeout   = 10 * time.Second
)

const instructions = `Tools for git hosting (Bitbucket and Azure DevOps today; GitHub and GitLab later) with one neutral vocabulary.
- repository is owner/repo: workspace/repo on Bitbucket, organization/project/repo on Azure DevOps; a bare name uses the configured default owner.
- Lists are paged: pass next_cursor back as cursor. Long files and diffs are sliced: pass next_offset back as offset.
- Review a large pull request with get_pull_request_diffstat first, then get_pull_request_diff per path.
- Inline comments must target a changed file; side new is the line in the new version.
- Pull requests cannot be deleted: close_pull_request declines them on Bitbucket and abandons them on Azure DevOps. There is no git push: create_commit writes files as a new commit.
- Write and destructive tools may be disabled by the server's read_only and allow_destructive settings; allow_comments keeps the comment tools on in read-only mode.`

// NewServer builds the MCP server with every tool registered.
func NewServer(h *tool.Handler, access tool.Access) (*sdk.Server, []string) {
	s := sdk.NewServer(&sdk.Implementation{
		Name:    constant.ServerName,
		Title:   constant.ServerTitle,
		Version: constant.Version,
	}, &sdk.ServerOptions{
		Instructions: instructions,
		Logger:       slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn})),
	})
	names := h.Register(s, access)
	return s, names
}

// RunStdio serves one client over stdin/stdout until it disconnects or ctx ends.
func RunStdio(ctx context.Context, s *sdk.Server) error {
	err := s.Run(ctx, &sdk.StdioTransport{})
	if err != nil && ctx.Err() != nil {
		return nil
	}
	return err
}

// RunHTTP serves streamable HTTP on addr at /mcp until ctx ends.
func RunHTTP(ctx context.Context, s *sdk.Server, addr string) error {
	mux := http.NewServeMux()
	mux.Handle(pathMCP, sdk.NewStreamableHTTPHandler(func(*http.Request) *sdk.Server { return s }, nil))
	mux.HandleFunc(pathHealth, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	})
	srv := &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: readHeaderTimeout}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	logx.INF(ctx, "mcp.http: listening", "addr", "http://"+addr+pathMCP)

	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
