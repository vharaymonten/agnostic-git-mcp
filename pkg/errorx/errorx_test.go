package errorx

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGetCode(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want Code
	}{
		{name: "nil", err: nil, want: CodeUnknown},
		{name: "standard error", err: errors.New("boom"), want: CodeInternal},
		{name: "one layer", err: E("boom", CodeNotFound), want: CodeNotFound},
		{name: "outer code wins", err: E(E("boom", CodeNotFound), CodeConflict), want: CodeConflict},
		{name: "inner code when outer empty", err: E(E("boom", CodeGateway)), want: CodeGateway},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, GetCode(tt.err))
		})
	}
}

func TestGetMessage(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "nil", err: nil, want: ""},
		{name: "explicit message", err: E("raw body", CodeInvalid, Message("title is required")), want: "title is required"},
		{name: "inner message", err: E(E(Message("pr not found"), CodeNotFound)), want: "pr not found"},
		{name: "fallback by code hides raw error", err: E("secret upstream body", CodeGateway), want: "git host unavailable, try again later"},
		{name: "foreign error", err: errors.New("x"), want: "internal error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, GetMessage(tt.err))
		})
	}
}

func TestIs(t *testing.T) {
	err := E(E("x", CodeNotSupported), CodeInvalid)
	assert.True(t, Is(err, CodeNotSupported))
	assert.True(t, Is(err, CodeInvalid))
	assert.False(t, Is(err, CodeNotFound))
}

func TestError_Error(t *testing.T) {
	assert.Equal(t, "msg: cause", E("cause", Message("msg")).Error())
	assert.Equal(t, "msg", E(Message("msg")).Error())
	assert.Equal(t, "not_found", E(CodeNotFound).Error())
}
