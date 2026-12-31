package tool

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

func (h *Handler) registerContent(r *registrar) {
	add(r, toolGetFile, "Read file",
		"Read a file at a branch or commit. Long files come in slices: when truncated is true, call again with offset = next_offset.",
		kindRead, func(ctx context.Context, in dto.GetFileInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			f, err := h.d.Content.GetFile(ctx, repo, in.Ref, in.Path)
			if err != nil {
				return nil, err
			}
			out := h.slice(f.Content, in.Offset)
			out.Path, out.Ref, out.Size, out.Binary = f.Path, f.Ref, f.Size, f.Binary
			return out, nil
		})

	add(r, toolListDirectory, "List directory",
		"List files and folders at a path. depth > 1 lists subfolders too.",
		kindRead, func(ctx context.Context, in dto.ListDirectoryInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.Content.ListDirectory(ctx, repo, in.Ref, in.Path, in.Depth, page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolGetFileHistory, "File history",
		"List commits that changed a file, newest first.",
		kindRead, func(ctx context.Context, in dto.GetFileHistoryInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.Content.FileHistory(ctx, repo, in.Ref, in.Path, page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolSearchCode, "Search code",
		"Search code. mode content (default) finds text inside files across a repository or a whole workspace "+
			"(only repositories the host has indexed). mode path finds files whose path contains query in one repository.",
		kindRead, func(ctx context.Context, in dto.SearchCodeInput) (any, error) {
			var repo *entity.RepoRef
			if in.Repository != "" {
				rr, err := h.repo(in.Repository)
				if err != nil {
					return nil, err
				}
				repo = &rr
			}
			switch in.Mode {
			case "", entity.SearchModeContent:
				owner := ""
				if repo == nil {
					o, err := h.owner(in.Workspace)
					if err != nil {
						return nil, err
					}
					owner = o
				}
				items, pg, err := h.d.Content.SearchCode(ctx, owner, repo, in.Query, page(in.Page))
				if err != nil {
					return nil, err
				}
				return list(items, pg), nil
			case entity.SearchModePath:
				if repo == nil {
					return nil, errorx.E(errorx.CodeInvalid, errorx.Message("path mode needs repository"))
				}
				items, pg, err := h.d.Content.FindFiles(ctx, *repo, in.Ref, in.Query, page(in.Page))
				if err != nil {
					return nil, err
				}
				return list(items, pg), nil
			default:
				return nil, errorx.E(errorx.CodeInvalid, errorx.Message("mode must be content or path"))
			}
		})
}
