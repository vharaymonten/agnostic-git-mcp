package tool

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
)

func (h *Handler) registerRepository(r *registrar) {
	add(r, toolListRepositories, "List repositories",
		"List repositories in a workspace, most recently updated first.",
		kindRead, func(ctx context.Context, in dto.ListRepositoriesInput) (any, error) {
			owner, err := h.owner(in.Workspace)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.Repository.List(ctx, owner, in.Query, page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolGetRepository, "Get repository",
		"Get a repository: description, visibility, default branch, language and URL.",
		kindRead, func(ctx context.Context, in dto.GetRepositoryInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Repository.Get(ctx, repo)
		})

	add(r, toolListBranches, "List branches",
		"List branches with their head commit, most recently updated first. is_default marks the default branch.",
		kindRead, func(ctx context.Context, in dto.ListBranchesInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.Branch.List(ctx, repo, in.Query, page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolGetBranch, "Get branch",
		"Get one branch and its head commit (hash, message, author, date).",
		kindRead, func(ctx context.Context, in dto.GetBranchInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Branch.Get(ctx, repo, in.Branch)
		})

	add(r, toolCreateBranch, "Create branch",
		"Create a branch from another branch, a commit hash, or the default branch.",
		kindWrite, func(ctx context.Context, in dto.CreateBranchInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Branch.Create(ctx, repo, in.Name, in.From)
		})

	add(r, toolDeleteBranch, "Delete branch",
		"Delete a branch. Refuses the default branch. Destructive: needs allow_destructive.",
		kindDestructive, func(ctx context.Context, in dto.DeleteBranchInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			if err := h.d.Branch.Delete(ctx, repo, in.Name); err != nil {
				return nil, err
			}
			return ok("deleted branch " + in.Name), nil
		})
}
