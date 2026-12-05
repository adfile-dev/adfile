// Package relay is the relay's end of a tunnel: it keeps the tunnels that
// are connected now, each by the endpoints it serves, and passes an
// agent's request on to the one that serves the endpoint asked. It knows
// nothing of what is asked. The design is docs/tunnel.md.
package relay

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

var (
	// ErrAway is the error of a request to a tunnel that is not
	// connected, or that went away before it answered.
	ErrAway = errors.New("relay: the tunnel is not connected")

	// ErrTimeout is the error of a request a connected tunnel did not
	// answer in time.
	ErrTimeout = errors.New("relay: the tunnel did not answer in time")

	// ErrRefused is the error of a request whose grant the tunnel does
	// not have.
	ErrRefused = errors.New("relay: the tunnel does not have the grant")
)

// Relay passes requests on to the tunnels connected to it.
type Relay struct {
	// Host is the name tunnels dial the relay at, which their proofs cover.
	Host string

	// Timeout is how long a tunnel has to answer a request, and to prove its
	// key. It is optional.
	//
	// Zero means a minute.
	Timeout time.Duration

	// Signing is the keys an agent's token is signed with. It is
	// optional.
	//
	// Zero means no token is good, and no agent is answered.
	Signing *Signing

	// Now is the clock tokens expire by. It is optional.
	//
	// Zero means the machine's.
	Now func() time.Time

	// Agents reports whether the relay pairs with an agent whose
	// document, in which it says who it is, is at a host. It is
	// optional.
	//
	// Zero means it pairs with none.
	Agents func(host string) bool

	// Fetch reads the document at a client id. It is optional.
	//
	// Zero means [FetchClient].
	Fetch func(ctx context.Context, id string) (*Client, error)

	// Limiter says how much may be asked from one address. It is
	// optional.
	//
	// Zero means nothing is limited.
	Limiter Limiter

	// AddrHeader is the header a proxy before the relay writes the
	// client's address in, as X-Forwarded-For: the last address it has
	// is the one counted for. It is optional, and is set only where
	// such a proxy is all that reaches the relay: anybody else writes
	// the header as they like.
	//
	// Zero means the address a request came from.
	AddrHeader string

	// tunnels are the connections by the id of each endpoint they
	// serve.
	mu      sync.Mutex
	tunnels map[string]*conn

	auth auth
}

func (r *Relay) timeout() time.Duration {
	if r.Timeout == 0 {
		return time.Minute
	}
	return r.Timeout
}

// ServeTunnel has a tunnel prove its key on a connection, and then keeps
// it as the one that serves the endpoints it named until the connection
// ends or ctx is done. It closes the connection. A tunnel that serves an
// endpoint another does replaces that one, whole.
func (r *Relay) ServeTunnel(ctx context.Context, c tunnel.Conn) error {
	stop := context.AfterFunc(ctx, func() {
		c.Close()
	})
	defer stop()
	defer c.Close()

	t := &conn{
		conn:    c,
		gone:    make(chan struct{}),
		pending: make(map[uint64]*request),
	}
	defer close(t.gone)

	endpoints, err := r.prove(t)
	if err != nil {
		return err
	}
	r.mu.Lock()
	if r.tunnels == nil {
		r.tunnels = make(map[string]*conn)
	}
	var replaced []*conn
	for _, id := range endpoints {
		old := r.tunnels[id]
		if old != nil && !slices.Contains(replaced, old) {
			replaced = append(replaced, old)
		}
		r.tunnels[id] = t
	}
	r.mu.Unlock()
	for _, old := range replaced {
		old.bye(tunnel.ReasonReplaced)
	}
	defer func() {
		r.mu.Lock()
		for _, id := range endpoints {
			if r.tunnels[id] == t {
				delete(r.tunnels, id)
			}
		}
		r.mu.Unlock()
	}()

	err = t.write(&tunnel.Message{
		Type: tunnel.TypeReady,
	})
	if err != nil {
		return err
	}
	for {
		m, err := c.Read()
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		switch m.Type {
		case tunnel.TypeNotify, tunnel.TypeResponse, tunnel.TypeRefused:
			t.deliver(m)
		}
	}
}

