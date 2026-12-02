package relay

import (
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/url"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

// maxPairMessage is the most of what a machine posts that is read.
const maxPairMessage = 16 << 10

// servePair is a machine saying the code a person typed at it, and is
// answered with the agent the code is of. From then the code is of the
// machine's key alone, and the machine answers at [tunnel.PairAnswerPath].
func (r *Relay) servePair(w http.ResponseWriter, hr *http.Request) {
	m, key, ok := r.pairMessage(w, hr, tunnel.PairPath)
	if !ok {
		return
	}
	now := r.now()
	a := &r.auth
	a.mu.Lock()
	p := a.byCode[m.Code]
	var reason string
	switch {
	case a.guessed(key, now) >= maxWrongCodes:
		reason = tunnel.ReasonCodes

	// A code another key claimed is as one that never was.
	case p == nil || !now.Before(p.expires) || p.key != "" && p.key != key:
		reason = tunnel.ReasonCode
		a.guess(key, now)

	default:
		p.key = key
	}
	a.mu.Unlock()

	switch reason {
	case "":
	case tunnel.ReasonCodes:
		writePairError(w, http.StatusTooManyRequests, reason)
		return
	default:
		writePairError(w, http.StatusNotFound, reason)
		return
	}
	host := p.redirectURI
	if u, err := url.Parse(p.redirectURI); err == nil {
		host = u.Host
	}
	writeJSON(w, http.StatusOK, tunnel.Agent{
		ClientID:     p.client.ID,
		ClientName:   p.client.Name,
		RedirectHost: host,
	})
}

// servePairAnswer is a machine saying which grant the agent of the code
// it claimed is given, or none. The person at the page is sent back to
// the agent with it, and the code is good no longer.
func (r *Relay) servePairAnswer(w http.ResponseWriter, hr *http.Request) {
	m, key, ok := r.pairMessage(w, hr, tunnel.PairAnswerPath)
	if !ok {
		return
	}
	now := r.now()
	a := &r.auth
	a.mu.Lock()
	p := a.byCode[m.Code]
	if p == nil || !now.Before(p.expires) || p.key != key {
		a.mu.Unlock()
		writePairError(w, http.StatusNotFound, tunnel.ReasonCode)
		return
	}
	delete(a.byCode, m.Code)
	if m.Grant == "" || len(m.Grant) > maxGrantLen {
		p.location = r.back(p.redirectURI, p.state, "error", "access_denied")
	} else {
		code := rand.Text()
		a.codes[code] = &exchange{
			expires:     now.Add(codeLifetime),
			clientID:    p.client.ID,
			redirectURI: p.redirectURI,
			challenge:   p.challenge,
			key:         key,
			grant:       m.Grant,
		}
		p.location = r.back(p.redirectURI, p.state, "code", code)
	}
	a.mu.Unlock()
	writeJSON(w, http.StatusOK, struct{}{})
}

// pairMessage reads what a machine posted to a path and returns it with
// the machine's key, as the relay writes one, where the signature is the
// key's. Otherwise the machine is answered and ok is false.
func (r *Relay) pairMessage(w http.ResponseWriter, hr *http.Request, path string) (m *tunnel.PairMessage, key string, ok bool) {
	w.Header().Set("Cache-Control", "no-store")
	m = new(tunnel.PairMessage)
	body := http.MaxBytesReader(w, hr.Body, maxPairMessage)
	if err := json.NewDecoder(body).Decode(m); err != nil {
		http.Error(w, "the body is not a pairing message", http.StatusBadRequest)
		return nil, "", false
	}
	if m.Algorithm != tunnel.AlgorithmEd25519 {
		writePairError(w, http.StatusBadRequest, tunnel.ReasonAlgorithm)
		return nil, "", false
	}
	pub, err := tunnel.DecodeKey(m.Key)
	if err != nil || !tunnel.VerifyPair(pub, r.Host, path, m.Code, m.Grant, m.Signature) {
		writePairError(w, http.StatusUnauthorized, tunnel.ReasonProof)
		return nil, "", false
	}
	return m, tunnel.EncodeKey(pub), true
}

func writePairError(w http.ResponseWriter, status int, reason string) {
	writeJSON(w, status, tunnel.PairError{
		Reason: reason,
	})
}

// guessed returns how many codes of no agent a key sent of late. It is
// called with the lock held.
func (a *auth) guessed(key string, now time.Time) int {
	g := a.wrong[key]
	if g == nil {
		return 0
	}
	if now.Sub(g.since) >= pairingLifetime {
		delete(a.wrong, key)
		return 0
	}
	return g.n
}

// guess counts a code of no agent against a key. It is called with the
// lock held, after guessed.
func (a *auth) guess(key string, now time.Time) {
	if a.wrong == nil {
		a.wrong = make(map[string]*guesses)
	}
	g := a.wrong[key]
	if g == nil {
		// A key costs nothing to make, so the count is no defence of its
		// own and is not let grow without end: all are forgotten before
		// there are too many to keep.
		if len(a.wrong) >= maxWaiting {
			clear(a.wrong)
		}
		g = &guesses{
			since: now,
		}
		a.wrong[key] = g
	}
	g.n++
}
