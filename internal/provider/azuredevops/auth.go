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

	"agnostic-git-mcp/pkg/configuration"
	"agnostic-git-mcp/pkg/errorx"
)

// devOpsScope is the Azure DevOps resource's well-known application id, as an OAuth scope.
const devOpsScope = "499b84ac-1321-427f-aa17-267ca6975798/.default"

// refreshBefore renews a cached token this long before it expires, so a call never starts
// with a token that runs out while it is in flight.
const refreshBefore = 5 * time.Minute

// authorizer sets the Authorization header on a request.
type authorizer interface {
	authorize(ctx context.Context, req *http.Request) error
	// invalidate drops a cached token after Azure DevOps rejected it.
	invalidate()
}

func newAuthorizer(cfg configuration.AzureDevOps, hc *http.Client) authorizer {
	if cfg.AuthType == configuration.AuthPAT {
		return patAuth{pat: cfg.PAT}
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
	req.Header.Set("Authorization", "Bearer "+tok)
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
		"grant_type":    {"client_credentials"},
		"client_id":     {a.cfg.ClientID},
		"client_secret": {a.cfg.ClientSecret},
		"scope":         {devOpsScope},
	}
	u := strings.TrimRight(a.cfg.AuthorityURL, "/") + "/" + url.PathEscape(a.cfg.TenantID) + "/oauth2/v2.0/token"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, strings.NewReader(form.Encode()))
	if err != nil {
		return "", errorx.E(err, errorx.CodeInternal)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	res, err := a.http.Do(req)
	if err != nil {
		return "", errorx.E(err, errorx.CodeGateway, errorx.Message("cannot reach Microsoft Entra ID to get an Azure DevOps token"))
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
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
