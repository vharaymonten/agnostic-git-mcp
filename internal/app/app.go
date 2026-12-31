// Package app is the composition root: it builds the provider, services, tools and server
// from configuration, like lion-apac's app.New.
package app

import (
	"context"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/app/mcp/tool"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/azuredevops"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/bitbucket"
	"github.com/vharaymonten/agnostic-git-mcp/internal/service"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/logx"
)

// System holds the running application's dependencies.
type System struct {
	Config *configuration.Schema
	Domain *service.Domain
	Server *sdk.Server
	Tools  []string
}

// New builds the system. It makes no network calls: credentials are checked on first use.
func New(ctx context.Context, cfg *configuration.Schema) (*System, error) {
	p, err := newProvider(cfg)
	if err != nil {
		return nil, err
	}
	domain := service.New(cfg, p)
	handler := tool.New(domain, defaultOwner(cfg), cfg.Limits.MaxResultChars)
	server, names := mcp.NewServer(handler, tool.Access{ReadOnly: cfg.App.ReadOnly, AllowComments: cfg.App.AllowComments})

	if !hasCredentials(cfg) {
		logx.WRN(ctx, "app.new: "+p.Name()+" credentials are not set; tools will report it until they are")
	}
	logx.INF(ctx, "app.new: ready",
		"provider", p.Name(), "tools", len(names),
		"read_only", cfg.App.ReadOnly, "allow_destructive", cfg.App.AllowDestructive, "allow_comments", cfg.App.AllowComments,
		"allow_repos", cfg.Provider.AllowRepos)

	return &System{Config: cfg, Domain: domain, Server: server, Tools: names}, nil
}

// Run serves the configured transport until ctx ends.
func (s *System) Run(ctx context.Context) error {
	if s.Config.App.Transport == configuration.TransportHTTP {
		return mcp.RunHTTP(ctx, s.Server, s.Config.App.HTTPAddr)
	}
	return mcp.RunStdio(ctx, s.Server)
}

// newProvider picks the git host, like lion-apac picks a region implementation.
func newProvider(cfg *configuration.Schema) (provider.ProviderItf, error) {
	switch cfg.Provider.Default {
	case configuration.ProviderBitbucket:
		return bitbucket.New(cfg.Provider.Bitbucket, nil), nil
	case configuration.ProviderAzureDevOps:
		return azuredevops.New(cfg.Provider.AzureDevOps, nil), nil
	default:
		return nil, errorx.E(errorx.CodeConfig, errorx.Message("unknown provider: "+cfg.Provider.Default))
	}
}

// defaultOwner is what a bare repository name, list_repositories and search_code fall
// back to: the Bitbucket workspace, or the first Azure DevOps organization (and project).
func defaultOwner(cfg *configuration.Schema) string {
	switch cfg.Provider.Default {
	case configuration.ProviderBitbucket:
		return cfg.Provider.Bitbucket.Workspace
	case configuration.ProviderAzureDevOps:
		return cfg.Provider.AzureDevOps.DefaultOwner()
	}
	return ""
}

func hasCredentials(cfg *configuration.Schema) bool {
	if cfg.Provider.Default == configuration.ProviderAzureDevOps {
		return cfg.Provider.AzureDevOps.HasCredentials()
	}
	return cfg.Provider.Bitbucket.HasCredentials()
}
