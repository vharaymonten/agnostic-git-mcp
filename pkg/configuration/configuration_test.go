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
		"AGM_ALLOW_COMMENTS":  "true",
		"BITBUCKET_EMAIL":     "dev@example.com",
		"BITBUCKET_API_TOKEN": "tok",
	}))
	require.NoError(t, err)

	assert.Equal(t, TransportHTTP, cfg.App.Transport)
	assert.False(t, cfg.App.ReadOnly, "env false must override file true")
	assert.True(t, cfg.App.AllowComments)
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

func TestLoad_AzureDevOps(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty.yaml")
	require.NoError(t, os.WriteFile(empty, []byte("app: {}\n"), 0o600))
	cfg, err := load(empty, env(map[string]string{
		"AGM_PROVIDER":               "azuredevops",
		"AZURE_DEVOPS_ORGANIZATIONS": "contoso, other ",
		"AZURE_DEVOPS_PROJECT":       "web",
		"ENTRA_TENANT_ID":            "tenant",
		"ENTRA_APPLICATION_ID":       "app",
		"ENTRA_CLIENT_SECRET":        "secret",
	}))
	require.NoError(t, err)
	az := cfg.Provider.AzureDevOps
	assert.Equal(t, []string{"contoso", "other"}, az.Organizations)
	assert.Equal(t, AuthServicePrincipal, az.AuthType)
	assert.Equal(t, "https://dev.azure.com", az.BaseURL)
	assert.True(t, az.HasCredentials())
	assert.Equal(t, "contoso/web", az.DefaultOwner())
}

func TestAzureDevOps_Validate(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr bool
	}{
		{name: "pat", env: map[string]string{"AGM_PROVIDER": "azuredevops", "AZURE_DEVOPS_AUTH_TYPE": "pat"}},
		{name: "bad auth type", env: map[string]string{"AGM_PROVIDER": "azuredevops", "AZURE_DEVOPS_AUTH_TYPE": "password"}, wantErr: true},
		{name: "project without organization", env: map[string]string{"AGM_PROVIDER": "azuredevops", "AZURE_DEVOPS_PROJECT": "web"}, wantErr: true},
		{name: "unknown provider", env: map[string]string{"AGM_PROVIDER": "gitea"}, wantErr: true},
	}
	empty := filepath.Join(t.TempDir(), "empty.yaml")
	require.NoError(t, os.WriteFile(empty, []byte("app: {}\n"), 0o600))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := load(empty, env(tt.env))
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

func TestAzureDevOps_HasCredentials(t *testing.T) {
	tests := []struct {
		name string
		a    AzureDevOps
		want bool
	}{
		{name: "service principal complete", a: AzureDevOps{AuthType: AuthServicePrincipal, TenantID: "t", ClientID: "c", ClientSecret: "s"}, want: true},
		{name: "service principal without secret", a: AzureDevOps{AuthType: AuthServicePrincipal, TenantID: "t", ClientID: "c"}, want: false},
		{name: "pat", a: AzureDevOps{AuthType: AuthPAT, PAT: "p"}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, tt.a.HasCredentials())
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

func TestWithEnvFile(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "test.env")
	require.NoError(t, os.WriteFile(envPath, []byte(
		"BITBUCKET_EMAIL=file@example.com\nBITBUCKET_API_TOKEN=file-tok\nBITBUCKET_WORKSPACE=filews\n"), 0o600))

	tests := []struct {
		name    string
		path    string
		env     map[string]string
		key     string
		want    string
		wantOK  bool
		wantErr bool
	}{
		{name: "file fills unset var", path: envPath, key: "BITBUCKET_API_TOKEN", want: "file-tok", wantOK: true},
		{name: "process env wins", path: envPath, env: map[string]string{"BITBUCKET_WORKSPACE": "procws"}, key: "BITBUCKET_WORKSPACE", want: "procws", wantOK: true},
		{name: "empty process value falls through", path: envPath, env: map[string]string{"BITBUCKET_EMAIL": ""}, key: "BITBUCKET_EMAIL", want: "file@example.com", wantOK: true},
		{name: "AGM_ENV_FILE is discovered", env: map[string]string{"AGM_ENV_FILE": envPath}, key: "BITBUCKET_WORKSPACE", want: "filews", wantOK: true},
		{name: "unknown key", path: envPath, key: "NOPE"},
		{name: "missing explicit file", path: filepath.Join(dir, "missing.env"), wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookup, err := withEnvFile(tt.path, env(tt.env))
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			got, ok := lookup(tt.key)
			assert.Equal(t, tt.wantOK, ok)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestValidate_OAuthNeedsStdio(t *testing.T) {
	tests := []struct {
		name      string
		provider  string
		transport string
		wantErr   bool
	}{
		{name: "bitbucket stdio", provider: ProviderBitbucket, transport: TransportStdio},
		{name: "bitbucket http", provider: ProviderBitbucket, transport: TransportHTTP, wantErr: true},
		{name: "azure stdio", provider: ProviderAzureDevOps, transport: TransportStdio},
		{name: "azure http", provider: ProviderAzureDevOps, transport: TransportHTTP, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := Default()
			cfg.App.Transport, cfg.Provider.Default = tt.transport, tt.provider
			cfg.Provider.Bitbucket.AuthType, cfg.Provider.AzureDevOps.AuthType = AuthOAuth, AuthOAuth
			assert.Equal(t, tt.wantErr, cfg.Validate() != nil)
		})
	}
}
