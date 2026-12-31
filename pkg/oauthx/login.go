package oauthx

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"runtime"
	"strconv"
	"time"

	"github.com/vharaymonten/agnostic-git-mcp/pkg/errorx"
	"golang.org/x/oauth2"
)

// Callback server settings.
const (
	callbackHost      = "localhost"
	callbackListenIP  = "127.0.0.1"
	readHeaderTimeout = 5 * time.Second
	shutdownTimeout   = 2 * time.Second
)

const (
	pageDone   = "Signed in. You can close this tab and go back to the terminal."
	pageFailed = "Sign-in failed. Go back to the terminal for details."
	pageStray  = "This is not the sign-in the terminal is waiting for. Use the link it printed."
)

// callback is what the browser brought back.
type callback struct {
	code string
	err  error
}

// Login signs the user in and stores the refresh token. show receives the address to open
// in a browser; Login then waits for the browser to come back, or for ctx to end.
func Login(ctx context.Context, cfg Config, store StoreItf, hc *http.Client, show func(authURL string)) error {
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", net.JoinHostPort(callbackListenIP, strconv.Itoa(cfg.CallbackPort)))
	if err != nil {
		return errorx.E(err, errorx.CodeConfig,
			errorx.Message("cannot listen on localhost port "+strconv.Itoa(cfg.CallbackPort)+" for the sign-in; is another program using it?"))
	}
	port := ln.Addr().(*net.TCPAddr).Port
	oc := cfg.oauth2("http://" + net.JoinHostPort(callbackHost, strconv.Itoa(port)) + cfg.CallbackPath)

	// GenerateVerifier is 32 random bytes, which serves as an unguessable state too.
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	var authOpts, exchangeOpts []oauth2.AuthCodeOption
	for k, v := range cfg.AuthParams {
		authOpts = append(authOpts, oauth2.SetAuthURLParam(k, v))
	}
	if cfg.PKCE {
		authOpts = append(authOpts, oauth2.S256ChallengeOption(verifier))
		exchangeOpts = append(exchangeOpts, oauth2.VerifierOption(verifier))
	}

	results := make(chan callback, 1)
	srv := &http.Server{Handler: callbackHandler(cfg, state, results), ReadHeaderTimeout: readHeaderTimeout}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		// ctx may already be over; the browser should still get its page.
		stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
		defer cancel()
		_ = srv.Shutdown(stop)
	}()

	show(oc.AuthCodeURL(state, authOpts...))

	var got callback
	select {
	case <-ctx.Done():
		return errorx.E(ctx.Err(), errorx.CodePermission, errorx.Message("sign-in was cancelled or timed out"))
	case got = <-results:
	}
	if got.err != nil {
		return got.err
	}

	tok, err := oc.Exchange(withClient(ctx, hc), got.code, exchangeOpts...)
	if err != nil {
		return exchangeError(cfg, err)
	}
	if tok.RefreshToken == "" {
		return errorx.E(errorx.CodeGateway, errorx.Message(cfg.Host+" did not return a refresh token, so the sign-in cannot be kept"))
	}
	return store.Set(cfg.Key, tok.RefreshToken)
}

// callbackHandler accepts the one redirect that carries our state. Anything else is turned
// away without ending the login, so another page cannot inject a code or cancel it.
func callbackHandler(cfg Config, state string, results chan<- callback) http.Handler {
	path := cfg.CallbackPath
	if path == "" {
		path = "/"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		if r.URL.Path != path || subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(pageStray))
			return
		}
		res, page := callback{code: q.Get("code")}, pageDone
		if res.code == "" {
			res.err, page = denied(cfg, q), pageFailed
		}
		_, _ = w.Write([]byte(page))
		select {
		case results <- res:
		default: // a reload after the first answer
		}
	})
}

func denied(cfg Config, q url.Values) error {
	return errorx.E(errorx.CodePermission,
		errorx.Message(cfg.Host+" did not complete the sign-in"+detail(q.Get("error"), q.Get("error_description"))))
}

// exchangeError reports the host's own reason: "run login" is no help to someone doing so.
func exchangeError(cfg Config, err error) error {
	var re *oauth2.RetrieveError
	if errors.As(err, &re) {
		return errorx.E(err, errorx.CodePermission,
			errorx.Message(cfg.Host+" refused the sign-in"+detail(re.ErrorCode, re.ErrorDescription)))
	}
	return cfg.tokenError(err)
}

// OpenBrowser opens u in the default browser without waiting for it: some launchers stay
// in the foreground for as long as the browser does.
func OpenBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
