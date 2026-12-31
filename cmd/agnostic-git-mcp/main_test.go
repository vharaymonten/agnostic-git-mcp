package main

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

func TestErrorText(t *testing.T) {
	root := newRootCommand()
	root.SetArgs([]string{"nope"})
	tests := []struct {
		name string
		err  error
		want string
	}{
		{name: "unknown command", err: root.Execute(), want: `unknown command "nope"`},
		{name: "application error hides its cause", err: errorx.E(errors.New("raw"), errorx.CodeGateway, errorx.Message("shown")), want: "shown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := errorText(tt.err)
			assert.Contains(t, got, tt.want)
			assert.NotContains(t, got, "raw")
		})
	}
}
