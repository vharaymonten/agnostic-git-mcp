// Package azuredevops implements provider.ProviderItf on the Azure DevOps Services REST API
// (api-version 7.1), called directly with net/http. No Azure SDK is used.
//
// Repositories are addressed as organization/project/repo: entity.RepoRef.Owner holds
// "organization/project".
package azuredevops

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
	"github.com/vharaymonten/agnostic-git-mcp/internal/entity"
	"github.com/vharaymonten/agnostic-git-mcp/internal/provider"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/configuration"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
)

// Client is a minimal Azure DevOps REST client: auth, retries, error mapping and paths.
type Client struct {
	cfg   configuration.AzureDevOps
	http  *http.Client
	auth  authorizer
	orgs  map[string]bool
	sleep func(context.Context, time.Duration)
}

// NewClient builds a client. It makes no network calls, so server startup stays fast.
func NewClient(cfg configuration.AzureDevOps, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{Timeout: cfg.Timeout}
	}
	// A request with bad credentials is answered with a 302 to the sign-in page on another
	// host. Following it would turn an auth failure into a 200 HTML page, so redirects that
	// leave the host stop here and are reported as a permission error.
	own := *hc
	own.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects || req.URL.Host != via[0].URL.Host {
			return http.ErrUseLastResponse
		}
		return nil
	}
	orgs := map[string]bool{}
	for _, o := range cfg.Organizations {
		orgs[strings.ToLower(strings.TrimSpace(o))] = true
	}
	return &Client{
		cfg:   cfg,
		http:  &own,
		auth:  newAuthorizer(cfg, hc),
		orgs:  orgs,
		sleep: sleepCtx,
	}
}

// request describes one API call. url is absolute and already escaped.
type request struct {
	method string
	url    string
	query  url.Values
	body   any
	// retry marks a POST that only reads (commitsbatch, code search), so it is retried
	// like a GET.
	retry bool
	// raw asks for the body as bytes instead of JSON (blobs).
	raw bool
}

// response is a fully read API response.
type response struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) getJSON(ctx context.Context, u string, query url.Values, out any) (*response, error) {
	return c.call(ctx, request{method: http.MethodGet, url: u, query: query}, out)
}

func (c *Client) sendJSON(ctx context.Context, method, u string, query url.Values, body, out any) (*response, error) {
	return c.call(ctx, request{method: method, url: u, query: query, body: body}, out)
}

// call runs the request, retrying idempotent calls on 429 and 5xx, and decodes JSON into
// out when out is non-nil and the response has a body.
func (c *Client) call(ctx context.Context, r request, out any) (*response, error) {
	if !c.cfg.HasCredentials() {
		return nil, errorx.E(errorx.CodePermission, errorx.Message(c.missingCredentialsHint()))
	}

	var payload []byte
	if r.body != nil {
		b, err := json.Marshal(r.body)
		if err != nil {
			return nil, errorx.E(err, errorx.CodeInternal)
		}
		payload = b
	}

	q := url.Values{}
	for k, v := range r.query {
		q[k] = v
	}
	if q.Get("api-version") == "" {
		q.Set("api-version", apiVersion)
	}
	u := r.url + "?" + q.Encode()

	attempts := 1
	if r.method == http.MethodGet || r.retry {
		attempts += maxRetries
	}

	var resp *response
	var err error
	for i := 0; i < attempts; i++ {
		resp, err = c.once(ctx, r, u, payload)
		if err != nil {
			return nil, err
		}
		if !retryable(resp.status) || i == attempts-1 {
			break
		}
		c.sleep(ctx, retryWait(resp.header, i))
	}

	if resp.status >= 300 || resp.status == http.StatusNonAuthoritativeInfo {
		if resp.status == http.StatusUnauthorized {
			c.auth.invalidate()
		}
		return resp, c.apiError(r, resp)
	}
	if out != nil && len(resp.body) > 0 {
		if err := json.Unmarshal(resp.body, out); err != nil {
			return resp, errorx.E(err, errorx.CodeGateway, errorx.Message("unexpected response from Azure DevOps"),
				errorx.Fields{"url": r.url})
		}
	}
	return resp, nil
}

