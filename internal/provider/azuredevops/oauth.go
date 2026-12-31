package azuredevops

import (
	"net/url"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/oauthx"
)

// OAuthConfig describes the Microsoft Entra ID sign-in, or says which settings are missing.
func OAuthConfig(cfg configuration.AzureDevOps) (oauthx.Config, error) {
	if cfg.TenantID == "" || cfg.ClientID == "" {
		return oauthx.Config{}, errorx.E(errorx.CodeConfig, errorx.Message(oauthHint))
	}
	return oauthConfig(cfg), nil
}

// oauthConfig leaves ClientSecret out on purpose: the app signs people in as a public
// client, and Entra ID refuses a secret from one.
func oauthConfig(cfg configuration.AzureDevOps) oauthx.Config {
	return oauthx.Config{
		Host:         "Azure DevOps",
		Key:          configuration.ProviderAzureDevOps + ":" + cfg.TenantID + ":" + cfg.ClientID,
		LoginCommand: constant.LoginCommand + " " + configuration.ProviderAzureDevOps,
		ClientID:     cfg.ClientID,
		AuthURL:      entraURL(cfg, "authorize"),
		TokenURL:     entraURL(cfg, "token"),
		Scopes:       []string{devOpsScope, scopeOfflineAccess},
		// Without this, Entra ID silently picks an account the browser already knows.
		AuthParams: map[string]string{"prompt": promptSelectAccount},
		PKCE:       true,
	}
}

func entraURL(cfg configuration.AzureDevOps, endpoint string) string {
	return strings.TrimRight(cfg.AuthorityURL, "/") + "/" + url.PathEscape(cfg.TenantID) + "/oauth2/v2.0/" + endpoint
}
