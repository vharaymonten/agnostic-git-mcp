package oauthx

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"github.com/zalando/go-keyring"
)

const key = "host:app"

func newStore(t *testing.T) *KeyringStore {
	t.Helper()
	keyring.MockInit()
	return NewKeyringStore("test")
}

// tokenServer serves handler as the token endpoint and returns a public client for it.
func tokenServer(t *testing.T, handler http.HandlerFunc) (Config, *http.Client) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	return Config{
		Host: "Host", Key: key, LoginCommand: "app login", ClientID: "app", PKCE: true,
		AuthURL: srv.URL + "/authorize", TokenURL: srv.URL + "/token", Scopes: []string{"code"},
	}, srv.Client()
}

func write(w http.ResponseWriter, status int, body string) {
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func visit(t *testing.T, u string) int {
	t.Helper()
	res, err := http.Get(u)
	if !assert.NoError(t, err) {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func TestLogin(t *testing.T) {
	store := newStore(t)
	var form url.Values
	cfg, hc := tokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		form = r.PostForm
		write(w, http.StatusOK, `{"access_token":"a","refresh_token":"r1","expires_in":3600}`)
	})

	var auth url.Values
	err := Login(context.Background(), cfg, store, hc, func(u string) {
		p, _ := url.Parse(u)
		auth = p.Query()
		back := auth.Get("redirect_uri")
		assert.Equal(t, http.StatusBadRequest, visit(t, back+"?code=evil&state=wrong"), "a wrong state is turned away")
		assert.Equal(t, http.StatusOK, visit(t, back+"?code=c1&state="+auth.Get("state")))
	})
	require.NoError(t, err)

	assert.Equal(t, "c1", form.Get("code"))
	assert.Equal(t, auth.Get("redirect_uri"), form.Get("redirect_uri"))
	assert.False(t, form.Has("client_secret"))
	sum := sha256.Sum256([]byte(form.Get("code_verifier")))
	assert.Equal(t, base64.RawURLEncoding.EncodeToString(sum[:]), auth.Get("code_challenge"))
	assert.Equal(t, "S256", auth.Get("code_challenge_method"))
	got, err := store.Get(key)
	require.NoError(t, err)
	assert.Equal(t, "r1", got)
}

func TestLogin_Failures(t *testing.T) {
	tests := []struct {
		name  string
		query string // sent back with the right state; empty means the browser never returns
		body  string
		code  int
		want  string
	}{
		{name: "denied", query: "error=access_denied&error_description=User+declined%0ATrace", want: "did not complete the sign-in: User declined"},
		{name: "exchange refused", query: "code=c", code: 400, body: `{"error":"invalid_grant","error_description":"Bad code"}`, want: "refused the sign-in: Bad code"},
		{name: "no refresh token", query: "code=c", code: 200, body: `{"access_token":"a"}`, want: "did not return a refresh token"},
		{name: "timeout", want: "timed out"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStore(t)
			cfg, hc := tokenServer(t, func(w http.ResponseWriter, _ *http.Request) { write(w, tt.code, tt.body) })
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := Login(ctx, cfg, store, hc, func(u string) {
				if tt.query == "" {
					cancel()
					return
				}
				p, _ := url.Parse(u)
				visit(t, p.Query().Get("redirect_uri")+"?"+tt.query+"&state="+p.Query().Get("state"))
			})
			require.Error(t, err)
			assert.Contains(t, errorx.GetMessage(err), tt.want)
			assert.NotContains(t, errorx.GetMessage(err), "Trace")
			_, err = store.Get(key)
			assert.ErrorIs(t, err, ErrNoToken)
		})
	}
}

func TestSource_CachesRotatesAndRenews(t *testing.T) {
	store := newStore(t)
	require.NoError(t, store.Set(key, "r1"))
	var sent []string
	cfg, hc := tokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		sent = append(sent, r.FormValue("refresh_token"))
		write(w, http.StatusOK, `{"access_token":"a","refresh_token":"r2","expires_in":3600}`)
	})
	s := NewSource(cfg, store, hc)
	for range 2 {
		tok, err := s.Token(context.Background())
		require.NoError(t, err)
		assert.Equal(t, "a", tok)
	}
	assert.Equal(t, []string{"r1"}, sent)

	s.now = func() time.Time { return time.Now().Add(56 * time.Minute) }
	_, err := s.Token(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []string{"r1", "r2"}, sent, "renewed before expiry with the rotated token")
}

func TestSource_AnotherProcessRotatedTheToken(t *testing.T) {
	store := newStore(t)
	require.NoError(t, store.Set(key, "old"))
	cfg, hc := tokenServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("refresh_token") == "old" {
			_ = store.Set(key, "new")
			write(w, http.StatusBadRequest, `{"error":"invalid_grant"}`)
			return
		}
		write(w, http.StatusOK, `{"access_token":"a","expires_in":3600}`)
	})
	tok, err := NewSource(cfg, store, hc).Token(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "a", tok)
}

func TestSource_Errors(t *testing.T) {
	tests := []struct {
		name     string
		signedIn bool
		status   int
		body     string
		code     errorx.Code
		want     string
	}{
		{name: "not signed in", code: errorx.CodePermission, want: "not signed in to Host: run `app login`"},
		{name: "revoked", signedIn: true, status: 400, body: `{"error":"invalid_grant"}`, code: errorx.CodePermission, want: "expired or was revoked: run `app login`"},
		{name: "bad client", signedIn: true, status: 401, body: `{"error":"invalid_client","error_description":"Unknown app"}`, code: errorx.CodePermission, want: "Unknown app"},
		{name: "host down", signedIn: true, status: 503, body: `oops`, code: errorx.CodeGateway, want: "refused the token request"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := newStore(t)
			if tt.signedIn {
				require.NoError(t, store.Set(key, "r"))
			}
			cfg, hc := tokenServer(t, func(w http.ResponseWriter, _ *http.Request) { write(w, tt.status, tt.body) })
			_, err := NewSource(cfg, store, hc).Token(context.Background())
			assert.Equal(t, tt.code, errorx.GetCode(err))
			assert.Contains(t, errorx.GetMessage(err), tt.want)
		})
	}
}
