// Package tunnel is the protocol a relay and the `ad tunnel` of a person's
// machine speak, and the machine's end of it: the messages, the proof of
// the tunnel's key, and a [Client] that answers what a relay passes on
// with an MCP server. The design is docs/tunnel.md.
package tunnel

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
)

// Version is the version of the protocol, which a relay says in its
// hello.
const Version = 1

// AlgorithmEd25519 names the one algorithm a tunnel's key is of today.
// A tunnel says its key's with the proof, so that a key of another, as
// ML-DSA, is a new name and no new protocol.
const AlgorithmEd25519 = "ed25519"

// The types of a [Message].
const (
	// TypeHello opens a connection: the relay's nonce and version.
	TypeHello = "hello"

	// TypeAuth is the tunnel's key and its proof.
	TypeAuth = "auth"

	// TypeReady says that the relay passes requests on from now.
	TypeReady = "ready"

	// TypeBye is the relay's last message, with the reason it ends the
	// connection.
	TypeBye = "bye"

	// TypeRequest is an agent's JSON-RPC message, as it was sent.
	TypeRequest = "request"

	// TypeNotify is a notification about a request that is not answered
	// yet.
	TypeNotify = "notify"

	// TypeResponse ends a request with its JSON-RPC response, or with no
	// message where the agent's was a notification.
	TypeResponse = "response"

	// TypeRefused ends a request of a grant the machine does not have.
	TypeRefused = "refused"

	// TypeCancel says that the agent no longer waits for a request.
	TypeCancel = "cancel"
)

// The reasons of a bye, and of a [PairError].
const (
	// ReasonVersion says that the two ends speak different versions.
	ReasonVersion = "version"

	// ReasonProof says that the proof is not of the key.
	ReasonProof = "proof"

	// ReasonAlgorithm says that the relay takes no key of the algorithm
	// the tunnel named.
	ReasonAlgorithm = "algorithm"

	// ReasonEndpoint says that a tunnel named no endpoint, too many, or
	// one whose name is none ([EndpointID]); and, of a pairing, that
	// the agent asked for another endpoint than the machine's.
	ReasonEndpoint = "endpoint"

	// ReasonReplaced says that another connection serves an endpoint
	// this one did.
	ReasonReplaced = "replaced"

	// ReasonCode says that a pairing code is of no agent that waits: it
	// was mistyped, was used, or is older than a relay keeps one.
	ReasonCode = "code"

	// ReasonCodes says that the key sent too many codes that were of no
	// agent.
	ReasonCodes = "codes"
)

// Message is a message of the protocol: one JSON object, whose type says
// which of the other fields it has.
type Message struct {
	Type string `json:"type"`

	Nonce   string `json:"nonce,omitempty"`
	Version int    `json:"version,omitempty"`

	// Algorithm is what Key is a key of and Signature a signature by, as
	// [AlgorithmEd25519].
	Algorithm string `json:"algorithm,omitempty"`
	Key       string `json:"key,omitempty"`
	Signature string `json:"signature,omitempty"`
	Reason    string `json:"reason,omitempty"`

	// Endpoints are the names of the endpoints a tunnel serves, with
	// its proof.
	Endpoints [][]string `json:"endpoints,omitempty"`

	// ID is the relay's name for a request in flight. The ids of JSON-RPC
	// are the agent's and are inside Message.
	ID uint64 `json:"id,omitempty"`

	// Endpoint is the id of the endpoint a request is to, as
	// [EndpointID] makes it.
	Endpoint string `json:"endpoint,omitempty"`

	Grant string `json:"grant,omitempty"`

	// Protocol is the revision of MCP an agent said its request is of,
	// empty where it said none.
	Protocol string `json:"protocol,omitempty"`

	Message json.RawMessage `json:"message,omitempty"`
}

// Conn is a connection that carries messages whole and in order. Close
// ends a Read that waits. A Write is not called while another is.
type Conn interface {
	Read() (*Message, error)
	Write(*Message) error
	Close() error
}

// ByeError is the error of a connection the relay ended.
type ByeError struct {
	Reason string
}

// Error implements error.
func (e *ByeError) Error() string {
	return "the relay ended the connection: " + e.Reason
}

// proofContext keeps a signature made here from being one of anything
// else the key signs.
const proofContext = "adfile tunnel v1\n"

const (
	// MaxEndpoints is the most endpoints one connection serves.
	MaxEndpoints = 64

	// maxNameWords and maxNameWord are the most words an endpoint's
	// name has, and the most bytes a word.
	maxNameWords = 8
	maxNameWord  = 128

	// endpointContext keeps the hash an id is from being one of
	// anything else.
	endpointContext = "adfile tunnel endpoint v1\n"

	// endpointIDSize is the bytes of the hash an id is written of.
	endpointIDSize = 16
)

// endpointEncoding is how an id is written: letters and digits that an
// address has as they are, in lower case.
var endpointEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

