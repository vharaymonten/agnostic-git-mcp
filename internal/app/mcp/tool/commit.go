package tool

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
)

func (h *Handler) registerCommit(r *registrar) {
	add(r, toolListCommits, "List commits",
		"List commits, newest first. Use revision for a branch's history and exclude to see only what it adds over another branch.",
		kindRead, func(ctx context.Context, in dto.ListCommitsInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.Commit.List(ctx, repo, entity.CommitFilter{Revision: in.Revision, Exclude: in.Exclude}, page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolGetCommit, "Get commit",
		"Get one commit: message, author, date and parents.",
		kindRead, func(ctx context.Context, in dto.GetCommitInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Commit.Get(ctx, repo, in.Hash)
		})

	add(r, toolGetDiff, "Get diff",
		"Unified diff of one commit, or between two refs with spec a..b. Long diffs come in slices: call again with offset = next_offset.",
		kindRead, func(ctx context.Context, in dto.GetDiffInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			d, err := h.d.Commit.Diff(ctx, repo, in.Spec, in.Path)
			if err != nil {
				return nil, err
			}
			out := h.slice(d, in.Offset)
			out.Path, out.Ref, out.Size = in.Path, in.Spec, int64(len(d))
			return out, nil
		})

	add(r, toolCreateCommit, "Create commit",
		"Commit file changes to a branch without a local clone: write full file contents and delete paths in one commit. "+
			"This is the API equivalent of a push. Destructive: needs allow_destructive.",
		kindDestructive, func(ctx context.Context, in dto.CreateCommitInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			nc := entity.NewCommit{Branch: in.Branch, Message: in.Message, Author: in.Author, Deletes: in.Deletes}
			if in.Parent != "" {
				nc.Parents = []string{in.Parent}
			}
			for _, f := range in.Files {
				nc.Files = append(nc.Files, entity.FileWrite{Path: f.Path, Content: f.Content})
			}
			return h.d.Commit.Create(ctx, repo, nc)
		})
}
