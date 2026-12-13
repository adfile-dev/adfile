package relay

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

// The paths of a relay as an authorization server.
const (
	AuthorizationMetadataPath = "/.well-known/oauth-authorization-server"
	AuthorizePath             = "/authorize"
	TokenPath                 = "/token"
)

const (
	// TokenLifetime is how long an access token is good for. There is no
	// refresh token: after it a person pairs again.
	TokenLifetime = 30 * 24 * time.Hour

	// pairingLifetime is how long a pairing code may be typed for, and
	// codeLifetime how long an agent has to exchange what it was sent
	// back with.
	pairingLifetime = 5 * time.Minute
	codeLifetime    = time.Minute

	// maxWaiting is the most pairings and the most exchanges that wait at
	// a time: what waits is kept in memory.
	maxWaiting = 10000

	// maxWrongCodes is how many codes of no agent a key may send in the
	// time a code is good for.
	maxWrongCodes = 5

	// codeAlphabet is what a pairing code is made of: capitals and
	// digits, less those that are read as another.
	codeAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	codeLen      = 8
)

// Client is an agent as an OAuth client: what the document at its id
// says of it.
type Client struct {
	// ID is the client id, which is the address of the document.
	ID string `json:"client_id"`

	// Name is what a person is shown.
	Name string `json:"client_name"`

	// RedirectURIs are where a person may be sent back to.
	RedirectURIs []string `json:"redirect_uris"`
}

// auth is what a relay keeps as an authorization server, in memory alone:
// the pairings whose code waits to be typed or answered, and the
// exchanges that wait for the agent.
type auth struct {
	mu       sync.Mutex
	pairings map[string]*pairing
	byCode   map[string]*pairing
	codes    map[string]*exchange

	// wrong is the codes of no agent each key sent of late.
	wrong map[string]*guesses
}

// guesses are the codes of no agent a key sent, since a time.
type guesses struct {
	n     int
	since time.Time
}

// pairing is a person at the relay's page, sent there by an agent.
type pairing struct {
	id      string
	code    string
	expires time.Time

	client      *Client
	redirectURI string
	state       string
	challenge   string

	// endpoint is the id of the endpoint the agent asked for a token
	// of, by its address, empty where it asked at the relay's or named
	// nothing: then it is the one the machine named when the code was
	// typed at it.
	endpoint string

	// key is the key of the machine the code was typed at, empty until
	// it was. From then the code is that key's alone. nonce is made
	// then, and is what the machine's answer is signed with.
	key   string
	nonce string

	// location is where the person is sent back to, empty until the
	// machine answered.
	location string
}

// exchange is what an agent was sent back with, which it exchanges for a
// token once.
type exchange struct {
	expires time.Time

	clientID    string
	redirectURI string
	challenge   string

	// endpoint and grant are the endpoint's id and the grant the token
	// is of.
	endpoint string
	grant    string
}

func (r *Relay) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// resource returns the address of an endpoint, or the relay's where
// the id is empty, which is every endpoint's: it is what a token is
// for, as an agent names it (RFC 8707).
func (r *Relay) resource(endpoint string) string {
	return r.url() + EndpointPath(endpoint)
}

// endpointOf returns the id of the endpoint an address is of, as an
// agent names what it wants a token for, and whether the address is one
// of this relay's. At the relay's own address the id is empty: the
// endpoint is then the one of the machine that lets the agent in.
func (r *Relay) endpointOf(resource string) (string, bool) {
	if resource == r.resource("") {
		return "", true
	}
	id, ok := strings.CutPrefix(resource, r.url()+MCPPath+"/")
	if !ok {
		return "", false
	}
	if _, ok := tunnel.DecodeEndpointID(id); !ok {
		return "", false
	}
	return id, true
}

// serveResourceMetadata says which authorization server the tokens are
// from that are taken at the relay's address or at an endpoint's: this
// one (RFC 9728).
func (r *Relay) serveResourceMetadata(w http.ResponseWriter, hr *http.Request) {
	endpoint := hr.PathValue("endpoint")
	if endpoint != "" {
		if _, ok := tunnel.DecodeEndpointID(endpoint); !ok {
			http.NotFound(w, hr)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"resource":                 r.resource(endpoint),
		"authorization_servers":    []string{r.url()},
		"bearer_methods_supported": []string{"header"},
	})
}

// serveAuthorizationMetadata says how an agent gets a token (RFC 8414).
// An agent says who it is with a Client ID Metadata Document and is a
// public client; there is no registration and no refresh token.
func (r *Relay) serveAuthorizationMetadata(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"issuer":                                         r.url(),
		"authorization_endpoint":                         r.url() + AuthorizePath,
		"token_endpoint":                                 r.url() + TokenPath,
		"response_types_supported":                       []string{"code"},
		"grant_types_supported":                          []string{"authorization_code"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
	})
}

//go:embed authorize.html
var pages embed.FS

var authorizePage = template.Must(template.ParseFS(pages, "authorize.html"))

