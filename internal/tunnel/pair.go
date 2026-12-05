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

	// Endpoint is the name of the endpoint the agent is to be let in
	// to, which may be of no words.
	Endpoint []string `json:"endpoint"`

	// Code is the pairing code.
	Code string `json:"code"`

	// Grant is the id of the grant the machine made for the agent, at
	// [PairAnswerPath]. It is optional.
	//
	// Zero means the agent is given none.
	Grant string `json:"grant,omitempty"`

	// Nonce is what the relay answered the code with ([Agent]), at
	// [PairAnswerPath].
	Nonce string `json:"nonce,omitempty"`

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

	// Nonce is the relay's, made for this pairing when its code was
	// typed at a machine: the answer is signed with it, so that an
	// answer is of one pairing and of no later one with the same code.
	Nonce string `json:"nonce"`
}

// PairError is the error of a pairing the relay did not take, and what
// the relay answers one with, as JSON.
type PairError struct {
	// Reason is [ReasonCode], [ReasonCodes], [ReasonProof],
	// [ReasonAlgorithm] or [ReasonEndpoint].
	Reason string `json:"reason"`
}

// Error implements error.
func (e *PairError) Error() string {
	return "the relay did not take the pairing: " + e.Reason
}

// pairContext keeps a signature made for a pairing from being one of
// anything else the key signs, a tunnel's proof too.
const pairContext = "adfile tunnel pair v1\n"

// ProvePairRequest is what a machine's signature of a pairing is of.
type ProvePairRequest struct {
	// Host is the host the relay is reached at, and Path the path of
	// it that is posted to.
	Host string
	Path string

	// Endpoint is the id of the endpoint the agent is let in to.
	Endpoint string

	Code  string
	Grant string

	// Nonce is the relay's of the pairing, in an answer. It is
	// optional.
	//
	// Zero means the code is said, and nothing is answered yet.
	Nonce string
}

// ProvePair signs what a machine posts to a relay's path. A code is
// said with no nonce, as saying it again changes nothing; an answer is
// signed with the one the relay gave for the code.
func ProvePair(key ed25519.PrivateKey, req ProvePairRequest) string {
	sig := ed25519.Sign(key, pairText(req))
	return base64.RawURLEncoding.EncodeToString(sig)
}

// VerifyPair reports whether proof is the key's, of what [ProvePair]
// signs.
func VerifyPair(key ed25519.PublicKey, req ProvePairRequest, proof string) bool {
	sig, err := base64.RawURLEncoding.DecodeString(proof)
	if err != nil {
		return false
	}
	return ed25519.Verify(key, pairText(req), sig)
}

func pairText(req ProvePairRequest) []byte {
	return []byte(pairContext + strings.Join([]string{
		AlgorithmEd25519, req.Host, req.Path, req.Endpoint, req.Code, req.Grant, req.Nonce,
	}, "\n"))
}

// Pairer pairs a machine with agents at a relay.
type Pairer struct {
	// Key is the tunnel's key, and Endpoint the name of the endpoint
	// of it an agent is let in to, which a token is then of.
	Key      ed25519.PrivateKey
	Endpoint []string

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

	// Nonce is what the relay answered the code with ([Agent]).
	Nonce string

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
		Nonce: req.Nonce,
	}, nil)
}

// post signs a message and posts it to a path of the relay, and reads
// the answer into v unless it is nil.
func (p *Pairer) post(ctx context.Context, path string, m *PairMessage, v any) error {
	public := p.Key.Public().(ed25519.PublicKey)
	endpoint, err := EndpointID(public, p.Endpoint)
	if err != nil {
		return err
	}
	m.Algorithm = AlgorithmEd25519
	m.Key = EncodeKey(public)
	// A name of no words is written as a list of none, and not left
	// out.
	m.Endpoint = append([]string{}, p.Endpoint...)
	m.Signature = ProvePair(p.Key, ProvePairRequest{
		Host:     p.Host,
		Path:     path,
		Endpoint: endpoint,
		Code:     m.Code,
		Grant:    m.Grant,
		Nonce:    m.Nonce,
	})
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
