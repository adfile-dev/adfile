package reddit

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultAuthEndpoint is where a user grants an application access to
	// their Reddit account.
	DefaultAuthEndpoint = "https://www.reddit.com/api/v1/authorize"

	// scope is the access to Reddit Ads a user is asked for: to read the
	// advertising data and to write it.
	scope = "adsread,adsedit"
)

// AuthorizeRequest describes a sign-in to Reddit.
type AuthorizeRequest struct {
	// Open shows the user the page at a URL: it starts a browser, or prints
	// the URL for the user to follow.
	Open func(url string) error

	// Paste asks the user for the URL their browser was sent to after they
	// granted access, and returns it or the code in it. It is called where
	// the redirect URL is not one this process can listen on.
	Paste func(ctx context.Context) (string, error)
}

// Authorize signs a user in to Reddit and sets the refresh token to theirs.
// The user grants access on a page of Reddit's, which sends the browser to
// the application's redirect URL with a code.
//
// Reddit sends it only to the URL the application was registered with.
// Where that is on this machine, as http://localhost:8765/callback is, the
// process listens there and takes the code itself. Where it is anywhere
// else, the page it leads to does not matter: the user copies the URL from
// the browser's address bar, and Paste returns it.
//
// It returns when the user has granted or refused access, or when the
// context is done.
func (p *Platform) Authorize(ctx context.Context, req AuthorizeRequest) error {
	redirect, err := url.Parse(p.RedirectURI)
	if err != nil || redirect.Host == "" {
		return fmt.Errorf(
			"reddit ads: sign in: redirect url %q is not a url",
			p.RedirectURI,
		)
	}
	endpoint := p.AuthEndpoint
	if endpoint == "" {
		endpoint = DefaultAuthEndpoint
	}
	// The state ties the answer to this request. A permanent duration is
	// what makes Reddit issue a refresh token.
	state := rand.Text()
	u := endpoint + "?" + url.Values{
		"client_id":     {p.ClientID},
		"response_type": {"code"},
		"state":         {state},
		"redirect_uri":  {p.RedirectURI},
		"duration":      {"permanent"},
		"scope":         {scope},
	}.Encode()

	var code string
	if isLoopback(redirect) {
		code, err = p.listen(ctx, redirect, state, func() error {
			return req.Open(u)
		})
	} else {
		if err := req.Open(u); err != nil {
			return err
		}
		var pasted string
		pasted, err = req.Paste(ctx)
		if err == nil {
			code, err = pastedCode(pasted, state)
		}
	}
	if err != nil {
		return err
	}
	token, err := p.requestToken(ctx, url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {p.RedirectURI},
	})
	if err != nil {
		return fmt.Errorf(
			"reddit ads: sign in: %w",
			err,
		)
	}
	if token.RefreshToken == "" {
		return errors.New("reddit ads: sign in: reddit returned no refresh token")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.RefreshToken = token.RefreshToken
	p.token = token.AccessToken
	p.expires = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	return nil
}

// listen waits at a redirect URL of this machine for the browser to come
// back with a code, having called open once it listens.
func (p *Platform) listen(ctx context.Context, redirect *url.URL, state string, open func() error) (code string, err error) {
	ln, err := net.Listen("tcp", redirect.Host)
	if err != nil {
		return "", fmt.Errorf(
			"reddit ads: sign in: listen at the redirect url: %w",
			err,
		)
	}
	defer ln.Close()

	type answer struct {
		code string
		err  error
	}
	var (
		answers = make(chan answer, 1)
		path    = redirect.Path
	)
	if path == "" {
		path = "/"
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.URL.Path != path || q.Get("state") != state {
				http.NotFound(w, r)
				return
			}
			a := answer{
				code: q.Get("code"),
			}
			if e := q.Get("error"); e != "" || a.code == "" {
				a.err = fmt.Errorf(
					"reddit ads: sign in: access was not granted: %s",
					e,
				)
			}
			if a.err != nil {
				fmt.Fprintln(w, "Access was not granted. You can close this tab.")
			} else {
				fmt.Fprintln(w, "Signed in. You can close this tab and go back to the terminal.")
			}
			select {
			case answers <- a:
			default:
			}
		}),
	}
	go srv.Serve(ln)
	defer srv.Close()

	if err := open(); err != nil {
		return "", err
	}
	select {
	case a := <-answers:
		return a.code, a.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// pastedCode is the code in what a user copied from the browser: the URL
// they were sent to, whose state must be this request's, or the code alone.
// Reddit may end the URL with "#_", which is no part of the code.
func pastedCode(pasted, state string) (string, error) {
	pasted = strings.TrimSpace(pasted)
	pasted = strings.TrimSuffix(pasted, "#_")
	if !strings.Contains(pasted, "://") {
		if pasted == "" {
			return "", errors.New("reddit ads: sign in: no code was given")
		}
		return pasted, nil
	}
	u, err := url.Parse(pasted)
	if err != nil {
		return "", fmt.Errorf(
			"reddit ads: sign in: what was pasted is not a url: %w",
			err,
		)
	}
	q := u.Query()
	if e := q.Get("error"); e != "" {
		return "", fmt.Errorf(
			"reddit ads: sign in: access was not granted: %s",
			e,
		)
	}
	if q.Get("state") != state {
		return "", errors.New("reddit ads: sign in: the url is of another sign-in than this one")
	}
	code := q.Get("code")
	if code == "" {
		return "", errors.New("reddit ads: sign in: the url has no code")
	}
	return code, nil
}

// isLoopback reports whether a redirect URL is one this process can listen
// at: plain http on this machine, with a port.
func isLoopback(u *url.URL) bool {
	if u.Scheme != "http" || u.Port() == "" {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// Check reports whether Reddit accepts the credentials, by exchanging the
// refresh token for an access token.
func (p *Platform) Check(ctx context.Context) error {
	_, err := p.accessToken(ctx)
	return err
}