// ErrEndpointName is the error of a name that is none of an endpoint.
var ErrEndpointName = errors.New(
	"tunnel: an endpoint's name is of 8 words at most, each of 1 to 128 bytes",
)

// EndpointID returns the id of an endpoint: of one MCP server behind a
// key, which an agent reaches at an address of its own. It is a hash of
// the key and the name, a list of words in order that may be of none,
// each hashed with its length so that no two names read as one. The id
// says nothing of the name, is the same every time, and is made again
// by whoever is told the key and the name. The error is
// [ErrEndpointName].
func EndpointID(key ed25519.PublicKey, name []string) (string, error) {
	if len(name) > maxNameWords {
		return "", ErrEndpointName
	}
	h := sha256.New()
	h.Write([]byte(endpointContext))
	h.Write([]byte(AlgorithmEd25519))
	h.Write([]byte{'\n'})
	h.Write(key)
	h.Write([]byte{byte(len(name))})
	for _, word := range name {
		if len(word) == 0 || len(word) > maxNameWord {
			return "", ErrEndpointName
		}
		h.Write([]byte{byte(len(word))})
		h.Write([]byte(word))
	}
	return endpointEncoding.EncodeToString(h.Sum(nil)[:endpointIDSize]), nil
}

// DecodeEndpointID returns the bytes an id is written of, and whether
// it is one: a token has them.
func DecodeEndpointID(id string) ([]byte, bool) {
	b, err := endpointEncoding.DecodeString(id)
	if err != nil || len(b) != endpointIDSize || endpointEncoding.EncodeToString(b) != id {
		return nil, false
	}
	return b, true
}

// EncodeEndpointID returns the id that is written of bytes, as
// [DecodeEndpointID] returns them.
func EncodeEndpointID(b []byte) string {
	return endpointEncoding.EncodeToString(b)
}

// EncodeKey returns a public key as a message has it.
func EncodeKey(key ed25519.PublicKey) string {
	return base64.RawURLEncoding.EncodeToString(key)
}

// DecodeKey returns the public key a message has.
func DecodeKey(s string) (ed25519.PublicKey, error) {
	key, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(key) != ed25519.PublicKeySize {
		return nil, errors.New("tunnel: malformed key")
	}
	return key, nil
}

// ProveRequest is what a tunnel's proof is of.
type ProveRequest struct {
	// Host is the relay as it was dialed, and Nonce what the relay
	// said in its hello. The host is signed so that a relay cannot
	// pass the proof on to another and stand in for the tunnel there.
	Host  string
	Nonce string

	// Endpoints are the ids of the endpoints the tunnel serves, in the
	// order it names them.
	Endpoints []string
}

// Prove signs what a tunnel says to a relay when it connects.
func Prove(key ed25519.PrivateKey, req ProveRequest) string {
	sig := ed25519.Sign(key, proofText(req))
	return base64.RawURLEncoding.EncodeToString(sig)
}

// Verify reports whether proof is the key's, of the request.
func Verify(key ed25519.PublicKey, req ProveRequest, proof string) bool {
	sig, err := base64.RawURLEncoding.DecodeString(proof)
	if err != nil {
		return false
	}
	return ed25519.Verify(key, proofText(req), sig)
}

// proofText is what a proof signs. The algorithm is in it, so that a
// signature is of no use as one by another. An id has no line break in
// it, and a host and a nonce are the relay's own.
func proofText(req ProveRequest) []byte {
	lines := append([]string{
		AlgorithmEd25519, req.Host, req.Nonce,
	}, req.Endpoints...)
	return []byte(proofContext + strings.Join(lines, "\n"))
}

// Pipe returns the two ends of a connection in memory, as [net.Pipe]
// does: what is written at one is read at the other. Closing either
// closes both.
func Pipe() (Conn, Conn) {
	var (
		ab   = make(chan *Message)
		ba   = make(chan *Message)
		done = make(chan struct{})
		once sync.Once
	)
	closed := func() {
		once.Do(func() {
			close(done)
		})
	}
	a := &pipe{
		r:     ba,
		w:     ab,
		done:  done,
		close: closed,
	}
	b := &pipe{
		r:     ab,
		w:     ba,
		done:  done,
		close: closed,
	}
	return a, b
}

type pipe struct {
	r     <-chan *Message
	w     chan<- *Message
	done  <-chan struct{}
	close func()
}

func (p *pipe) Read() (*Message, error) {
	select {
	case m := <-p.r:
		return m, nil
	case <-p.done:
		return nil, io.EOF
	}
}

func (p *pipe) Write(m *Message) error {
	// What is read is another value than what was written, as it is over
	// a network.
	c := *m
	select {
	case p.w <- &c:
		return nil
	case <-p.done:
		return io.ErrClosedPipe
	}
}

func (p *pipe) Close() error {
	p.close()
	return nil
}
