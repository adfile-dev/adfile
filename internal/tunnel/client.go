package tunnel

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Client is the machine's end of a tunnel: it proves its key to a relay
// and answers the requests the relay passes on, each with the MCP
// server of the endpoint it is to.
type Client struct {
	// Key is the tunnel's key, whose public half is its identity.
	Key ed25519.PrivateKey

	// Host is the relay as it was dialed, which the proof covers.
	Host string

	// Endpoints are what the tunnel serves, one at least.
	Endpoints []Endpoint

	// Ready is called when the relay took the proof and passes requests
	// on. It is optional.
	//
	// Zero means nobody is told.
	Ready func()
}

// Endpoint is one MCP server a tunnel serves, which an agent reaches at
// an address of its own ([EndpointID]).
type Endpoint struct {
	// Name is the endpoint's among those of the key: words in order,
	// which may be none.
	Name []string

	// Server answers the requests. Each is answered by a session of its
	// own, as a request over HTTP is: an agent's ids are its own, and two
	// agents may use one.
	Server *mcp.Server

	// HasGrant reports whether a grant is one this machine gave and has
	// not taken back. A request of any other is refused.
	HasGrant func(grant string) bool

	// Allows reports whether the grant a request came with, which ctx
	// has ([Grant]), may call a tool. A call it does not allow never
	// reaches the server and is answered as a tool that failed. The
	// tools an agent lists are the server's, whatever it may call. It
	// is optional.
	//
	// Zero means a grant may call every tool.
	Allows func(ctx context.Context, req AllowsRequest) bool
}

// AllowsRequest is the call of a tool that a grant is asked of.
type AllowsRequest struct {
	// Tool is the tool's name.
	Tool string

	// Arguments are what it is called with, as JSON. It is optional.
	//
	// Zero means none were given.
	Arguments json.RawMessage
}

// methodCallTool is the method of MCP that calls a tool.
const methodCallTool = "tools/call"

// notAllowed is what a model is told of a tool its grant does not
// allow.
const notAllowed = "The tunnel did not pass this call on: what this" +
	" agent was granted does not allow the tool %q. The person who" +
	" let the agent in decides what it may call."

// refuse returns the response to a call of a tool that a grant does not
// allow, nil where the request is no such call.
func (e *Endpoint) refuse(ctx context.Context, req *jsonrpc.Request) []byte {
	if e.Allows == nil || req.Method != methodCallTool {
		return nil
	}
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	// A call that cannot be read is the server's to refuse.
	if err := json.Unmarshal(req.Params, &params); err != nil {
		return nil
	}
	allowed := e.Allows(ctx, AllowsRequest{
		Tool:      params.Name,
		Arguments: params.Arguments,
	})
	if allowed {
		return nil
	}
	result, err := json.Marshal(&mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{
				Text: fmt.Sprintf(notAllowed, params.Name),
			},
		},
		IsError: true,
	})
	if err != nil {
		panic(err)
	}
	data, err := jsonrpc.EncodeMessage(&jsonrpc.Response{
		ID:     req.ID,
		Result: result,
	})
	if err != nil {
		panic(err)
	}
	return data
}

// grantKey is the key of a request's grant in the context its tool is
// called with.
type grantKey struct{}

// Grant returns the grant a request came with, as the tool that answers
// it has it in its context: the id the machine gave at the pairing.
// Empty means the request came through no tunnel.
func Grant(ctx context.Context) string {
	grant, _ := ctx.Value(grantKey{}).(string)
	return grant
}

// Serve proves the key on a connection and answers requests until the
// connection ends or ctx is done. It closes the connection. The error is
// a [*ByeError] where the relay ended it.
func (c *Client) Serve(ctx context.Context, conn Conn) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(ctx, func() {
		conn.Close()
	})
	defer stop()
	defer conn.Close()

	err := c.serve(ctx, conn)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return err
}