// page is what the pairing page shows.
type page struct {
	// Error is what is wrong with the request, and the rest is empty.
	Error string

	Client       string
	RedirectHost string

	// Code is the pairing code in two halves, as it is read aloud.
	Code [2]string

	// ID names the pairing to the page's script, Minutes is how long the
	// code is good for, and Nonce lets that one script run.
	ID      string
	Minutes int
	Nonce   string
}

func (r *Relay) writePage(w http.ResponseWriter, status int, p page) {
	p.Nonce = rand.Text()
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	// The page is shown in no frame, loads nothing, and runs its one
	// script: the code on it is for the person alone.
	h.Set("X-Frame-Options", "DENY")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy",
		"default-src 'none'; style-src 'unsafe-inline'; connect-src 'self';"+
			" script-src 'nonce-"+p.Nonce+"'; frame-ancestors 'none'; base-uri 'none'",
	)
	w.WriteHeader(status)
	authorizePage.Execute(w, p)
}

// serveAuthorize is where an agent sends a person to let it in. The page
// shows the agent and a code, which the person types at their `ad
// tunnel`; the page then sends them back to the agent.
func (r *Relay) serveAuthorize(w http.ResponseWriter, hr *http.Request) {
	q := hr.URL.Query()
	redirect := q.Get("redirect_uri")
	client, err := r.client(hr.Context(), q.Get("client_id"))
	if err != nil {
		r.writePage(w, http.StatusBadRequest, page{
			Error: err.Error(),
		})
		return
	}
	// A person is sent back only to where the agent's document says,
	// letter for letter: until that holds, nobody is sent anywhere.
	back, err := url.Parse(redirect)
	if err != nil || !redirectAllowed(client.RedirectURIs, back) {
		r.writePage(w, http.StatusBadRequest, page{
			Error: "The agent asked to be answered at an address that is not one of its own.",
		})
		return
	}
	state := q.Get("state")
	// An agent that asked at the relay's address, or names nothing, is
	// let in to the endpoint of the machine the code is typed at. One
	// that asked at an endpoint's is let in to that one alone.
	var (
		endpoint string
		known    = true
	)
	if res := q.Get("resource"); res != "" {
		endpoint, known = r.endpointOf(res)
	}
	var problem string
	switch {
	case q.Get("response_type") != "code":
		problem = "unsupported_response_type"
	case q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256":
		problem = "invalid_request"
	case !known:
		problem = "invalid_target"
	}
	if problem != "" {
		http.Redirect(w, hr, r.back(redirect, state, "error", problem), http.StatusFound)
		return
	}
	p := &pairing{
		id:          rand.Text(),
		code:        newCode(),
		expires:     r.now().Add(pairingLifetime),
		client:      client,
		redirectURI: redirect,
		state:       state,
		challenge:   q.Get("code_challenge"),
		endpoint:    endpoint,
	}
	if !r.auth.addPairing(p, r.now()) {
		r.writePage(w, http.StatusServiceUnavailable, page{
			Error: "Too many people are pairing just now. Try again in a few minutes.",
		})
		return
	}
	r.writePage(w, http.StatusOK, page{
		Client:       client.Name,
		RedirectHost: back.Host,
		Code:         [2]string{p.code[:codeLen/2], p.code[codeLen/2:]},
		ID:           p.id,
		Minutes:      int(pairingLifetime / time.Minute),
	})
}

// redirectAllowed reports whether an agent may be answered at an address:
// one its document has, letter for letter. An agent that runs on the
// person's machine listens on whatever port it was given, so an http
// address of that machine is one the document has but for the port (RFC
// 8252, section 7.3).
func redirectAllowed(registered []string, redirect *url.URL) bool {
	if slices.Contains(registered, redirect.String()) {
		return true
	}
	if !isLoopback(redirect) {
		return false
	}
	for _, s := range registered {
		u, err := url.Parse(s)
		if err != nil || !isLoopback(u) {
			continue
		}
		a, b := *u, *redirect
		a.Host, b.Host = a.Hostname(), b.Hostname()
		if a.String() == b.String() {
			return true
		}
	}
	return false
}

// isLoopback reports whether an address is an http one of the machine
// the browser is on.
func isLoopback(u *url.URL) bool {
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// serveAuthorizeStatus tells the pairing page whether the person may be
// sent back yet, and where.
func (r *Relay) serveAuthorizeStatus(w http.ResponseWriter, hr *http.Request) {
	var status struct {
		Location string `json:"location,omitempty"`
		Expired  bool   `json:"expired,omitempty"`
	}
	r.auth.mu.Lock()
	p := r.auth.pairings[hr.URL.Query().Get("id")]
	switch {
	case p == nil || !r.now().Before(p.expires) && p.location == "":
		status.Expired = true
	default:
		status.Location = p.location
	}
	r.auth.mu.Unlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, status)
}

// back returns the address a person is sent back to the agent at, with
// what the agent is told and who tells it (RFC 9207).
func (r *Relay) back(redirect, state, name, value string) string {
	u, err := url.Parse(redirect)
	if err != nil {
		return redirect
	}
	q := u.Query()
	q.Set(name, value)
	if state != "" {
		q.Set("state", state)
	}
	q.Set("iss", r.url())
	u.RawQuery = q.Encode()
	return u.String()
}

