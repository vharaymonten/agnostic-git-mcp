// Package configuration loads config.yaml and lets environment variables override it.
// Secrets (tokens) are read from the environment only, or from a .env file that fills in
// variables the process environment leaves unset.
package configuration

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agnostic-git-mcp/pkg/errorx"
	"github.com/spf13/viper"
	"github.com/subosito/gotenv"
)

// Transport names.
const (
	TransportStdio = "stdio"
	TransportHTTP  = "http"
)

// Provider names, the values of provider.default.
const (
	ProviderBitbucket   = "bitbucket"
	ProviderAzureDevOps = "azuredevops"
)

// Bitbucket auth types.
const (
	AuthAPIToken    = "api_token"
	AuthAccessToken = "access_token"
)

// Azure DevOps auth types.
const (
	AuthServicePrincipal = "service_principal"
	AuthPAT              = "pat"
)

// Schema is the full configuration.
type Schema struct {
	App      App      `mapstructure:"app"`
	Provider Provider `mapstructure:"provider"`
	Limits   Limits   `mapstructure:"limits"`
}

// App holds server-level settings.
type App struct {
	Name             string `mapstructure:"name"`
	Transport        string `mapstructure:"transport"`
	HTTPAddr         string `mapstructure:"http_addr"`
	ReadOnly         bool   `mapstructure:"read_only"`
	AllowDestructive bool   `mapstructure:"allow_destructive"`
	// AllowComments lets the comment tools write while ReadOnly hides every other write tool,
	// so a reviewer can comment without being able to merge, push or edit pull requests.
	AllowComments bool `mapstructure:"allow_comments"`
	Log           Log  `mapstructure:"log"`
}

// Log holds logger settings.
type Log struct {
	Level string `mapstructure:"level"`
}

// Provider holds git host settings.
type Provider struct {
	Default     string      `mapstructure:"default"`
	AllowRepos  []string    `mapstructure:"allow_repos"`
	Bitbucket   Bitbucket   `mapstructure:"bitbucket"`
	AzureDevOps AzureDevOps `mapstructure:"azuredevops"`
}

// Bitbucket holds Bitbucket Cloud settings. Email and tokens come from env only.
type Bitbucket struct {
	BaseURL     string        `mapstructure:"base_url"`
	AuthType    string        `mapstructure:"auth_type"`
	Workspace   string        `mapstructure:"workspace"`
	Timeout     time.Duration `mapstructure:"timeout"`
	Email       string        `mapstructure:"-"`
	APIToken    string        `mapstructure:"-"`
	AccessToken string        `mapstructure:"-"`
}

// AzureDevOps holds Azure DevOps Services settings. Secrets come from env only.
// Repositories are addressed as organization/project/repo.
type AzureDevOps struct {
	BaseURL      string `mapstructure:"base_url"`
	SearchURL    string `mapstructure:"search_url"`
	IdentityURL  string `mapstructure:"identity_url"`
	AuthorityURL string `mapstructure:"authority_url"`
	AuthType     string `mapstructure:"auth_type"`
	// Organizations the server may reach. Empty allows every organization the credentials
	// can open. The first one is the default for list_repositories and search_code.
	Organizations []string `mapstructure:"organizations"`
	// Project is a default project in the first organization, so a bare repo name works.
	Project string        `mapstructure:"project"`
	Timeout time.Duration `mapstructure:"timeout"`
	// TenantID, ClientID and ClientSecret are a Microsoft Entra ID service principal.
	TenantID     string `mapstructure:"-"`
	ClientID     string `mapstructure:"-"`
	ClientSecret string `mapstructure:"-"`
	PAT          string `mapstructure:"-"`
}

// Limits caps what one tool call can return. MaxResultChars stays under Claude Code's
// 50,000-character threshold, past which results are spilled to a file.
type Limits struct {
	PageSize         int           `mapstructure:"page_size"`
	MaxPageSize      int           `mapstructure:"max_page_size"`
	MaxResultChars   int           `mapstructure:"max_result_chars"`
	MergePollTimeout time.Duration `mapstructure:"merge_poll_timeout"`
}

