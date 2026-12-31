package tool

import (
	"context"

	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
)

func (h *Handler) registerComment(r *registrar) {
	add(r, toolListPullRequestComments, "List comments",
		"List a pull request's comments in creation order. anchor marks file and line comments; parent_id marks replies.",
		kindRead, func(ctx context.Context, in dto.PRPageInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			items, pg, err := h.d.Comment.List(ctx, repo, id(in.PullRequestID), page(in.Page))
			if err != nil {
				return nil, err
			}
			return list(items, pg), nil
		})

	add(r, toolAddPullRequestComment, "Comment on pull request",
		"Add a general comment to a pull request's conversation (not tied to a file).",
		kindComment, func(ctx context.Context, in dto.AddCommentInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Comment.Add(ctx, repo, id(in.PullRequestID), entity.NewComment{Body: in.Body})
		})

	add(r, toolAddInlineComment, "Comment on code",
		"Comment on a changed file, or on one line of it. side new (default) is the line number in the new version; "+
			"use side old for removed lines. Omit line to comment on the whole file.",
		kindComment, func(ctx context.Context, in dto.AddInlineCommentInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Comment.Add(ctx, repo, id(in.PullRequestID), entity.NewComment{
				Body: in.Body, Anchor: &entity.Anchor{Path: in.Path, Line: in.Line, Side: in.Side},
			})
		})

	add(r, toolReplyToComment, "Reply to comment",
		"Reply in a comment thread. The reply inherits the thread's file and line.",
		kindComment, func(ctx context.Context, in dto.ReplyInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Comment.Add(ctx, repo, id(in.PullRequestID), entity.NewComment{Body: in.Body, ParentID: id(in.CommentID)})
		})

	add(r, toolUpdateComment, "Edit comment",
		"Replace the text of a comment.",
		kindComment, func(ctx context.Context, in dto.UpdateCommentInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			return h.d.Comment.Update(ctx, repo, id(in.PullRequestID), id(in.CommentID), in.Body)
		})

	add(r, toolDeleteComment, "Delete comment",
		"Delete a comment. Destructive: needs allow_destructive.",
		kindDestructive, func(ctx context.Context, in dto.DeleteCommentInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			if err := h.d.Comment.Delete(ctx, repo, id(in.PullRequestID), id(in.CommentID)); err != nil {
				return nil, err
			}
			return ok("deleted comment " + id(in.CommentID)), nil
		})

	add(r, toolResolveComment, "Resolve comment thread",
		"Resolve a comment thread, or reopen it with resolved false.",
		kindComment, func(ctx context.Context, in dto.ResolveCommentInput) (any, error) {
			repo, err := h.repo(in.Repository)
			if err != nil {
				return nil, err
			}
			resolved := in.Resolved == nil || *in.Resolved
			if err := h.d.Comment.Resolve(ctx, repo, id(in.PullRequestID), id(in.CommentID), resolved); err != nil {
				return nil, err
			}
			if resolved {
				return ok("resolved comment " + id(in.CommentID)), nil
			}
			return ok("reopened comment " + id(in.CommentID)), nil
		})
}
