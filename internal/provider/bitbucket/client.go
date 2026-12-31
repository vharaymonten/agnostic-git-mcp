// Package bitbucket implements provider.ProviderItf on the Bitbucket Cloud REST API 2.0,
// called directly with net/http. No Bitbucket SDK is used.
package bitbucket

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/internal/constant"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/oauthx"
)

// Client is a minimal Bitbucket REST client: auth, retries, error mapping and pagination.
type Client struct {
	baseURL string
	cfg     configuration.Bitbucket
	http    *http.Client
	oauth   *oauthx.Source // used by auth type oauth only
	sleep   func(context.Context, time.Duration)
}

// NewClient builds a client. It makes no network calls, so server startup stays fast.
func NewClient(cfg configuration.Bitbucket, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: cfg.Timeout}
	}
	return &Client{
		baseURL: strings.TrimRight(cfg.BaseURL, "/"),
		cfg:     cfg,
		http:    hc,
		oauth:   oauthx.NewSource(oauthConfig(cfg), oauthx.NewKeyringStore(configuration.AppName), hc),
		sleep:   sleepCtx,
	}
}

// request describes one API call. path is relative to the base URL and already escaped.
type request struct {
	method      string
	path        string
	query       url.Values
	body        any
	rawBody     []byte
	contentType string
}

// response is a fully read API response.
type response struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) getJSON(ctx context.Context, path string, query url.Values, out any) error {
	_, err := c.call(ctx, request{method: http.MethodGet, path: path, query: query}, out)
	return err
}

func (c *Client) sendJSON(ctx context.Context, method, path string, query url.Values, body, out any) (*response, error) {
	return c.call(ctx, request{method: method, path: path, query: query, body: body}, out)
}

func (c *Client) getText(ctx context.Context, path string, query url.Values) (*response, error) {
	return c.call(ctx, request{method: http.MethodGet, path: path, query: query}, nil)
}

// call runs the request, retrying idempotent calls on 429 and 5xx, and decodes JSON into
// out when out is non-nil and the response has a body.
func (c *Client) call(ctx context.Context, r request, out any) (*response, error) {
	if !c.cfg.HasCredentials() {
		return nil, errorx.E(errorx.CodePermission, errorx.Message(c.missingCredentialsHint()))
	}

	var payload []byte
	contentType := r.contentType
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			return nil, errorx.E(err, errorx.CodeInternal)
		}
		payload, contentType = b, constant.MediaTypeJSON
	} else if r.rawBody != nil {
		payload = r.rawBody
	}

	u := c.baseURL + r.path
	if len(r.query) > 0 {
		u += "?" + r.query.Encode()
	}

	attempts := 1
	if r.method == http.MethodGet {
		attempts += maxRetries
	}

	var resp *response
	var err error
	for i := 0; i < attempts; i++ {
		resp, err = c.once(ctx, r.method, u, payload, contentType)
		if err != nil {
			return nil, err
		}
		if !retryable(resp.status) || i == attempts-1 {
			break
		}
		c.sleep(ctx, retryWait(resp.header, i))
	}

	if resp.status >= 400 {
		if resp.status == http.StatusUnauthorized {
			c.oauth.Invalidate()
		}
		return resp, c.apiError(r, resp)
	}
	if out != nil && len(resp.body) > 0 {
		if err := json.Unmarshal(resp.body, out); err != nil {
			return resp, errorx.E(err, errorx.CodeGateway, errorx.Message("unexpected response from Bitbucket"),
				errorx.Fields{"path": r.path})
		}
	}
	return resp, nil
}

func (c *Client) once(ctx context.Context, method, u string, payload []byte, contentType string) (*response, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return nil, errorx.E(err, errorx.CodeInternal)
	}
	if contentType != "" {
		req.Header.Set(constant.HeaderContentType, contentType)
	}
	req.Header.Set(constant.HeaderAccept, constant.MediaTypeJSON)
	if err := c.authorize(ctx, req); err != nil {
		return nil, err
	}

	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("request cancelled or timed out"))
		}
		return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("cannot reach Bitbucket"))
	}
	defer res.Body.Close()

	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("error reading Bitbucket response"))
	}
	return &response{status: res.StatusCode, header: res.Header, body: b}, nil
}

func (c *Client) authorize(ctx context.Context, req *http.Request) error {
	switch c.cfg.AuthType {
	case configuration.AuthAccessToken:
		req.Header.Set(constant.HeaderAuthorization, constant.BearerPrefix+c.cfg.AccessToken)
	case configuration.AuthOAuth:
		tok, err := c.oauth.Token(ctx)
		if err != nil {
			return err
		}
		req.Header.Set(constant.HeaderAuthorization, constant.BearerPrefix+tok)
	default:
		req.SetBasicAuth(c.cfg.Email, c.cfg.APIToken)
	}
	return nil
}