// Default returns the built-in defaults: read-only, no destructive tools, all repos allowed.
func Default() *Schema {
	return &Schema{
		App: App{
			Name:      "agnostic-git-mcp",
			Transport: TransportStdio,
			HTTPAddr:  "127.0.0.1:8765",
			ReadOnly:  true,
			Log:       Log{Level: "info"},
		},
		Provider: Provider{
			Default:    ProviderBitbucket,
			AllowRepos: []string{"*"},
			Bitbucket: Bitbucket{
				BaseURL:  "https://api.bitbucket.org/2.0",
				AuthType: AuthAPIToken,
				Timeout:  30 * time.Second,
			},
			AzureDevOps: AzureDevOps{
				BaseURL:      "https://dev.azure.com",
				SearchURL:    "https://almsearch.dev.azure.com",
				IdentityURL:  "https://vssps.dev.azure.com",
				AuthorityURL: "https://login.microsoftonline.com",
				AuthType:     AuthServicePrincipal,
				Timeout:      30 * time.Second,
			},
		},
		Limits: Limits{
			PageSize:         25,
			MaxPageSize:      100,
			MaxResultChars:   40000,
			MergePollTimeout: 60 * time.Second,
		},
	}
}

// Load reads configuration. path may be empty: then $AGM_CONFIG, ./config.yaml and
// ~/.config/agnostic-git-mcp/config.yaml are tried, and defaults are used when none exist.
// envFile may be empty: then $AGM_ENV_FILE, ./.env and ~/.config/agnostic-git-mcp/.env are
// tried. Environment variables override file values; a .env value is used only when the
// process environment leaves that variable unset or empty.
func Load(path, envFile string) (*Schema, error) {
	lookup, err := withEnvFile(envFile, os.LookupEnv)
	if err != nil {
		return nil, err
	}
	return load(path, lookup)
}

// withEnvFile layers a .env file under lookup. Empty process values fall through to the
// file because Claude Code expands an unset ${VAR:-} in .mcp.json to "", and that must not
// hide the value the user put in .env.
func withEnvFile(path string, lookup func(string) (string, bool)) (func(string) (string, bool), error) {
	if path == "" {
		path = discoverEnvFile(lookup)
	} else if _, err := os.Stat(path); err != nil {
		return nil, errorx.E(err, errorx.CodeConfig, errorx.Message("env file not found: "+path))
	}
	if path == "" {
		return lookup, nil
	}
	file, err := gotenv.Read(path)
	if err != nil {
		return nil, errorx.E(err, errorx.CodeConfig, errorx.Message("cannot read env file "+path))
	}
	return func(key string) (string, bool) {
		if v, ok := lookup(key); ok && v != "" {
			return v, true
		}
		v, ok := file[key]
		return v, ok
	}, nil
}

func discoverEnvFile(lookup func(string) (string, bool)) string {
	if p, ok := lookup("AGM_ENV_FILE"); ok && p != "" {
		return p
	}
	candidates := []string{".env"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "agnostic-git-mcp", ".env"))
	}
	for _, c := range candidates {
		if fi, err := os.Stat(c); err == nil && !fi.IsDir() {
			return c
		}
	}
	return ""
}

func load(path string, lookup func(string) (string, bool)) (*Schema, error) {
	cfg := Default()

	if path == "" {
		path = discover(lookup)
	} else if _, err := os.Stat(path); err != nil {
		return nil, errorx.E(err, errorx.CodeConfig, errorx.Message("config file not found: "+path))
	}

	if path != "" {
		v := viper.New()
		v.SetConfigFile(path)
		if err := v.ReadInConfig(); err != nil {
			return nil, errorx.E(err, errorx.CodeConfig, errorx.Message("cannot read config file "+path))
		}
		if err := v.Unmarshal(cfg); err != nil {
			return nil, errorx.E(err, errorx.CodeConfig, errorx.Message("cannot parse config file "+path))
		}
	}

	if err := applyEnv(cfg, lookup); err != nil {
		return nil, err
	}
	return cfg, cfg.Validate()
}

