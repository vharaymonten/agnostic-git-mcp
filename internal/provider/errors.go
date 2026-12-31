package provider

import (
	"net/http"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// ErrNotSupported builds the error a provider returns for an operation its host lacks.
// The hint tells the model what to do instead.
func ErrNotSupported(hint string) error {
	return errorx.E(errorx.CodeNotSupported, errorx.Message(hint))
}

// CodeFromStatus maps an HTTP status from any host to an errorx code.
func CodeFromStatus(status int) errorx.Code {
	switch {
	case status == http.StatusBadRequest, status == http.StatusUnprocessableEntity:
		return errorx.CodeInvalid
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return errorx.CodePermission
	case status == http.StatusNotFound:
		return errorx.CodeNotFound
	case status == http.StatusConflict:
		return errorx.CodeConflict
	case status == http.StatusTooManyRequests, status >= 500:
		return errorx.CodeGateway
	default:
		return errorx.CodeInternal
	}
}
