package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/azuredevops"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider/bitbucket"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/oauthx"
)

// loginTimeout bounds how long Login waits for the browser, tokenTimeout its token request.
const (
	loginTimeout = 5 * time.Minute
	tokenTimeout = 30 * time.Second
)

// Login signs the user in to a provider in the browser and keeps the sign-in in the system
// keychain. An empty name means the configured provider.
func Login(ctx context.Context, cfg *configuration.Schema, name string, out io.Writer) error {
	oc, authEnv, authType, err := oauthFor(cfg, name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()

	show := func(u string) {
		_, _ = fmt.Fprintf(out, "Opening your browser to sign in to %s. If it does not open, go to:\n\n%s\n\n", oc.Host, u)
		_ = oauthx.OpenBrowser(u) // the printed link is the fallback
	}
	hc := &http.Client{Timeout: tokenTimeout}
	if err := oauthx.Login(ctx, oc, oauthx.NewKeyringStore(configuration.AppName), hc, show); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Signed in to %s.\n", oc.Host)
	if authType != configuration.AuthOAuth {
		_, _ = fmt.Fprintf(out, "The server still uses auth type %q. Set %s=%s to use this sign-in.\n",
			authType, authEnv, configuration.AuthOAuth)
	}
	return nil
}

// Logout removes a provider's sign-in from the system keychain.
func Logout(cfg *configuration.Schema, name string, out io.Writer) error {
	oc, _, _, err := oauthFor(cfg, name)
	if err != nil {
		return err
	}
	err = oauthx.NewKeyringStore(configuration.AppName).Delete(oc.Key)
	if errors.Is(err, oauthx.ErrNoToken) {
		_, _ = fmt.Fprintf(out, "You were not signed in to %s.\n", oc.Host)
		return nil
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Signed out of %s on this computer.\n", oc.Host)
	return nil
}

// oauthFor returns a provider's OAuth settings, and the auth type in use with the
// environment variable that sets it.
func oauthFor(cfg *configuration.Schema, name string) (oc oauthx.Config, authEnv, authType string, err error) {
	if name == "" {
		name = cfg.Provider.Default
	}
	switch name {
	case configuration.ProviderBitbucket:
		oc, err = bitbucket.OAuthConfig(cfg.Provider.Bitbucket)
		return oc, configuration.EnvBitbucketAuthType, cfg.Provider.Bitbucket.AuthType, err
	case configuration.ProviderAzureDevOps:
		oc, err = azuredevops.OAuthConfig(cfg.Provider.AzureDevOps)
		return oc, configuration.EnvAzureDevOpsAuthType, cfg.Provider.AzureDevOps.AuthType, err
	default:
		return oc, "", "", errorx.E(errorx.CodeConfig, errorx.Message("unknown provider: "+name+" (use bitbucket or azuredevops)"))
	}
}
