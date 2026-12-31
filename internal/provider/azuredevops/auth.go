package azuredevops

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/oauthx"
)

// authorizer sets the Authorization header on a request.
type authorizer interface {
	authorize(ctx context.Context, req *http.Request) error
	// invalidate drops a cached token after Azure DevOps rejected it.
	invalidate()
}

func newAuthorizer(cfg configuration.AzureDevOps, hc *http.Client) authorizer {
	switch cfg.AuthType {
	case configuration.AuthPAT:
		return patAuth{pat: cfg.PAT}
	case configuration.AuthOAuth:
		return userAuth{src: oauthx.NewSource(oauthConfig(cfg), oauthx.NewKeyringStore(configuration.AppName), hc)}
	}
	return &entraAuth{cfg: cfg, http: hc, now: time.Now}
}

// patAuth sends a personal access token as basic auth with an empty user name.
type patAuth struct{ pat string }

func (a patAuth) authorize(_ context.Context, req *http.Request) error {
	req.SetBasicAuth("", a.pat)
	return nil
}

func (patAuth) invalidate() {}

// userAuth sends the access token of the person who ran the login command.
type userAuth struct{ src *oauthx.Source }

func (a userAuth) authorize(ctx context.Context, req *http.Request) error {
	tok, err := a.src.Token(ctx)
	if err != nil {
		return err
	}
	req.Header.Set(constant.HeaderAuthorization, constant.BearerPrefix+tok)
	return nil
}

func (a userAuth) invalidate() { a.src.Invalidate() }

// entraAuth gets tokens for a Microsoft Entra ID service principal with the OAuth 2.0
// client credentials flow, and caches one until shortly before it expires.
type entraAuth struct {
	cfg  configuration.AzureDevOps
	http *http.Client
	now  func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

func (a *entraAuth) authorize(ctx context.Context, req *http.Request) error {
	tok, err := a.get(ctx)
	if err != nil {
		return err
	}
	req.Header.Set(constant.HeaderAuthorization, constant.BearerPrefix+tok)
	return nil
}

func (a *entraAuth) invalidate() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.token, a.expires = "", time.Time{}
}

// get returns the cached token or fetches a new one. The lock is held during the fetch so
// concurrent tool calls share one token request.
func (a *entraAuth) get(ctx context.Context) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.token != "" && a.now().Add(refreshBefore).Before(a.expires) {
		return a.token, nil
	}

	form := url.Values{
		"grant_type":    {grantClientCredentials},
		"client_id":     {a.cfg.ClientID},
		"client_secret": {a.cfg.ClientSecret},
		"scope":         {devOpsScope},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, entraURL(a.cfg, "token"), strings.NewReader(form.Encode()))
	if err != nil {
		return "", errorx.E(err, errorx.CodeInternal)
	}
	req.Header.Set(constant.HeaderContentType, constant.MediaTypeForm)
	req.Header.Set(constant.HeaderAccept, constant.MediaTypeJSON)

	res, err := a.http.Do(req)
	if err != nil {
		return "", errorx.E(err, errorx.CodeGateway, errorx.Message("cannot reach Microsoft Entra ID to get an Azure DevOps token"))
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxTokenResponseBytes))
	if err != nil {
		return "", errorx.E(err, errorx.CodeGateway, errorx.Message("error reading the Microsoft Entra ID token response"))
	}

	var body struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
		Error       string `json:"error"`
		Description string `json:"error_description"`
	}
	_ = json.Unmarshal(b, &body)
	if res.StatusCode != http.StatusOK || body.AccessToken == "" {
		return "", tokenError(res.StatusCode, body.Error, body.Description)
	}
	a.token = body.AccessToken
	a.expires = a.now().Add(time.Duration(body.ExpiresIn) * time.Second)
	return a.token, nil
}

// tokenError keeps the first line of Entra's description: it carries the AADSTS code that
// says what is wrong (bad secret, unknown app, wrong tenant) and never the secret itself.
func tokenError(status int, code, desc string) error {
	desc, _, _ = strings.Cut(strings.TrimSpace(desc), "\n")
	desc = strings.TrimSpace(strings.TrimSuffix(desc, "\r"))
	if len(desc) > maxAPIMessage {
		desc = desc[:maxAPIMessage] + "…"
	}
	msg := "Microsoft Entra ID refused the Azure DevOps token request"
	if desc != "" {
		msg += ": " + desc
	} else if code != "" {
		msg += ": " + code
	}
	ec := errorx.CodePermission
	if status == http.StatusTooManyRequests || status >= 500 {
		ec = errorx.CodeGateway
	}
	return errorx.E(ec, errorx.Message(msg), errorx.Fields{"status": status, "error": code})
}
