package tunnel

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// The paths of a relay a machine pairs with an agent at, each with a
// [PairMessage] posted as JSON. A pairing is no part of a tunnel's
// connection, and is made whether or not one is there.
const (
	// PairPath is where the code a person read on the relay's page is
	// sent, and answered with the [Agent] it is of.
	PairPath = "/pair"

	// PairAnswerPath is where the grant the machine made for that agent
	// is sent, or none where the person said no.
	PairAnswerPath = "/pair/answer"
)

// maxPairAnswer is the most of a relay's answer that is read.
const maxPairAnswer = 64 << 10

// PairMessage is what a machine posts to a relay to pair.
type PairMessage struct {
	// Algorithm is what Key is a key of and Signature a signature by, as
	// [AlgorithmEd25519].
	Algorithm string `json:"algorithm"`
	Key       string `json:"key"`

	// Code is the pairing code.
	Code string `json:"code"`

	// Grant is the id of the grant the machine made for the agent, at
	// [PairAnswerPath]. It is optional.
	//
	// Zero means the agent is given none.
	Grant string `json:"grant,omitempty"`

	// Signature is the key's, as [ProvePair] makes it.
	Signature string `json:"signature"`
}

// Agent is the agent a pairing code is of, as the relay read it.
type Agent struct {
	// ClientID is the address of the document the agent says who it is
	// in, and ClientName the name that document gives it.
	ClientID   string `json:"client_id"`
	ClientName string `json:"client_name"`

	// RedirectHost is the host the person is sent back to, with what
	// lets the agent in.
	RedirectHost string `json:"redirect_host"`
}

// PairError is the error of a pairing the relay did not take, and what
// the relay answers one with, as JSON.
type PairError struct {
	// Reason is [ReasonCode], [ReasonCodes], [ReasonProof] or
	// [ReasonAlgorithm].
	Reason string `json:"reason"`
}

// Error implements error.
func (e *PairError) Error() string {
	return "the relay did not take the pairing: " + e.Reason
}

// pairContext keeps a signature made for a pairing from being one of
// anything else the key signs, a tunnel's proof too.
const pairContext = "adfile tunnel pair v1\n"

// ProvePair signs what a machine posts to a relay's path: the code and
// the grant, and the host the relay is reached at. There is no nonce:
// the code is the relay's own, is good once and not for long.
func ProvePair(key ed25519.PrivateKey, host, path, code, grant string) string {
	sig := ed25519.Sign(key, pairText(host, path, code, grant))
	return base64.RawURLEncoding.EncodeToString(sig)
}

// VerifyPair reports whether proof is the key's, of what [ProvePair]
// signs.
func VerifyPair(key ed25519.PublicKey, host, path, code, grant, proof string) bool {
	sig, err := base64.RawURLEncoding.DecodeString(proof)
	if err != nil {
		return false
	}
	return ed25519.Verify(key, pairText(host, path, code, grant), sig)
}

func pairText(host, path, code, grant string) []byte {
	return []byte(pairContext + strings.Join([]string{
		AlgorithmEd25519, host, path, code, grant,
	}, "\n"))
}

// Pairer pairs a machine with agents at a relay.
type Pairer struct {
	// Key is the tunnel's key, whose public half a token is of.
	Key ed25519.PrivateKey

	// URL is the relay's address, as https://relay.example, and Host
	// the host in it, which the signatures cover.
	URL  string
	Host string

	// HTTP is what the relay is asked with. It is optional.
	//
	// Zero means [http.DefaultClient].
	HTTP *http.Client
}

// ClaimRequest is a code to claim.
type ClaimRequest struct {
	// Code is the pairing code, as the relay's page shows it less the
	// space.
	Code string
}

// Claim says that a pairing code was typed at this machine, and returns
// the agent the code is of. From then the code is of this machine's key
// alone. The error is a [*PairError] where the relay did not take it.
func (p *Pairer) Claim(ctx context.Context, req ClaimRequest) (*Agent, error) {
	var agent Agent
	err := p.post(ctx, PairPath, &PairMessage{
		Code: req.Code,
	}, &agent)
	if err != nil {
		return nil, err
	}
	return &agent, nil
}

// AnswerRequest is the answer to the agent of a claimed code.
type AnswerRequest struct {
	Code string

	// Grant is the id of the grant made for the agent. It is optional.
	//
	// Zero means the agent is given none.
	Grant string
}

// Answer says which grant the agent of a claimed code is given, or
// none, and the person at the relay's page is sent back to the agent
// with it. The error is a [*PairError] where the relay did not take it.
func (p *Pairer) Answer(ctx context.Context, req AnswerRequest) error {
	return p.post(ctx, PairAnswerPath, &PairMessage{
		Code:  req.Code,
		Grant: req.Grant,
	}, nil)
}

// post signs a message and posts it to a path of the relay, and reads
// the answer into v unless it is nil.
func (p *Pairer) post(ctx context.Context, path string, m *PairMessage, v any) error {
	m.Algorithm = AlgorithmEd25519
	m.Key = EncodeKey(p.Key.Public().(ed25519.PublicKey))
	m.Signature = ProvePair(p.Key, p.Host, path, m.Code, m.Grant)
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	url := strings.TrimRight(p.URL, "/") + path
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return err
	}
	hr.Header.Set("Content-Type", "application/json")
	client := p.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(hr)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxPairAnswer))
	if err != nil {
		return err
	}
	if res.StatusCode != http.StatusOK {
		var perr PairError
		if json.Unmarshal(data, &perr) == nil && perr.Reason != "" {
			return &perr
		}
		// What answered is no relay, or not one of this protocol.
		return fmt.Errorf(
			"tunnel: %s answered %s",
			url, res.Status,
		)
	}
	if v == nil {
		return nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf(
			"tunnel: %s: %w",
			url, err,
		)
	}
	return nil
}