// serveToken is where an agent exchanges what it was sent back with for
// a token, and proves it is the one that asked (PKCE).
func (r *Relay) serveToken(w http.ResponseWriter, hr *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	hr.Body = http.MaxBytesReader(w, hr.Body, 64<<10)
	if err := hr.ParseForm(); err != nil {
		writeJSON(w, http.StatusBadRequest, oauthError("invalid_request"))
		return
	}
	form := hr.PostForm
	if form.Get("grant_type") != "authorization_code" {
		writeJSON(w, http.StatusBadRequest, oauthError("unsupported_grant_type"))
		return
	}
	a := &r.auth
	a.mu.Lock()
	x := a.codes[form.Get("code")]
	// Whatever is wrong with the rest, the code was used.
	delete(a.codes, form.Get("code"))
	a.mu.Unlock()

	verifier := sha256.Sum256([]byte(form.Get("code_verifier")))
	challenge := base64.RawURLEncoding.EncodeToString(verifier[:])
	switch {
	case x == nil,
		!r.now().Before(x.expires),
		x.clientID != form.Get("client_id"),
		x.redirectURI != form.Get("redirect_uri"),
		subtle.ConstantTimeCompare([]byte(challenge), []byte(x.challenge)) != 1:
		writeJSON(w, http.StatusBadRequest, oauthError("invalid_grant"))
		return
	}
	// The token is of the endpoint the machine let the agent in to,
	// and of no other the agent may name here: it names the relay's
	// address, that endpoint's, or nothing.
	res := form.Get("resource")
	if res != "" && res != r.resource("") && res != r.resource(x.endpoint) {
		writeJSON(w, http.StatusBadRequest, oauthError("invalid_target"))
		return
	}
	if r.Signing == nil {
		writeJSON(w, http.StatusServiceUnavailable, oauthError("server_error"))
		return
	}
	token, err := r.Signing.Sign(r.Host, Token{
		Endpoint: x.endpoint,
		Grant:    x.grant,
		Expires:  r.now().Add(TokenLifetime),
	})
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, oauthError("server_error"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"access_token": token,
		"token_type":   "Bearer",
		"expires_in":   int(TokenLifetime / time.Second),
	})
}

func oauthError(code string) map[string]string {
	return map[string]string{
		"error": code,
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// addPairing keeps a pairing, and reports whether there was room for it.
// What expired is forgotten first.
func (a *auth) addPairing(p *pairing, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pairings == nil {
		a.pairings = make(map[string]*pairing)
		a.byCode = make(map[string]*pairing)
		a.codes = make(map[string]*exchange)
	}
	for id, old := range a.pairings {
		// One that was answered is kept a while longer, for its page to
		// learn of it.
		if now.After(old.expires.Add(pairingLifetime)) {
			delete(a.pairings, id)
			// Its code may be another's by now.
			if a.byCode[old.code] == old {
				delete(a.byCode, old.code)
			}
		}
	}
	for code, x := range a.codes {
		if !now.Before(x.expires) {
			delete(a.codes, code)
		}
	}
	if len(a.pairings) >= maxWaiting || len(a.codes) >= maxWaiting {
		return false
	}
	// A code that is another's just now is made again.
	for a.byCode[p.code] != nil {
		p.code = newCode()
	}
	a.pairings[p.id] = p
	a.byCode[p.code] = p
	return true
}

// newCode returns a pairing code.
func newCode() string {
	var raw [codeLen]byte
	rand.Read(raw[:])
	code := make([]byte, codeLen)
	for i, b := range raw {
		// 31 letters of 256 values: the first 8 values come once more
		// than the rest, which is nothing a code is guessed by.
		code[i] = codeAlphabet[int(b)%len(codeAlphabet)]
	}
	return string(code)
}

// client returns the agent a client id is of, from the document at it.
func (r *Relay) client(ctx context.Context, id string) (*Client, error) {
	u, err := url.Parse(id)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path == "" || u.Path == "/" || u.Fragment != "" || u.User != nil {
		return nil, errAgent("The agent did not say who it is in a way this relay reads.")
	}
	if r.Agents == nil || !r.Agents(tunnel.AgentHost(id)) {
		return nil, errAgent("This relay does not pair with agents of " + u.Hostname() + ".")
	}
	fetch := r.Fetch
	if fetch == nil {
		fetch = FetchClient
	}
	c, err := fetch(ctx, id)
	if err != nil {
		return nil, errAgent("What the agent says of itself could not be read.")
	}
	// The document is of the id that names it, and of no other.
	if c.ID != id || c.Name == "" || len(c.RedirectURIs) == 0 {
		return nil, errAgent("What the agent says of itself does not hold.")
	}
	return c, nil
}

// errAgent is an error a person is shown on the pairing page.
type errAgent string

func (e errAgent) Error() string { return string(e) }
