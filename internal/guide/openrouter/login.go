package openrouter

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/igorrius/rabbithole/internal/guide"
)

const signInLimit = 10 * time.Minute // a code is not valid for longer

// Login implements guide.Provider.
func (o *OpenRouter) Login(ctx context.Context, a guide.Access, lio guide.LoginIO) (string, error) {
	var secret string
	var err error
	switch a.Method {
	case MethodKey:
		secret, err = lio.ReadSecret(fmt.Sprintf("Paste a key from %s/settings/keys (it stays hidden), or press Enter to cancel: ", o.site))
		if secret = strings.TrimSpace(secret); err == nil && secret == "" {
			err = guide.ErrCancelled
		}
	case MethodBrowser:
		secret, err = o.inBrowser(ctx, lio)
	default:
		err = fmt.Errorf("unknown way to sign in: %q", a.Method)
	}
	if err != nil {
		return "", err
	}
	fmt.Fprintln(lio.Out, "Checking the key…")
	err = o.check(ctx, secret)
	if errors.Is(err, guide.ErrSignedOut) {
		return "", errors.New("this key does not work; was it copied whole?")
	}
	if err != nil {
		return "", fmt.Errorf("check the key: %w", err)
	}
	return secret, nil
}

// inBrowser gets a key with OAuth and PKCE: the code that comes back through the
// browser is worth nothing without the verifier, which stays here.
func (o *OpenRouter) inBrowser(ctx context.Context, lio guide.LoginIO) (string, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, signInLimit, errors.New("nobody has signed in for 10 minutes"))
	defer cancel()
	verifier, state := random(), random()
	sum := sha256.Sum256([]byte(verifier))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", fmt.Errorf("wait for the browser: %w", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	type result struct {
		code string
		err  error
	}
	got := make(chan result, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var res result
		text := "Done. You can close this page and return to the terminal."
		switch {
		case r.URL.Path != "/callback":
			http.NotFound(w, r)
			return
		case q.Get("error") != "": // comes without the state
			res.err, text = guide.ErrCancelled, "rabbithole was not given access. You can close this page."
		case q.Get("state") != state || q.Get("code") == "":
			http.Error(w, "This is not the sign-in that rabbithole is waiting for.", http.StatusBadRequest)
			return
		default:
			res.code = q.Get("code")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		fmt.Fprintf(w, "<!doctype html><title>rabbithole</title><p style=\"font:16px system-ui;margin:4em auto;max-width:30em\">%s</p>", text)
		select {
		case got <- res:
		default: // the page was loaded again
		}
	})}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second) // let the page load
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	go func() { _ = srv.Serve(ln) }()
	// A browser may take localhost for the other kind of address.
	if ln6, err := net.Listen("tcp", fmt.Sprintf("[::1]:%d", port)); err == nil {
		go func() { _ = srv.Serve(ln6) }()
	}

	page := o.site + "/auth?" + url.Values{
		"callback_url":          {fmt.Sprintf("http://localhost:%d/callback", port)},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(sum[:])},
		"code_challenge_method": {"S256"},
		"state":                 {state},
		"key_label":             {"rabbithole"},
	}.Encode()
	fmt.Fprintf(lio.Out, "Opening OpenRouter in the browser. If it does not open, follow this link on this computer:\n\n  %s\n\n", page)
	if lio.OpenURL != nil {
		if err := lio.OpenURL(page); err != nil {
			fmt.Fprintf(lio.Out, "Could not open the browser: %v\n", err)
		}
	}
	fmt.Fprintln(lio.Out, "Waiting for you to confirm there. Press Ctrl+C to cancel.")

	var res result
	select {
	case res = <-got:
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", context.Cause(ctx)
		}
		return "", guide.ErrCancelled
	}
	if res.err != nil {
		return "", res.err
	}
	var reply struct {
		Key string `json:"key"`
	}
	in := map[string]string{"code": res.code, "code_verifier": verifier, "code_challenge_method": "S256"}
	if err := o.client("").Call(ctx, http.MethodPost, "/auth/keys", in, &reply); err != nil {
		return "", fmt.Errorf("get the key: %w", err)
	}
	if reply.Key == "" {
		return "", errors.New("OpenRouter sent no key")
	}
	return reply.Key, nil
}

// random returns 43 characters that nobody can guess.
func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails, see crypto/rand
	return base64.RawURLEncoding.EncodeToString(b)
}
