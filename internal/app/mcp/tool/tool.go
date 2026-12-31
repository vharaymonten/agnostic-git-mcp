// Package tool turns MCP tool calls into service calls, like lion-apac's http controllers.
// Handlers parse input, call one service method and shape the result; rules live in services.
package tool

import (
	"context"
	"encoding/json"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/vharaymonten/agnostic-git-mcp/internal/dto"
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/service"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/logx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/ptr"
)

// jsonOverhead is room left in a result for the JSON fields around a text slice.
const jsonOverhead = 1000

// truncationNote is room left for the note render adds when it cuts a result.
const truncationNote = 200

// Handler holds what every tool needs.
type Handler struct {
	d            *service.Domain
	defaultOwner string
	maxChars     int
}

// New builds a handler. defaultOwner is used when a repository is given without an owner.
func New(d *service.Domain, defaultOwner string, maxChars int) *Handler {
	return &Handler{d: d, defaultOwner: defaultOwner, maxChars: maxChars}
}

// Access decides which tools are registered. Write tools are left out in read-only mode,
// except the comment tools when AllowComments is set, so the model never sees a tool it cannot use.
type Access struct {
	ReadOnly      bool
	AllowComments bool
}

// Register adds every tool the access allows to s and returns their names.
func (h *Handler) Register(s *mcp.Server, access Access) []string {
	r := &registrar{s: s, h: h, access: access}
	h.registerRepository(r)
	h.registerContent(r)
	h.registerCommit(r)
	h.registerPullRequest(r)
	h.registerComment(r)
	return r.names
}

type kind int

const (
	kindRead kind = iota
	kindWrite
	kindComment
	kindDestructive
)

func (a Access) registers(k kind) bool {
	if !a.ReadOnly || k == kindRead {
		return true
	}
	return k == kindComment && a.AllowComments
}

type registrar struct {
	s      *mcp.Server
	h      *Handler
	access Access
	names  []string
}

func annotations(title string, k kind) *mcp.ToolAnnotations {
	a := &mcp.ToolAnnotations{Title: title, OpenWorldHint: ptr.Of(true)}
	switch k {
	case kindRead:
		a.ReadOnlyHint = true
	case kindWrite, kindComment:
		a.DestructiveHint = ptr.Of(false)
	case kindDestructive:
		a.DestructiveHint = ptr.Of(true)
	}
	return a
}

// add registers one typed tool. Errors become an isError result with a short message the
// model can act on; the full error goes to the stderr log.
func add[In any](r *registrar, name, title, desc string, k kind, fn func(ctx context.Context, in In) (any, error)) {
	if !r.access.registers(k) {
		return
	}
	t := &mcp.Tool{Name: name, Title: title, Description: desc, Annotations: annotations(title, k)}
	mcp.AddTool(r.s, t, func(ctx context.Context, _ *mcp.CallToolRequest, in In) (*mcp.CallToolResult, any, error) {
		ctx = logx.WithRequestID(ctx)
		start := time.Now()
		out, err := fn(ctx, in)
		if err != nil {
			logx.ERR(ctx, err, "tool."+name+": failed")
			return errorResult(err), nil, nil
		}
		logx.DBG(ctx, "tool."+name+": ok", "ms", time.Since(start).Milliseconds())
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: r.h.render(out)}}}, nil, nil
	})
	r.names = append(r.names, name)
}

func errorResult(err error) *mcp.CallToolResult {
	text := errorx.GetMessage(err)
	if code := errorx.GetCode(err); code != errorx.CodeUnknown && code != errorx.CodeInternal {
		text = string(code) + ": " + text
	}
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: text}}}
}

// render marshals out as compact JSON, cutting it at maxChars as a last resort. Lists are
// paged and long texts are sliced before this, so the cut should not normally happen.
func (h *Handler) render(out any) string {
	b, err := json.Marshal(out)
	if err != nil {
		return `{"error":"cannot encode result"}`
	}
	if len(b) <= h.maxChars {
		return string(b)
	}
	cut := h.maxChars - truncationNote
	for cut > 0 && !utf8.RuneStart(b[cut]) {
		cut--
	}
	return string(b[:cut]) + "\n…[result truncated at " + strconv.Itoa(h.maxChars) +
		" characters: use a smaller page_size or narrow the request]"
}

func (h *Handler) repo(s string) (entity.RepoRef, error) {
	return entity.ResolveRepoRef(s, h.defaultOwner, h.d.Capabilities.RepoFormat)
}

func (h *Handler) owner(s string) (string, error) {
	if s != "" {
		return s, nil
	}
	if h.defaultOwner == "" {
		return "", errorx.E(errorx.CodeInvalid, errorx.Message("workspace (owner) is required: no default owner is configured"))
	}
	return h.defaultOwner, nil
}

func page(p dto.Page) entity.PageRequest {
	return entity.PageRequest{Cursor: p.Cursor, Size: p.PageSize}
}

func list[T any](items []T, pg *entity.Page) dto.ListOutput[T] {
	out := dto.ListOutput[T]{Items: items, Count: len(items)}
	if out.Items == nil {
		out.Items = []T{}
	}
	if pg != nil {
		out.NextCursor, out.Total = pg.Next, pg.Total
	}
	return out
}

func id(n int) string { return strconv.Itoa(n) }

func ok(msg string) dto.OKOutput { return dto.OKOutput{OK: true, Message: msg} }

// slice returns the part of content starting at offset that fits in one result once JSON
// escaping is counted, cut on a UTF-8 boundary.
func (h *Handler) slice(content string, offset int) dto.TextOutput {
	if offset < 0 || offset > len(content) {
		offset = len(content)
	}
	for offset > 0 && offset < len(content) && !utf8.RuneStart(content[offset]) {
		offset--
	}
	rest := content[offset:]
	budget := h.maxChars - jsonOverhead
	n := min(len(rest), budget)
	for {
		for n > 0 && n < len(rest) && !utf8.RuneStart(rest[n]) {
			n--
		}
		enc, _ := json.Marshal(rest[:n])
		if len(enc) <= budget || n == 0 {
			break
		}
		n = n * budget / len(enc) * 95 / 100
	}
	out := dto.TextOutput{Offset: offset, Length: n, Content: rest[:n]}
	if n < len(rest) {
		out.Truncated = true
		out.NextOffset = offset + n
	}
	return out
}