func (c *Client) once(ctx context.Context, r request, u string, payload []byte) (*response, error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, r.method, u, body)
	if err != nil {
		return nil, errorx.E(err, errorx.CodeInternal)
	}
	if payload != nil {
		req.Header.Set(constant.HeaderContentType, constant.MediaTypeJSON)
	}
	if r.raw {
		req.Header.Set(constant.HeaderAccept, constant.MediaTypeOctetStream)
	} else {
		req.Header.Set(constant.HeaderAccept, constant.MediaTypeJSON)
	}
	if err := c.auth.authorize(ctx, req); err != nil {
		return nil, err
	}

	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("request cancelled or timed out"))
		}
		return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("cannot reach Azure DevOps"))
	}
	defer res.Body.Close()

	b, err := io.ReadAll(io.LimitReader(res.Body, maxResponseBytes))
	if err != nil {
		return nil, errorx.E(err, errorx.CodeGateway, errorx.Message("error reading Azure DevOps response"))
	}
	return &response{status: res.StatusCode, header: res.Header, body: b}, nil
}

func (c *Client) missingCredentialsHint() string {
	if c.cfg.AuthType == configuration.AuthPAT {
		return "Azure DevOps credentials missing: set " + configuration.EnvAzureDevOpsPAT
	}
	if c.cfg.AuthType == configuration.AuthOAuth {
		return oauthHint
	}
	return "Azure DevOps credentials missing: set " + configuration.EnvEntraTenantID + ", " +
		configuration.EnvEntraApplicationID + " and " + configuration.EnvEntraClientSecret
}

// apiError turns an Azure DevOps error response into an errorx error with a short message.
// The raw body is kept for logs only.
func (c *Client) apiError(r request, resp *response) error {
	var body struct {
		Message string `json:"message"`
		TypeKey string `json:"typeKey"`
	}
	_ = json.Unmarshal(resp.body, &body)
	apiMsg := strings.TrimSpace(body.Message)
	if len(apiMsg) > maxAPIMessage {
		apiMsg = apiMsg[:maxAPIMessage] + "…"
	}

	code := provider.CodeFromStatus(resp.status)
	var msg string
	switch {
	case resp.status == http.StatusNonAuthoritativeInfo || (resp.status >= 300 && resp.status < 400):
		code = errorx.CodePermission
		msg = "Azure DevOps sent a sign-in page: the credentials are invalid or expired"
	case code == errorx.CodePermission:
		msg = "Azure DevOps denied access"
		if strings.Contains(apiMsg, errNotOrgUser) {
			msg += ": the identity is not a user of organization " + orgOf(r.url) +
				" (add it under Organization settings > Users)"
		} else if apiMsg != "" {
			msg += ": " + apiMsg
		}
	case code == errorx.CodeNotFound:
		msg = "not found on Azure DevOps"
		if apiMsg != "" {
			msg += ": " + apiMsg
		}
	case code == errorx.CodeGateway:
		msg = "Azure DevOps is unavailable or rate limited, try again later"
		if resp.status == http.StatusTooManyRequests {
			msg = "Azure DevOps rate limit reached, try again later"
		}
	default:
		msg = "Azure DevOps rejected the request"
		if apiMsg != "" {
			msg = "Azure DevOps: " + apiMsg
		}
	}

	raw := string(resp.body)
	if len(raw) > maxLoggedBody {
		raw = raw[:maxLoggedBody]
	}
	return errorx.E(fmt.Errorf("azuredevops %s %s: status %d", r.method, r.url, resp.status),
		code, errorx.Message(msg), errorx.Fields{"status": resp.status, "type": body.TypeKey, "body": raw})
}

// orgOf returns the organization segment of an API URL.
func orgOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	seg, _, _ := strings.Cut(strings.TrimPrefix(p.EscapedPath(), "/"), "/")
	if s, err := url.PathUnescape(seg); err == nil {
		return s
	}
	return seg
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

// --- addressing ---

// repoRef is a repository split into its Azure DevOps parts.
type repoRef struct {
	org, project, name string
}

func (r repoRef) fullName() string { return r.org + "/" + r.project + "/" + r.name }

func (c *Client) checkOrg(org string) error {
	if len(c.orgs) > 0 && !c.orgs[strings.ToLower(org)] {
		return errorx.E(errorx.CodePermission,
			errorx.Message("organization "+org+" is not in provider.azuredevops.organizations"))
	}
	return nil
}

// repo splits a RepoRef whose owner is organization/project.
func (c *Client) repo(r entity.RepoRef) (repoRef, error) {
	org, project, ok := strings.Cut(r.Owner, "/")
	if !ok || org == "" || project == "" || strings.Contains(project, "/") || r.Name == "" {
		return repoRef{}, errorx.E(errorx.CodeInvalid,
			errorx.Message("Azure DevOps repositories are organization/project/repo, got "+r.String()))
	}
	if err := c.checkOrg(org); err != nil {
		return repoRef{}, err
	}
	return repoRef{org: org, project: project, name: r.Name}, nil
}

