package service

import (
	"context"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// CommentService implements CommentServiceItf.
type CommentService struct {
	p     provider.ProviderItf
	pager pager
	prs   *PullRequestService
}

// NewCommentService builds the service.
func NewCommentService(p provider.ProviderItf, pg pager) *CommentService {
	return &CommentService{p: p, pager: pg, prs: NewPullRequestService(p, pg, 0)}
}

// List lists comments in creation order. Replies carry parent_id.
func (s *CommentService) List(ctx context.Context, repo entity.RepoRef, prID string, pg entity.PageRequest) ([]*entity.Comment, *entity.Page, error) {
	if err := required(fieldPullRequestID, prID); err != nil {
		return nil, nil, err
	}
	return s.p.Comments().List(ctx, repo, prID, s.pager.page(pg))
}

// Add posts a comment. A file or line anchor must name a file changed in the pull request,
// otherwise the host would accept a comment that no one can see in the diff view.
func (s *CommentService) Add(ctx context.Context, repo entity.RepoRef, prID string, in entity.NewComment) (*entity.Comment, error) {
	if err := required(fieldPullRequestID, prID); err != nil {
		return nil, err
	}
	if err := required(fieldBody, in.Body); err != nil {
		return nil, err
	}
	if in.ParentID != "" && in.Anchor != nil {
		return nil, errorx.E(errorx.CodeInvalid, errorx.Message("a reply takes its anchor from the parent; do not pass path or line"))
	}
	if in.Anchor != nil {
		if err := s.checkAnchor(ctx, repo, prID, in.Anchor); err != nil {
			return nil, err
		}
	}
	return s.p.Comments().Create(ctx, repo, prID, in)
}

func (s *CommentService) checkAnchor(ctx context.Context, repo entity.RepoRef, prID string, a *entity.Anchor) error {
	a.Path = strings.Trim(strings.TrimSpace(a.Path), "/")
	if a.Path == "" {
		return errorx.E(errorx.CodeInvalid, errorx.Message("path is required for an inline comment"))
	}
	if a.Line < 0 {
		return errorx.E(errorx.CodeInvalid, errorx.Message("line must be positive"))
	}
	switch a.Side {
	case "":
		if a.Line > 0 {
			a.Side = entity.SideNew
		}
	case entity.SideNew, entity.SideOld:
	default:
		return errorx.E(errorx.CodeInvalid, errorx.Message("side must be new or old"))
	}

	changes, err := s.prs.DiffStat(ctx, repo, prID)
	if err != nil {
		return err
	}
	for _, c := range changes {
		if c.Path == a.Path || (c.OldPath == a.Path && a.Side != entity.SideNew) {
			if a.Side == entity.SideOld && c.Status == entity.ChangeAdded {
				return errorx.E(errorx.CodeInvalid, errorx.Message(a.Path+" is a new file; use side new"))
			}
			if a.Side == entity.SideNew && c.Status == entity.ChangeRemoved {
				return errorx.E(errorx.CodeInvalid, errorx.Message(a.Path+" was deleted; use side old"))
			}
			return nil
		}
	}
	return errorx.E(errorx.CodeInvalid,
		errorx.Message(a.Path+" is not changed in pull request "+prID+"; call get_pull_request_diffstat for the changed paths"))
}

// Update edits a comment body.
func (s *CommentService) Update(ctx context.Context, repo entity.RepoRef, prID, commentID, body string) (*entity.Comment, error) {
	if err := required(fieldCommentID, commentID); err != nil {
		return nil, err
	}
	if err := required(fieldBody, body); err != nil {
		return nil, err
	}
	return s.p.Comments().Update(ctx, repo, prID, commentID, body)
}

// Delete deletes a comment.
func (s *CommentService) Delete(ctx context.Context, repo entity.RepoRef, prID, commentID string) error {
	if err := required(fieldCommentID, commentID); err != nil {
		return err
	}
	return s.p.Comments().Delete(ctx, repo, prID, commentID)
}

// Resolve resolves or reopens a comment thread.
func (s *CommentService) Resolve(ctx context.Context, repo entity.RepoRef, prID, commentID string, resolved bool) error {
	if err := required(fieldCommentID, commentID); err != nil {
		return err
	}
	return s.p.Comments().SetResolved(ctx, repo, prID, commentID, resolved)
}