func discover(lookup func(string) (string, bool)) string {
	if p, ok := lookup("AGM_CONFIG"); ok && p != "" {
		return p
	}
	candidates := []string{"config.yaml"}
	if home, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(home, ".config", "agnostic-git-mcp", "config.yaml"))
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// applyEnv maps environment variables onto the schema. Booleans are parsed explicitly
// so "false" can override a true value from the file.
func applyEnv(cfg *Schema, lookup func(string) (string, bool)) error {
	str := func(key string, dst *string) {
		if v, ok := lookup(key); ok && v != "" {
			*dst = v
		}
	}
	boolean := func(key string, dst *bool) error {
		v, ok := lookup(key)
		if !ok || v == "" {
			return nil
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			return errorx.E(err, errorx.CodeConfig, errorx.Message(key+" must be true or false"))
		}
		*dst = b
		return nil
	}

	str("AGM_TRANSPORT", &cfg.App.Transport)
	str("AGM_HTTP_ADDR", &cfg.App.HTTPAddr)
	str("AGM_LOG_LEVEL", &cfg.App.Log.Level)
	if err := boolean("AGM_READ_ONLY", &cfg.App.ReadOnly); err != nil {
		return err
	}
	if err := boolean("AGM_ALLOW_DESTRUCTIVE", &cfg.App.AllowDestructive); err != nil {
		return err
	}
	if err := boolean("AGM_ALLOW_COMMENTS", &cfg.App.AllowComments); err != nil {
		return err
	}
	if v, ok := lookup("AGM_ALLOW_REPOS"); ok && v != "" {
		cfg.Provider.AllowRepos = splitList(v)
	}
	str("AGM_PROVIDER", &cfg.Provider.Default)

	str("BITBUCKET_BASE_URL", &cfg.Provider.Bitbucket.BaseURL)
	str("BITBUCKET_AUTH_TYPE", &cfg.Provider.Bitbucket.AuthType)
	str("BITBUCKET_WORKSPACE", &cfg.Provider.Bitbucket.Workspace)
	str("BITBUCKET_EMAIL", &cfg.Provider.Bitbucket.Email)
	str("BITBUCKET_API_TOKEN", &cfg.Provider.Bitbucket.APIToken)
	str("BITBUCKET_ACCESS_TOKEN", &cfg.Provider.Bitbucket.AccessToken)

	az := &cfg.Provider.AzureDevOps
	str("AZURE_DEVOPS_BASE_URL", &az.BaseURL)
	str("AZURE_DEVOPS_AUTH_TYPE", &az.AuthType)
	if v, ok := lookup("AZURE_DEVOPS_ORGANIZATIONS"); ok && v != "" {
		az.Organizations = splitList(v)
	}
	str("AZURE_DEVOPS_PROJECT", &az.Project)
	str("AZURE_DEVOPS_PAT", &az.PAT)
	str("ENTRA_TENANT_ID", &az.TenantID)
	str("ENTRA_APPLICATION_ID", &az.ClientID)
	str("ENTRA_CLIENT_SECRET", &az.ClientSecret)
	return nil
}

// Validate checks values that would otherwise fail later and confusingly. Missing
// credentials are not an error here: the server still starts and tools report it.
func (s *Schema) Validate() error {
	switch s.App.Transport {
	case TransportStdio, TransportHTTP:
	default:
		return errorx.E(errorx.CodeConfig, errorx.Message("app.transport must be stdio or http"))
	}
	switch s.Provider.Default {
	case ProviderBitbucket:
		switch s.Provider.Bitbucket.AuthType {
		case AuthAPIToken, AuthAccessToken:
		default:
			return errorx.E(errorx.CodeConfig, errorx.Message("provider.bitbucket.auth_type must be api_token or access_token"))
		}
	case ProviderAzureDevOps:
		switch s.Provider.AzureDevOps.AuthType {
		case AuthServicePrincipal, AuthPAT:
		default:
			return errorx.E(errorx.CodeConfig, errorx.Message("provider.azuredevops.auth_type must be service_principal or pat"))
		}
		if s.Provider.AzureDevOps.Project != "" && len(s.Provider.AzureDevOps.Organizations) == 0 {
			return errorx.E(errorx.CodeConfig, errorx.Message("provider.azuredevops.project needs provider.azuredevops.organizations"))
		}
	default:
		return errorx.E(errorx.CodeConfig, errorx.Message("provider.default must be bitbucket or azuredevops"))
	}
	if s.Limits.PageSize <= 0 || s.Limits.MaxPageSize < s.Limits.PageSize {
		return errorx.E(errorx.CodeConfig, errorx.Message("limits.page_size must be > 0 and <= limits.max_page_size"))
	}
	if s.Limits.MaxResultChars < 2000 {
		return errorx.E(errorx.CodeConfig, errorx.Message("limits.max_result_chars must be at least 2000"))
	}
	return nil
}

// HasCredentials reports whether the configured Bitbucket auth type has its secrets set.
func (b Bitbucket) HasCredentials() bool {
	if b.AuthType == AuthAccessToken {
		return b.AccessToken != ""
	}
	return b.Email != "" && b.APIToken != ""
}

// HasCredentials reports whether the configured Azure DevOps auth type has its secrets set.
func (a AzureDevOps) HasCredentials() bool {
	if a.AuthType == AuthPAT {
		return a.PAT != ""
	}
	return a.TenantID != "" && a.ClientID != "" && a.ClientSecret != ""
}

// DefaultOwner is the owner a bare name resolves against: organization/project when a
// project is set, otherwise the first organization, otherwise empty.
func (a AzureDevOps) DefaultOwner() string {
	if len(a.Organizations) == 0 {
		return ""
	}
	if a.Project != "" {
		return a.Organizations[0] + "/" + a.Project
	}
	return a.Organizations[0]
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}
