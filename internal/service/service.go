package service

import (
	"context"
	"strings"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// Domain holds every service, like lion-apac's service.Domain.
type Domain struct {
	ProviderName string
	Capabilities provider.Capabilities
	Repository   RepositoryServiceItf
	Branch       BranchServiceItf
	Content      ContentServiceItf
	Commit       CommitServiceItf
	PullRequest  PullRequestServiceItf
	Comment      CommentServiceItf
}

// New wraps p with the policy guard and builds every service on top of it, so no service
// can reach the host without the read-only, destructive and allowlist checks.
func New(cfg *configuration.Schema, p provider.ProviderItf) *Domain {
	guarded := Guard(p, Policy{
		ReadOnly:         cfg.App.ReadOnly,
		AllowDestructive: cfg.App.AllowDestructive,
		AllowComments:    cfg.App.AllowComments,
		AllowRepos:       cfg.Provider.AllowRepos,
	})
	pager := pager{def: cfg.Limits.PageSize, max: cfg.Limits.MaxPageSize}
	return &Domain{
		ProviderName: p.Name(),
		Capabilities: p.Capabilities(),
		Repository:   NewRepositoryService(guarded, pager),
		Branch:       NewBranchService(guarded, pager),
		Content:      NewContentService(guarded, pager),
		Commit:       NewCommitService(guarded, pager),
		PullRequest:  NewPullRequestService(guarded, pager, cfg.Limits.MergePollTimeout),
		Comment:      NewCommentService(guarded, pager),
	}
}

// pager applies the default and maximum page size.
type pager struct{ def, max int }

func (p pager) page(pg entity.PageRequest) entity.PageRequest {
	switch {
	case pg.Size <= 0:
		pg.Size = p.def
	case pg.Size > p.max:
		pg.Size = p.max
	}
	return pg
}

func required(field, value string) error {
	if strings.TrimSpace(value) == "" {
		return errorx.E(errorx.CodeInvalid, errorx.Message(field+" is required"))
	}
	return nil
}

// sleepCtx waits d or until ctx is done. Replaced in tests.
var sleepCtx = func(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// filterDiff keeps only the file sections of a unified diff that touch path.
func filterDiff(diff, path string) string {
	path = strings.Trim(path, "/")
	if path == "" {
		return diff
	}
	var out strings.Builder
	keep := false
	for _, line := range strings.SplitAfter(diff, "\n") {
		if strings.HasPrefix(line, "diff --git ") {
			header := strings.TrimRight(line, "\n")
			keep = strings.HasSuffix(header, " b/"+path) || strings.Contains(header, " a/"+path+" ")
		}
		if keep {
			out.WriteString(line)
		}
	}
	return out.String()
}
