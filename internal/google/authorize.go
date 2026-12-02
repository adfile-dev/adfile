package google

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultAuthEndpoint is where a user signs in to Google and grants
	// access.
	DefaultAuthEndpoint = "https://accounts.google.com/o/oauth2/v2/auth"

	// scope is the access to Google Ads a user is asked for.
	scope = "https://www.googleapis.com/auth/adwords"
)

// AuthorizeRequest describes a sign-in to Google.
type AuthorizeRequest struct {
	// Open shows the user the page at a URL: it starts a browser, or prints
	// the URL for the user to follow.
	Open func(url string) error
}

// Authorize signs a user in to Google and sets the refresh token to theirs.
// It is the flow of an installed application: the user grants access on a
// page of Google's, which sends the browser back to a port this process
// listens on, on the loopback address. The client must be of the type
// "Desktop app", which may be sent back to any port.
//
// It returns when the user has granted or refused access, or when the
// context is done.
func (p *Platform) Authorize(ctx context.Context, req AuthorizeRequest) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()

	// The state ties the answer to this request; the verifier, which only
	// this process has, ties the code to it.
	var (
		redirect  = "http://" + ln.Addr().String()
		state     = rand.Text()
		verifier  = rand.Text() + rand.Text()
		challenge = sha256.Sum256([]byte(verifier))
	)
	type answer struct {
		code string
		err  error
	}
	answers := make(chan answer, 1)
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if r.URL.Path != "/" || q.Get("state") != state {
				http.NotFound(w, r)
				return
			}
			a := answer{
				code: q.Get("code"),
			}
			if e := q.Get("error"); e != "" || a.code == "" {
				a.err = fmt.Errorf(
					"google ads: sign in: access was not granted: %s",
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

	endpoint := p.AuthEndpoint
	if endpoint == "" {
		endpoint = DefaultAuthEndpoint
	}
	// Offline access and the consent screen are what make Google issue a
	// refresh token again to a user who has granted access before.
	u := endpoint + "?" + url.Values{
		"client_id":             {p.ClientID},
		"redirect_uri":          {redirect},
		"response_type":         {"code"},
		"scope":                 {scope},
		"state":                 {state},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"S256"},
		"access_type":           {"offline"},
		"prompt":                {"consent"},
	}.Encode()
	if err := req.Open(u); err != nil {
		return err
	}
	var a answer
	select {
	case a = <-answers:
	case <-ctx.Done():
		return ctx.Err()
	}
	if a.err != nil {
		return a.err
	}
	token, err := p.requestToken(ctx, url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {a.code},
		"code_verifier": {verifier},
		"client_id":     {p.ClientID},
		"client_secret": {p.ClientSecret},
		"redirect_uri":  {redirect},
	})
	if err != nil {
		return fmt.Errorf(
			"google ads: sign in: %w",
			err,
		)
	}
	if token.RefreshToken == "" {
		return errors.New("google ads: sign in: google returned no refresh token")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.RefreshToken = token.RefreshToken
	p.token = token.AccessToken
	p.expires = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	return nil
}

// Check reports whether Google accepts the credentials, by exchanging the
// refresh token for an access token.
func (p *Platform) Check(ctx context.Context) error {
	_, err := p.accessToken(ctx)
	return err
}

// token is the answer of the token endpoint.
type token struct {
	AccessToken  string `json:"access_token"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`

	Error            string `json:"error"`
	ErrorDescription string `json:"error_description"`
}

// requestToken posts a grant to the token endpoint.
func (p *Platform) requestToken(ctx context.Context, form url.Values) (t token, err error) {
	endpoint := p.TokenEndpoint
	if endpoint == "" {
		endpoint = DefaultTokenEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return t, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return t, err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return t, err
	}
	// A body that does not decode leaves the fields zero, and the status
	// speaks for it.
	_ = json.Unmarshal(data, &t)
	if resp.StatusCode != http.StatusOK || t.AccessToken == "" {
		return t, errors.New(
			strings.TrimSpace(resp.Status + " " + t.Error + " " + t.ErrorDescription),
		)
	}
	return t, nil
}