// prove returns the ids of the endpoints a tunnel serves, once it proved
// to have the key they are of.
func (r *Relay) prove(t *conn) ([]string, error) {
	// A connection that says nothing is not kept.
	timer := time.AfterFunc(r.timeout(), func() {
		t.conn.Close()
	})
	defer timer.Stop()

	nonce := rand.Text()
	err := t.write(&tunnel.Message{
		Type:    tunnel.TypeHello,
		Nonce:   nonce,
		Version: tunnel.Version,
	})
	if err != nil {
		return nil, err
	}
	auth, err := t.conn.Read()
	if err != nil {
		return nil, err
	}
	if auth.Type != tunnel.TypeAuth {
		t.bye(tunnel.ReasonProof)
		return nil, errors.New("relay: the tunnel did not prove a key")
	}
	if auth.Algorithm != tunnel.AlgorithmEd25519 {
		t.bye(tunnel.ReasonAlgorithm)
		return nil, errors.New("relay: the key is of an algorithm not taken")
	}
	key, err := tunnel.DecodeKey(auth.Key)
	if err != nil {
		t.bye(tunnel.ReasonProof)
		return nil, errors.New("relay: the proof is not of the key")
	}
	// The ids are made here, of the key that is proved: a tunnel serves
	// no endpoint of another's key, whatever it names.
	if len(auth.Endpoints) == 0 || len(auth.Endpoints) > tunnel.MaxEndpoints {
		t.bye(tunnel.ReasonEndpoint)
		return nil, errors.New("relay: the tunnel serves no endpoint, or too many")
	}
	ids := make([]string, len(auth.Endpoints))
	for i, name := range auth.Endpoints {
		id, err := tunnel.EndpointID(key, name)
		if err != nil || slices.Contains(ids[:i], id) {
			t.bye(tunnel.ReasonEndpoint)
			return nil, errors.New("relay: the tunnel named what is no endpoint")
		}
		ids[i] = id
	}
	proof := tunnel.ProveRequest{
		Host:      r.Host,
		Nonce:     nonce,
		Endpoints: ids,
	}
	if !tunnel.Verify(key, proof, auth.Signature) {
		t.bye(tunnel.ReasonProof)
		return nil, errors.New("relay: the proof is not of the key")
	}
	return ids, nil
}

// DoRequest is a request to pass on to a tunnel.
type DoRequest struct {
	// Endpoint is the id of the endpoint asked, as [tunnel.EndpointID]
	// makes it.
	Endpoint string

	// Grant is the grant the agent's token is of.
	Grant string

	// Protocol is the revision of MCP the agent said the message is of,
	// in the header of its request. It is optional.
	//
	// Zero means it said none.
	Protocol string

	// Message is the agent's JSON-RPC message, as it was sent.
	Message json.RawMessage

	// Notify is called with each notification about the request that
	// comes before its response. It is optional.
	//
	// Zero means notifications are dropped.
	Notify func(json.RawMessage)
}

// Do passes a request on to a tunnel and returns the JSON-RPC response,
// which is empty where the message was a notification. The error is
// [ErrAway], [ErrTimeout], [ErrRefused] or ctx's, which the tunnel is
// told of.
func (r *Relay) Do(ctx context.Context, req DoRequest) (json.RawMessage, error) {
	r.mu.Lock()
	t := r.tunnels[req.Endpoint]
	r.mu.Unlock()
	if t == nil {
		return nil, ErrAway
	}
	id, pending := t.expect()
	defer t.forget(id)

	err := t.write(&tunnel.Message{
		Type:     tunnel.TypeRequest,
		ID:       id,
		Endpoint: req.Endpoint,
		Grant:    req.Grant,
		Protocol: req.Protocol,
		Message:  req.Message,
	})
	if err != nil {
		return nil, ErrAway
	}
	timer := time.NewTimer(r.timeout())
	defer timer.Stop()
	for {
		select {
		case m := <-pending.messages:
			switch m.Type {
			case tunnel.TypeNotify:
				if req.Notify != nil {
					req.Notify(m.Message)
				}
			case tunnel.TypeRefused:
				return nil, ErrRefused
			default:
				return m.Message, nil
			}

		case <-t.gone:
			return nil, ErrAway

		case <-timer.C:
			t.cancel(id)
			return nil, ErrTimeout

		case <-ctx.Done():
			t.cancel(id)
			return nil, ctx.Err()
		}
	}
}

// conn is a tunnel that is connected.
type conn struct {
	conn tunnel.Conn

	// gone is closed when the connection ended.
	gone chan struct{}

	// wmu has one message written at a time.
	wmu sync.Mutex

	mu      sync.Mutex
	last    uint64
	pending map[uint64]*request
}

func (t *conn) write(m *tunnel.Message) error {
	t.wmu.Lock()
	defer t.wmu.Unlock()
	return t.conn.Write(m)
}

// bye ends the connection with a reason.
func (t *conn) bye(reason string) {
	t.write(&tunnel.Message{
		Type:   tunnel.TypeBye,
		Reason: reason,
	})
	t.conn.Close()
}

func (t *conn) cancel(id uint64) {
	t.write(&tunnel.Message{
		Type: tunnel.TypeCancel,
		ID:   id,
	})
}

// request is a request in flight.
type request struct {
	// messages is where what the tunnel says of the request comes.
	messages chan *tunnel.Message

	// left is closed when nobody waits for the request any longer.
	left chan struct{}
}

// expect returns the id of a new request and the request.
func (t *conn) expect() (uint64, *request) {
	r := &request{
		messages: make(chan *tunnel.Message),
		left:     make(chan struct{}),
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last++
	t.pending[t.last] = r
	return t.last, r
}

func (t *conn) forget(id uint64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if r := t.pending[id]; r != nil {
		close(r.left)
		delete(t.pending, id)
	}
}

// deliver gives a message to who waits for the request it is of, if
// anybody still does.
func (t *conn) deliver(m *tunnel.Message) {
	t.mu.Lock()
	r := t.pending[m.ID]
	t.mu.Unlock()
	if r == nil {
		return
	}
	select {
	case r.messages <- m:
	case <-r.left:
	}
}
