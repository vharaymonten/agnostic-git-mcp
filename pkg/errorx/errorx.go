// Package errorx is the application error type, modelled on lion-apac's errorx/v2:
// build errors with E(args...), classify them with a Code, and attach a human-readable
// Message that is safe to show to the model.
package errorx

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
)

// Code defines the kind of error, for callers that must act differently per kind.
type Code string

// Application error codes.
const (
	CodeUnknown      Code = ""              // Unclassified error.
	CodeInvalid      Code = "invalid"       // Validation failed or the host rejected the request.
	CodePermission   Code = "permission"    // Missing credentials, scope or policy permission.
	CodeNotFound     Code = "not_found"     // Entity does not exist.
	CodeConflict     Code = "conflict"      // State conflict, e.g. merge conflict or moved branch head.
	CodeGateway      Code = "gateway"       // Upstream host unavailable or rate limited.
	CodeInternal     Code = "internal"      // Bug or inconsistency in this server.
	CodeNotSupported Code = "not_supported" // The provider cannot do this operation.
	CodeConfig       Code = "config"        // Wrong configuration.
)

type (
	// Fields adds structured context to an error, for logs only.
	Fields map[string]any

	// Message is a human-readable message, safe to return to the MCP client.
	Message string

	// Op is the operation that produced the error. Filled automatically by E.
	Op string
)

// Error is the standard application error.
type Error struct {
	Err     error
	Code    Code
	Message Message
	Fields  Fields
	Op      Op
}

// Error implements the error interface.
func (e *Error) Error() string {
	parts := make([]string, 0, 2)
	if e.Message != "" {
		parts = append(parts, string(e.Message))
	}
	if e.Err != nil {
		inner := e.Err.Error()
		if inner != string(e.Message) {
			parts = append(parts, inner)
		}
	}
	if len(parts) == 0 {
		return string(e.Code)
	}
	return strings.Join(parts, ": ")
}

// Unwrap returns the wrapped error.
func (e *Error) Unwrap() error { return e.Err }

// E builds an *Error from any mix of error, string, Code, Message, Fields and Op.
// A plain string becomes the underlying error; use Message for text meant for the client.
func E(args ...any) error {
	e := &Error{Op: Op(caller())}
	for _, arg := range args {
		switch a := arg.(type) {
		case nil:
		case *Error:
			e.Err = a
		case error:
			e.Err = a
		case string:
			e.Err = errors.New(a)
		case Code:
			e.Code = a
		case Message:
			e.Message = a
		case Fields:
			if e.Fields == nil {
				e.Fields = Fields{}
			}
			for k, v := range a {
				e.Fields[k] = v
			}
		case Op:
			e.Op = a
		default:
			return fmt.Errorf("errorx.E: unknown argument type %T", arg)
		}
	}
	return e
}

// GetCode returns the outermost non-empty code in the chain, CodeInternal for foreign
// errors, or CodeUnknown for nil.
func GetCode(err error) Code {
	if err == nil {
		return CodeUnknown
	}
	for cur := err; cur != nil; cur = errors.Unwrap(cur) {
		if e, ok := cur.(*Error); ok && e.Code != "" {
			return e.Code
		}
	}
	return CodeInternal
}

// GetMessage returns the outermost client-safe Message in the chain. When none is set it
// falls back to a generic text per code, so raw upstream bodies never reach the client.
func GetMessage(err error) string {
	if err == nil {
		return ""
	}
	for cur := err; cur != nil; cur = errors.Unwrap(cur) {
		if e, ok := cur.(*Error); ok && e.Message != "" {
			return string(e.Message)
		}
	}
	switch GetCode(err) {
	case CodeInvalid:
		return "invalid request"
	case CodePermission:
		return "permission denied"
	case CodeNotFound:
		return "not found"
	case CodeConflict:
		return "conflict"
	case CodeGateway:
		return "git host unavailable, try again later"
	case CodeNotSupported:
		return "operation not supported by this provider"
	case CodeConfig:
		return "server misconfigured"
	default:
		return "internal error"
	}
}

// Is reports whether err has the given code anywhere in its chain.
func Is(err error, code Code) bool {
	for cur := err; cur != nil; cur = errors.Unwrap(cur) {
		if e, ok := cur.(*Error); ok && e.Code == code {
			return true
		}
	}
	return false
}

func caller() string {
	pc, _, _, ok := runtime.Caller(2)
	if !ok {
		return ""
	}
	fn := runtime.FuncForPC(pc)
	if fn == nil {
		return ""
	}
	name := fn.Name()
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	return name
}
