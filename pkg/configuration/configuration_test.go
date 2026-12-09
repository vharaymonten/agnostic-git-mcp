package configuration

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func env(m map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		v, ok := m[k]
		return v, ok
	}
}

func TestLoad_FileThenEnv(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	require.NoError(t, os.WriteFile(path, []byte(`
app:
  transport: http
  read_only: true
provider:
  allow_repos: ["acme/*"]
  bitbucket:
    workspace: acme
limits:
  page_size: 10
  merge_poll_timeout: 5s
`), 0o600))

	cfg, err := load(path, env(map[string]string{
		"AGM_READ_ONLY":       "false",
		"BITBUCKET_EMAIL":     "dev@example.com",
		"BITBUCKET_API_TOKEN": "tok",
	}))
	require.NoError(t, err)

	assert.Equal(t, TransportHTTP, cfg.App.Transport)
	assert.False(t, cfg.App.ReadOnly, "env false must override file true")
	assert.Equal(t, []string{"acme/*"}, cfg.Provider.AllowRepos)
	assert.Equal(t, "acme", cfg.Provider.Bitbucket.Workspace)
	assert.Equal(t, 10, cfg.Limits.PageSize)
	assert.Equal(t, 100, cfg.Limits.MaxPageSize, "unset keys keep defaults")
	assert.Equal(t, 5*time.Second, cfg.Limits.MergePollTimeout)
	assert.True(t, cfg.Provider.Bitbucket.HasCredentials())
}

func TestLoad_Errors(t *testing.T) {
	tests := []struct {
		name string
		path string
		env  map[string]string
	}{
		{name: "missing explicit file", path: "/nope/config.yaml"},
		{name: "bad bool", env: map[string]string{"AGM_READ_ONLY": "maybe"}},
		{name: "bad transport", env: map[string]string{"AGM_TRANSPORT": "grpc"}},
		{name: "bad auth type", env: map[string]string{"BITBUCKET_AUTH_TYPE": "app_password"}},
	}
	empty := filepath.Join(t.TempDir(), "empty.yaml")
	require.NoError(t, os.WriteFile(empty, []byte("app: {}\n"), 0o600))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := tt.path
			if path == "" {
				path = empty
			}
			_, err := load(path, env(tt.env))
			assert.Error(t, err)
		})
	}
}

func TestBitbucket_HasCredentials(t *testing.T) {
	tests := []struct {
		name string
		b    Bitbucket
		want bool
	}{
		{name: "api token complete", b: Bitbucket{AuthType: AuthAPIToken, Email: "e", APIToken: "t"}, want: true},
		{name: "api token without email", b: Bitbucket{AuthType: AuthAPIToken, APIToken: "t"}, want: false},
		{name: "access token", b: Bitbucket{AuthType: AuthAccessToken, AccessToken: "t"}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.b.HasCredentials())
		})
	}
}
