package tool

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
)

func (h *Handler) registerPullRequest(r *registrar) {
	add(r, toolListPullRequests, "List pull requests",
		"List pull requests, open by default. Filter by state, title text, source or destination branch.",
		kindRead, func(ctx context.Context, in dto.ListPullRequestsInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			f := entity.PullRequestFilter{States: in.States, Query: in.Query, SourceBranch: in.SourceBranch, DestinationBranch: in.DestinationBranch}
			items, pg, err := h.d.PullRequest.List(ctx, repo, f, page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolGetPullRequest, "Get pull request",
		"Get a pull request: title, description, state, branches, author, reviewers with their approval status.",
		kindRead, func(ctx context.Context, in dto.GetPullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.PullRequest.Get(ctx, repo, id(in.PullRequestID))
		})

	add(r, toolGetPullRequestDiff, "Get pull request diff",
		"Unified diff of a pull request, optionally one file. On large pull requests call get_pull_request_diffstat first, "+
			"then read file by file. Long diffs come in slices: call again with offset = next_offset.",
		kindRead, func(ctx context.Context, in dto.GetPullRequestDiffInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			d, err := h.d.PullRequest.Diff(ctx, repo, id(in.PullRequestID), in.Path)
			if err != nil {
				return nil, err
			}
			out := h.slice(d, in.Offset)
			out.Path, out.Size = in.Path, int64(len(d))
			return out, nil
		})

	add(r, toolGetPullRequestDiffstat, "List changed files",
		"List the files a pull request changes, with status (added, removed, modified, renamed) and line counts.",
		kindRead, func(ctx context.Context, in dto.GetPullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, err := h.d.PullRequest.DiffStat(ctx, repo, id(in.PullRequestID))
			if err != nil {
				return nil, err
			}
			return list(items, nil), nil
		})

	add(r, toolListPullRequestCommits, "List pull request commits",
		"List the commits in a pull request.",
		kindRead, func(ctx context.Context, in dto.PRPageInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.PullRequest.Commits(ctx, repo, id(in.PullRequestID), page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolListPullRequestActivity, "Pull request activity",
		"Timeline of a pull request: updates, approvals, change requests and comments.",
		kindRead, func(ctx context.Context, in dto.PRPageInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.PullRequest.Activity(ctx, repo, id(in.PullRequestID), page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolCreatePullRequest, "Create pull request",
		"Open a pull request from source_branch into destination_branch (default branch when omitted).",
		kindWrite, func(ctx context.Context, in dto.CreatePullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.PullRequest.Create(ctx, repo, entity.NewPullRequest{
				Title: in.Title, Description: in.Description, SourceBranch: in.SourceBranch,
				DestinationBranch: in.DestinationBranch, Reviewers: in.Reviewers, Draft: in.Draft,
				CloseSourceBranch: in.CloseSourceBranch,
			})
		})

	add(r, toolUpdatePullRequest, "Update pull request",
		"Change a pull request's title, description, destination branch, reviewers or draft flag. Only the fields you pass change.",
		kindWrite, func(ctx context.Context, in dto.UpdatePullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.PullRequest.Update(ctx, repo, id(in.PullRequestID), entity.PullRequestPatch{
				Title: in.Title, Description: in.Description, DestinationBranch: in.DestinationBranch,
				Reviewers: in.Reviewers, Draft: in.Draft,
			})
		})

	add(r, toolClosePullRequest, "Close pull request",
		"Close a pull request without merging: Bitbucket declines it, Azure DevOps abandons it. Pull requests cannot be deleted. "+
			"Destructive: needs allow_destructive.",
		kindDestructive, func(ctx context.Context, in dto.ClosePullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.PullRequest.Close(ctx, repo, id(in.PullRequestID), in.Message)
		})

	add(r, toolMergePullRequest, "Merge pull request",
		"Merge a pull request and wait up to the configured poll timeout. If status is pending, call again with task_id to check. "+
			"Destructive: needs allow_destructive.",
		kindDestructive, func(ctx context.Context, in dto.MergePullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.PullRequest.Merge(ctx, repo, id(in.PullRequestID), entity.MergeOptions{
				Strategy: in.Strategy, Message: in.Message, CloseSourceBranch: in.CloseSourceBranch,
			}, in.TaskID)
		})

	add(r, toolReviewPullRequest, "Review pull request",
		"Approve, unapprove, request changes or remove a change request, as the token's user.",
		kindWrite, func(ctx context.Context, in dto.ReviewPullRequestInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			if err := h.d.PullRequest.Review(ctx, repo, id(in.PullRequestID), in.Action); err != nil {
				return nil, err
			}
			return ok(in.Action + " done on pull request " + id(in.PullRequestID)), nil
		})
}