// owner splits an owner that is an organization or organization/project.
func (c *Client) owner(owner string) (org, project string, err error) {
	org, project, _ = strings.Cut(strings.Trim(owner, "/"), "/")
	if org == "" || strings.Contains(project, "/") {
		return "", "", errorx.E(errorx.CodeInvalid,
			errorx.Message("Azure DevOps owner is organization or organization/project, got "+owner))
	}
	return org, project, c.checkOrg(org)
}

func esc(s string) string { return url.PathEscape(s) }

func itoa(n int) string { return strconv.Itoa(n) }

func join(base string, parts ...string) string {
	for _, p := range parts {
		base += "/" + p
	}
	return base
}

// orgURL is {base}/{org}[/{project}]/_apis/parts...; parts are already escaped.
func (c *Client) orgURL(org, project string, parts ...string) string {
	u := strings.TrimRight(c.cfg.BaseURL, "/") + "/" + esc(org)
	if project != "" {
		u += "/" + esc(project)
	}
	return join(u+"/_apis", parts...)
}

// repoURL is the git API URL of one repository; parts are already escaped.
func (c *Client) repoURL(r repoRef, parts ...string) string {
	return join(c.orgURL(r.org, r.project, "git", "repositories", esc(r.name)), parts...)
}

// webURL is the browser URL of a repository.
func (c *Client) webURL(r repoRef) string {
	return strings.TrimRight(c.cfg.BaseURL, "/") + "/" + esc(r.org) + "/" + esc(r.project) + "/_git/" + esc(r.name)
}

// --- paging ---

// offset parses an offset cursor ("" is 0).
func offset(cursor string) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	n, err := strconv.Atoi(cursor)
	if err != nil || n < 0 {
		return 0, errorx.E(errorx.CodeInvalid, errorx.Message("invalid cursor: pass next_cursor from the previous call"))
	}
	return n, nil
}

// skipPage sets $top/$skip (with prefix, e.g. "searchCriteria.") and returns the offset.
func skipPage(q url.Values, prefix string, pg entity.PageRequest) (int, error) {
	skip, err := offset(pg.Cursor)
	if err != nil {
		return 0, err
	}
	q.Set(prefix+"$top", strconv.Itoa(pg.Size))
	q.Set(prefix+"$skip", strconv.Itoa(skip))
	return skip, nil
}

// nextSkip is the cursor after a $top/$skip page: only when the page came back full.
func nextSkip(skip, got, size int) *entity.Page {
	if size > 0 && got >= size {
		return &entity.Page{Next: strconv.Itoa(skip + got)}
	}
	return &entity.Page{}
}

// pageOf slices a list the API returns whole, so it pages like the others.
func pageOf[T any](items []T, pg entity.PageRequest) ([]T, *entity.Page, error) {
	skip, err := offset(pg.Cursor)
	if err != nil {
		return nil, nil, err
	}
	size := pg.Size
	if size <= 0 {
		size = len(items)
	}
	if skip >= len(items) {
		return []T{}, &entity.Page{Total: len(items)}, nil
	}
	end := min(len(items), skip+size)
	page := &entity.Page{Total: len(items)}
	if end < len(items) {
		page.Next = strconv.Itoa(end)
	}
	return items[skip:end], page, nil
}

// --- refs and versions ---

func branchRef(name string) string {
	if strings.HasPrefix(name, refPrefix) {
		return name
	}
	return refHeads + name
}

func shortRef(ref string) string { return strings.TrimPrefix(ref, refHeads) }

// version maps a branch, tag or commit to a version descriptor (version, versionType).
func version(ref string) (string, string) {
	ref = strings.TrimSpace(ref)
	switch {
	case isHash(ref):
		return ref, versionCommit
	case strings.HasPrefix(ref, refTags):
		return strings.TrimPrefix(ref, refTags), versionTag
	default:
		return shortRef(ref), versionBranch
	}
}

// setVersion adds a version descriptor under prefix (e.g. "versionDescriptor."); an empty
// ref leaves it out, which Azure DevOps reads as the default branch.
func setVersion(q url.Values, prefix, ref string) {
	if strings.TrimSpace(ref) == "" {
		return
	}
	v, t := version(ref)
	q.Set(prefix+"version", v)
	q.Set(prefix+"versionType", t)
}

func isHash(s string) bool {
	if len(s) < minHashLen || len(s) > maxHashLen {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// itemPath turns a repository path into Azure DevOps form, with a leading slash.
func itemPath(p string) string { return "/" + strings.Trim(p, "/") }
