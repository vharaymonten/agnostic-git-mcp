package oauthx

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/logx"
	"golang.org/x/oauth2"
)

// refreshBefore renews an access token this long before it expires, so a call never starts
// with a token that runs out while it is in flight.
const refreshBefore = 5 * time.Minute

// Source hands out access tokens for a stored sign-in, renewing them as they expire.
type Source struct {
	cfg   Config
	store StoreItf
	http  *http.Client
	now   func() time.Time

	mu  sync.Mutex
	tok *oauth2.Token
}

// NewSource builds a source. It reads nothing until the first Token call.
func NewSource(cfg Config, store StoreItf, hc *http.Client) *Source {
	return &Source{cfg: cfg, store: store, http: hc, now: time.Now}
}

// Token returns a valid access token. The lock is held during a refresh so concurrent tool
// calls share one token request.
func (s *Source) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tok != nil && (s.tok.Expiry.IsZero() || s.now().Add(refreshBefore).Before(s.tok.Expiry)) {
		return s.tok.AccessToken, nil
	}

	// Read the store every time: another server process may have rotated the token, or the
	// user may have signed in again.
	refresh, err := s.load()
	if err != nil {
		return "", err
	}
	tok, err := s.refresh(ctx, refresh)
	if err != nil {
		// Another process may have rotated the token between our read and our request.
		latest, loadErr := s.load()
		if loadErr != nil || latest == refresh {
			return "", s.cfg.tokenError(err)
		}
		refresh = latest
		if tok, err = s.refresh(ctx, refresh); err != nil {
			return "", s.cfg.tokenError(err)
		}
	}
	if tok.RefreshToken != "" && tok.RefreshToken != refresh {
		// The access token still works, so failing to save is not fatal to this call.
		if err := s.store.Set(s.cfg.Key, tok.RefreshToken); err != nil {
			logx.ERR(ctx, err, "oauthx.token: cannot save the renewed sign-in")
		}
	}
	s.tok = tok
	return tok.AccessToken, nil
}

// Invalidate drops the cached access token after the host rejected it.
func (s *Source) Invalidate() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tok = nil
}

func (s *Source) load() (string, error) {
	refresh, err := s.store.Get(s.cfg.Key)
	if errors.Is(err, ErrNoToken) {
		return "", s.cfg.signInError(err, "not signed in to "+s.cfg.Host)
	}
	return refresh, err
}

func (s *Source) refresh(ctx context.Context, refresh string) (*oauth2.Token, error) {
	return s.cfg.oauth2("").TokenSource(withClient(ctx, s.http), &oauth2.Token{RefreshToken: refresh}).Token()
}
