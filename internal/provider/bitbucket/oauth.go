package bitbucket

import (
	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/oauthx"
)

// OAuthConfig describes the Bitbucket sign-in, or says which settings are missing.
func OAuthConfig(cfg configuration.Bitbucket) (oauthx.Config, error) {
	if cfg.OAuthClientID == "" || cfg.OAuthClientSecret == "" {
		return oauthx.Config{}, errorx.E(errorx.CodeConfig, errorx.Message(oauthHint))
	}
	return oauthConfig(cfg), nil
}

// oauthConfig has no scopes: Bitbucket takes them from the consumer, not the request. The
// port is fixed because the callback must match the URL registered on the consumer.
func oauthConfig(cfg configuration.Bitbucket) oauthx.Config {
	return oauthx.Config{
		Host:         "Bitbucket",
		Key:          configuration.ProviderBitbucket + ":" + cfg.OAuthClientID,
		LoginCommand: constant.LoginCommand + " " + configuration.ProviderBitbucket,
		ClientID:     cfg.OAuthClientID,
		ClientSecret: cfg.OAuthClientSecret,
		AuthURL:      cfg.OAuthURL + "/authorize",
		TokenURL:     cfg.OAuthURL + "/access_token",
		CallbackPort: oauthCallbackPort,
		CallbackPath: oauthCallbackPath,
	}
}