func (c *Client) missingCredentialsHint() string {
	switch c.cfg.AuthType {
	case configuration.AuthAccessToken:
		return "Bitbucket credentials missing: set " + configuration.EnvBitbucketAccessToken
	case configuration.AuthOAuth:
		return oauthHint
	}
	return "Bitbucket credentials missing: set " + configuration.EnvBitbucketEmail + " and " + configuration.EnvBitbucketAPIToken
}

// apiError turns a Bitbucket error response into an errorx error with a short message.
// The raw body is kept for logs only.
func (c *Client) apiError(r request, resp *response) error {
	var body struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(resp.body, &body)
	apiMsg := strings.TrimSpace(body.Error.Message)

	code := provider.CodeFromStatus(resp.status)
	var msg string
	switch code {
	case errorx.CodePermission:
		msg = "Bitbucket denied access: the credentials are invalid or the token lacks a scope " +
			"(read:repository:bitbucket, write:repository:bitbucket, read:pullrequest:bitbucket, write:pullrequest:bitbucket)"
		if c.cfg.AuthType == configuration.AuthOAuth {
			msg = "Bitbucket denied access: the sign-in is invalid or the OAuth consumer lacks a permission " +
				"(Repositories and Pull requests: Read, or Write for write tools)"
		}
		if resp.status == http.StatusForbidden && apiMsg != "" {
			msg = "Bitbucket denied access: " + apiMsg
		}
	case errorx.CodeNotFound:
		msg = "not found on Bitbucket: " + resourceName(r.path)
	case errorx.CodeGateway:
		msg = "Bitbucket is unavailable or rate limited, try again later"
		if resp.status == http.StatusTooManyRequests {
			msg = "Bitbucket rate limit reached (about 1,000 requests an hour), try again later"
		}
	default:
		msg = "Bitbucket rejected the request"
		if apiMsg != "" {
			msg = "Bitbucket: " + apiMsg
		}
	}

	raw := string(resp.body)
	if len(raw) > maxLoggedBody {
		raw = raw[:maxLoggedBody]
	}
	return errorx.E(fmt.Errorf("bitbucket %s %s: status %d", r.method, r.path, resp.status),
		code, errorx.Message(msg), errorx.Fields{"status": resp.status, "body": raw})
}

// resourceName turns "/repositories/acme/api/pullrequests/42" into "acme/api pullrequests/42".
func resourceName(path string) string {
	p := strings.TrimPrefix(path, "/repositories/")
	parts := strings.SplitN(p, "/", 3)
	if len(parts) == 3 {
		if u, err := url.PathUnescape(parts[2]); err == nil {
			parts[2] = u
		}
		return parts[0] + "/" + parts[1] + " " + parts[2]
	}
	return p
}

func retryable(status int) bool {
	return status == http.StatusTooManyRequests || status == http.StatusBadGateway ||
		status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
}

func retryWait(h http.Header, attempt int) time.Duration {
	if s := h.Get(constant.HeaderRetryAfter); s != "" {
		if n, err := strconv.Atoi(s); err == nil {
			return min(time.Duration(n)*time.Second, maxRetryWait)
		}
	}
	return min(time.Second<<attempt, maxRetryWait)
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

// --- paths, pagination ---

func esc(s string) string { return url.PathEscape(s) }

// escPath escapes a file path segment by segment, keeping the slashes.
func escPath(p string) string {
	p = strings.Trim(p, "/")
	if p == "" {
		return ""
	}
	segs := strings.Split(p, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	return strings.Join(segs, "/")
}

func repoPath(owner, name string, parts ...string) string {
	p := "/repositories/" + esc(owner) + "/" + esc(name)
	for _, part := range parts {
		p += "/" + part
	}
	return p
}

// pageQuery sets pagelen and page. The cursor is the page value from the previous
// response's next URL, which Bitbucket keeps opaque on some endpoints.
func pageQuery(q url.Values, size int, cursor string) url.Values {
	if q == nil {
		q = url.Values{}
	}
	if size > 0 {
		q.Set("pagelen", strconv.Itoa(size))
	}
	if cursor != "" {
		q.Set("page", cursor)
	}
	return q
}

// cursorFrom extracts the page value from Bitbucket's absolute next URL.
func cursorFrom(next string) string {
	if next == "" {
		return ""
	}
	u, err := url.Parse(next)
	if err != nil {
		return ""
	}
	return u.Query().Get("page")
}

// bbql quotes a value for a Bitbucket query (q=) expression.
func bbql(v string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(v) + `"`
}