func (c *Client) serve(ctx context.Context, conn Conn) error {
	hello, err := conn.Read()
	if err != nil {
		return err
	}
	if hello.Type != TypeHello {
		return fmt.Errorf(
			"tunnel: the relay began with %q; want %q",
			hello.Type, TypeHello,
		)
	}
	if hello.Version != Version {
		return fmt.Errorf(
			"tunnel: the relay speaks version %d of the protocol and this ad version %d",
			hello.Version, Version,
		)
	}
	var (
		public    = c.Key.Public().(ed25519.PublicKey)
		names     = make([][]string, len(c.Endpoints))
		ids       = make([]string, len(c.Endpoints))
		endpoints = make(map[string]*Endpoint, len(c.Endpoints))
	)
	for i := range c.Endpoints {
		e := &c.Endpoints[i]
		id, err := EndpointID(public, e.Name)
		if err != nil {
			return err
		}
		if endpoints[id] != nil {
			return fmt.Errorf(
				"tunnel: two endpoints are named %q",
				e.Name,
			)
		}
		// A name of no words is written as a list of none.
		names[i] = append([]string{}, e.Name...)
		ids[i] = id
		endpoints[id] = e
	}
	err = conn.Write(&Message{
		Type:      TypeAuth,
		Algorithm: AlgorithmEd25519,
		Key:       EncodeKey(public),
		Endpoints: names,
		Signature: Prove(c.Key, ProveRequest{
			Host:      c.Host,
			Nonce:     hello.Nonce,
			Endpoints: ids,
		}),
	})
	if err != nil {
		return err
	}
	ready, err := conn.Read()
	if err != nil {
		return err
	}
	if ready.Type == TypeBye {
		return &ByeError{
			Reason: ready.Reason,
		}
	}
	if ready.Type != TypeReady {
		return fmt.Errorf(
			"tunnel: the relay answered the proof with %q; want %q",
			ready.Type, TypeReady,
		)
	}

	s := &session{
		endpoints: endpoints,
		conn:      conn,
		inflight:  make(map[uint64]context.CancelFunc),
	}
	if c.Ready != nil {
		c.Ready()
	}
	defer s.wg.Wait()
	for {
		m, err := conn.Read()
		if err != nil {
			return err
		}
		switch m.Type {
		case TypeRequest:
			s.start(ctx, m)
		case TypeCancel:
			s.cancel(m.ID)
		case TypeBye:
			return &ByeError{
				Reason: m.Reason,
			}
		}
		// A type that is not known is a newer relay's, and is left.
	}
}

// session is a connection that proved its key.
type session struct {
	// endpoints are what is served, by id.
	endpoints map[string]*Endpoint
	conn      Conn

	// wmu has one message written at a time.
	wmu sync.Mutex

	mu       sync.Mutex
	inflight map[uint64]context.CancelFunc

	wg sync.WaitGroup
}

func (s *session) write(m *Message) error {
	s.wmu.Lock()
	defer s.wmu.Unlock()
	return s.conn.Write(m)
}

// start answers a request on a goroutine of its own.
func (s *session) start(ctx context.Context, m *Message) {
	ctx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	s.inflight[m.ID] = cancel
	s.mu.Unlock()

	s.wg.Go(func() {
		defer func() {
			s.mu.Lock()
			delete(s.inflight, m.ID)
			s.mu.Unlock()
			cancel()
		}()
		s.answer(ctx, m)
	})
}

