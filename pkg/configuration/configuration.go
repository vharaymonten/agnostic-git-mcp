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

// Bitbucket auth types.
const (
	AuthAPIToken    = "api_token"
	AuthAccessToken = "access_token"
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
	Default    string    `mapstructure:"default"`
	AllowRepos []string  `mapstructure:"allow_repos"`
	Bitbucket  Bitbucket `mapstructure:"bitbucket"`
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
			Default:    "bitbucket",
			AllowRepos: []string{"*"},
			Bitbucket: Bitbucket{
				BaseURL:  "https://api.bitbucket.org/2.0",
				AuthType: AuthAPIToken,
				Timeout:  30 * time.Second,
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
	if s.Provider.Default != "bitbucket" {
		return errorx.E(errorx.CodeConfig, errorx.Message("provider.default: only bitbucket is supported for now"))
	}
	switch s.Provider.Bitbucket.AuthType {
	case AuthAPIToken, AuthAccessToken:
	default:
		return errorx.E(errorx.CodeConfig, errorx.Message("provider.bitbucket.auth_type must be api_token or access_token"))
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
