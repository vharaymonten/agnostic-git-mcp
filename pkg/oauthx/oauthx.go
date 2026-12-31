// Package oauthx signs a person in with the OAuth 2.0 authorization code flow and keeps
// their access token fresh. Login runs once in a terminal and stores a refresh token;
// Source turns that into access tokens inside the server.
package oauthx

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"golang.org/x/oauth2"
)

// OAuth error codes that mean the stored refresh token no longer works.
const (
	errInvalidGrant        = "invalid_grant"
	errInteractionRequired = "interaction_required"
)

// maxDescription caps how much of a host's error description is shown.
const maxDescription = 300

// Config describes one host's OAuth application.
type Config struct {
	// Host is the host's display name, used in messages.
	Host string
	// Key identifies the sign-in in the store. It should change with the application.
	Key string
	// LoginCommand is what to run to sign in, used in messages.
	LoginCommand string

	ClientID string
	// ClientSecret is empty for a public client.
	ClientSecret string
	AuthURL      string
	TokenURL     string
	Scopes       []string
	// AuthParams are extra query parameters for the authorization page.
	AuthParams map[string]string
	// PKCE adds a proof key, which a public client needs in place of a secret.
	PKCE bool
	// CallbackPort is the localhost port the browser returns to; 0 picks a free one, for
	// hosts that ignore the port when they match redirect URLs.
	CallbackPort int
	CallbackPath string
}

func (c Config) oauth2(redirect string) *oauth2.Config {
	// Set explicitly: auto-detection sends a second request after a failure, which could
	// spend a single-use code or refresh token.
	style := oauth2.AuthStyleInParams
	if c.ClientSecret != "" {
		style = oauth2.AuthStyleInHeader
	}
	return &oauth2.Config{
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		Endpoint:     oauth2.Endpoint{AuthURL: c.AuthURL, TokenURL: c.TokenURL, AuthStyle: style},
		RedirectURL:  redirect,
		Scopes:       c.Scopes,
	}
}

// signInError tells the user to run the login command.
func (c Config) signInError(err error, why string) error {
	return errorx.E(err, errorx.CodePermission,
		errorx.Message(why+": run `"+c.LoginCommand+"` in a terminal, then try again"))
}

// tokenError maps a failed token request to an error with a short, safe message.
func (c Config) tokenError(err error) error {
	var re *oauth2.RetrieveError
	if !errors.As(err, &re) {
		return errorx.E(err, errorx.CodeGateway, errorx.Message("cannot get an access token from "+c.Host))
	}
	if re.ErrorCode == errInvalidGrant || re.ErrorCode == errInteractionRequired {
		return c.signInError(err, "the "+c.Host+" sign-in has expired or was revoked")
	}
	code := errorx.CodePermission
	if re.Response != nil && (re.Response.StatusCode == http.StatusTooManyRequests || re.Response.StatusCode >= 500) {
		code = errorx.CodeGateway
	}
	return errorx.E(err, code, errorx.Message(c.Host+" refused the token request"+detail(re.ErrorCode, re.ErrorDescription)))
}

// detail keeps the first line of a description: later lines are trace ids.
func detail(code, desc string) string {
	desc, _, _ = strings.Cut(strings.TrimSpace(desc), "\n")
	desc = strings.TrimSpace(desc)
	if len(desc) > maxDescription {
		desc = desc[:maxDescription] + "…"
	}
	if desc == "" {
		desc = code
	}
	if desc == "" {
		return ""
	}
	return ": " + desc
}

func withClient(ctx context.Context, hc *http.Client) context.Context {
	return context.WithValue(ctx, oauth2.HTTPClient, hc)
}