func (s *session) cancel(id uint64) {
	s.mu.Lock()
	cancel := s.inflight[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// answer ends a request with one message: refused, or a response. A
// request that was cancelled is not answered, as nobody waits.
func (s *session) answer(ctx context.Context, m *Message) {
	// An endpoint that is not served here has no grant of anybody's.
	endpoint := s.endpoints[m.Endpoint]
	if endpoint == nil || !endpoint.HasGrant(m.Grant) {
		s.write(&Message{
			Type: TypeRefused,
			ID:   m.ID,
		})
		return
	}
	res := &Message{
		Type: TypeResponse,
		ID:   m.ID,
	}
	msg, err := jsonrpc.DecodeMessage(m.Message)
	if err != nil {
		res.Message = encodeError(jsonrpc.ID{}, jsonrpc.CodeParseError, err.Error())
		s.write(res)
		return
	}
	req, ok := msg.(*jsonrpc.Request)
	if !ok || !req.ID.IsValid() {
		// A notification has no answer, and a response is to nothing:
		// the server asks an agent nothing.
		s.write(res)
		return
	}

	c := &requestConn{
		request:   req,
		done:      make(chan struct{}),
		cancelled: make(chan struct{}),
		notify: func(data []byte) error {
			return s.write(&Message{
				Type:    TypeNotify,
				ID:      m.ID,
				Message: data,
			})
		},
	}
	// The session is told that nobody waits as it is over any connection,
	// by a notification, which is what ends what a tool does. Ending the
	// session's own context would leave the tool running.
	// The tools are told whose request it is: what a grant may do is
	// theirs to know.
	sctx := context.WithValue(context.WithoutCancel(ctx), grantKey{}, m.Grant)
	if refused := endpoint.refuse(sctx, req); refused != nil {
		res.Message = refused
		s.write(res)
		return
	}
	ss, err := endpoint.Server.Connect(sctx, c, &mcp.ServerSessionOptions{
		State: sessionState(m.Protocol, req.Method),
	})
	if err != nil {
		res.Message = encodeError(req.ID, jsonrpc.CodeInternalError, err.Error())
		s.write(res)
		return
	}
	stop := context.AfterFunc(ctx, c.cancel)
	ss.Wait()
	stop()

	if ctx.Err() != nil {
		return
	}
	res.Message = c.response
	if res.Message == nil {
		res.Message = encodeError(req.ID, jsonrpc.CodeInternalError, "the request was not answered")
	}
	s.write(res)
}

const (
	// statelessProtocol is the first revision of MCP in which a request
	// says all that the handshake did.
	statelessProtocol = "2026-07-28"

	// firstProtocol is the revision a request is of that names none: the
	// one before requests named theirs.
	firstProtocol = "2025-03-26"
)

// sessionState returns what the session that answers one request begins
// with. A request of the latest revisions needs nothing. One of an
// earlier revision follows a handshake that another session answered, as
// every request has its own: the session is given the handshake as done,
// with the revision the request names, as a server over HTTP that keeps
// no sessions is. The handshake's own request is answered as it is.
func sessionState(protocol, method string) *mcp.ServerSessionState {
	state := new(mcp.ServerSessionState)
	if protocol >= statelessProtocol {
		return state
	}
	if protocol == "" {
		protocol = firstProtocol
	}
	if method != "initialize" {
		state.InitializeParams = &mcp.InitializeParams{
			ProtocolVersion: protocol,
		}
	}
	state.InitializedParams = new(mcp.InitializedParams)
	state.LogLevel = "info"
	return state
}

func encodeError(id jsonrpc.ID, code int64, text string) []byte {
	data, err := jsonrpc.EncodeMessage(&jsonrpc.Response{
		ID: id,
		Error: &jsonrpc.Error{
			Code:    code,
			Message: text,
		},
	})
	if err != nil {
		panic(err)
	}
	return data
}

// requestConn is the connection of one request, as the MCP library sees
// it: the request is read once, and the connection ends when its response
// is written.
type requestConn struct {
	request *jsonrpc.Request
	notify  func([]byte) error

	readOnce sync.Once

	// done is closed when the request was answered or the connection
	// closed.
	done     chan struct{}
	doneOnce sync.Once

	// cancelled is closed when nobody waits for the response any longer,
	// and told is whether the session was told so.
	cancelled  chan struct{}
	cancelOnce sync.Once
	told       bool

	response []byte
}

// cancel has the session told that nobody waits for the response.
func (c *requestConn) cancel() {
	c.cancelOnce.Do(func() {
		close(c.cancelled)
	})
}

// Connect implements [mcp.Transport].
func (c *requestConn) Connect(context.Context) (mcp.Connection, error) {
	return c, nil
}

// Read implements [mcp.Connection].
func (c *requestConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	first := false
	c.readOnce.Do(func() {
		first = true
	})
	if first {
		return c.request, nil
	}
	// Read is called by one goroutine, which told is of.
	cancelled := c.cancelled
	if c.told {
		cancelled = nil
	}
	select {
	case <-c.done:
		return nil, io.EOF
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-cancelled:
		c.told = true
		params, err := json.Marshal(&mcp.CancelledParams{
			RequestID: c.request.ID.Raw(),
		})
		if err != nil {
			return nil, err
		}
		return &jsonrpc.Request{
			Method: "notifications/cancelled",
			Params: params,
		}, nil
	}
}

// Write implements [mcp.Connection].
func (c *requestConn) Write(_ context.Context, msg jsonrpc.Message) error {
	select {
	case <-c.done:
		return io.ErrClosedPipe
	default:
	}
	switch m := msg.(type) {
	case *jsonrpc.Response:
		data, err := jsonrpc.EncodeMessage(m)
		if err != nil {
			return err
		}
		c.doneOnce.Do(func() {
			c.response = data
			close(c.done)
		})
		return nil

	case *jsonrpc.Request:
		if m.ID.IsValid() {
			return errors.New("tunnel: an agent is asked nothing over a tunnel")
		}
		data, err := jsonrpc.EncodeMessage(m)
		if err != nil {
			return err
		}
		return c.notify(data)
	}
	return nil
}

// Close implements [mcp.Connection].
func (c *requestConn) Close() error {
	c.doneOnce.Do(func() {
		close(c.done)
	})
	return nil
}

// SessionID implements [mcp.Connection].
func (c *requestConn) SessionID() string {
	return ""
}
