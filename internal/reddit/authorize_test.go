package reddit

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestAuthorize(t *testing.T) {
	for _, test := range []struct {
		name string

		// loopback has the redirect URL on this machine, where the
		// sign-in comes back by itself; else pasted is what the user
		// copies from the browser, with "{state}" for the sign-in's
		// state.
		loopback bool
		pasted   string

		expToken string
		expErr   string
	}{
		{
			name:     "the browser comes back to this machine",
			loopback: true,
			expToken: "refresh",
		},
		{
			name:     "the address the browser ends at is pasted",
			pasted:   "https://example.com/callback?state={state}&code=code#_",
			expToken: "refresh",
		},
		{
			name:     "the code alone is pasted",
			pasted:   " code ",
			expToken: "refresh",
		},
		{
			name:   "an address of another sign-in",
			pasted: "https://example.com/callback?state=other&code=code",
			expErr: "reddit ads: sign in: the url is of another sign-in than this one",
		},
		{
			name:   "access that was not granted",
			pasted: "https://example.com/callback?state={state}&error=access_denied",
			expErr: "reddit ads: sign in: access was not granted: access_denied",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			redirect := "https://example.com/callback"
			if test.loopback {
				redirect = "http://" + freeAddr(t) + "/callback"
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if err := r.ParseForm(); err != nil {
					t.Error(err)
				}
				if id, secret, _ := r.BasicAuth(); id != "app" || secret != "secret" {
					t.Errorf("token request as %q with secret %q", id, secret)
				}
				for name, exp := range map[string]string{
					"grant_type":   "authorization_code",
					"code":         "code",
					"redirect_uri": redirect,
				} {
					if act := r.PostForm.Get(name); act != exp {
						t.Errorf("token parameter %s: %q; want %q", name, act, exp)
					}
				}
				fmt.Fprint(w, `{"access_token": "access", "expires_in": 3600, "refresh_token": "refresh"}`)
			}))
			defer api.Close()

			p := &Platform{
				ClientID:      "app",
				ClientSecret:  "secret",
				RedirectURI:   redirect,
				TokenEndpoint: api.URL,
			}
			var state string
			err := p.Authorize(t.Context(), AuthorizeRequest{
				Open: func(page string) error {
					u, err := url.Parse(page)
					if err != nil {
						return err
					}
					q := u.Query()
					state = q.Get("state")
					if act, exp := q.Get("duration"), "permanent"; act != exp {
						t.Errorf("sign-in parameter duration: %q; want %q", act, exp)
					}
					if !test.loopback {
						return nil
					}
					// The user allows access, and Reddit sends the
					// browser back.
					resp, err := http.Get(redirect + "?" + url.Values{
						"state": {state},
						"code":  {"code"},
					}.Encode())
					if err != nil {
						return err
					}
					defer resp.Body.Close()
					_, err = io.Copy(io.Discard, resp.Body)
					return err
				},
				Paste: func(context.Context) (string, error) {
					u, err := url.Parse(test.pasted)
					if err != nil || u.Scheme == "" {
						return test.pasted, nil
					}
					q := u.Query()
					if q.Get("state") == "{state}" {
						q.Set("state", state)
					}
					u.RawQuery = q.Encode()
					return u.String(), nil
				},
			})
			var actErr string
			if err != nil {
				actErr = err.Error()
			}
			if actErr != test.expErr {
				t.Fatalf("error: %q; want %q", actErr, test.expErr)
			}
			if act := p.RefreshToken; act != test.expToken {
				t.Errorf("refresh token: %q; want %q", act, test.expToken)
			}
		})
	}
}

// freeAddr returns an address on this machine that nothing listens at.
func freeAddr(t *testing.T) string {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}
