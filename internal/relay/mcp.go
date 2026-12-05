package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"adfile.dev/adfile/internal/tunnel"
)

const (
	// MCPPath is what the address an agent reaches an endpoint at
	// begins with: the endpoint's id follows it ([EndpointPath]).
	MCPPath = "/mcp"

	// ProtocolVersion is the latest revision of MCP a relay speaks, in
	// which a request is whole in one POST.
	ProtocolVersion = "2026-07-28"

	// maxBody is the most bytes an agent's message may have, which is
	// less than a tunnel's message may.
	maxBody = 2 << 20
)

// protocolVersions are the revisions of MCP a relay speaks, the latest
// first: those of the transport that is a POST for a request. The earlier
// ones are spoken as the latest is, without a session: a request is one
// POST and is passed on by itself, and it is the tunnel's end that
// answers the handshake they begin with.
var protocolVersions = []string{
	ProtocolVersion,
	"2025-11-25",
	"2025-06-18",
	"2025-03-26",
}

// The codes of the JSON-RPC errors that are the relay's own, of the range
// the protocol leaves to an implementation, beside the protocol's.
const (
	codeParseError         = -32700
	codeUnsupportedVersion = -32022
	codeAway               = -32010
	codeTimeout            = -32011
)

// EndpointPath returns the path of a relay an agent reaches an endpoint
// at, by the endpoint's id.
func EndpointPath(id string) string {
	return MCPPath + "/" + id
}

// serveNoEndpoint answers an agent that asks at the path alone, as one
// did before an endpoint had an address of its own.
func serveNoEndpoint(w http.ResponseWriter, _ *http.Request) {
	http.Error(w,
		"There is no MCP server at this address: add the address that"+
			" `ad tunnel serve` prints, which ends with the id of what"+
			" it serves.",
		http.StatusNotFound,
	)
}

// serveMCP answers an agent: a request that has a token of this relay's
// for the endpoint asked is passed on to the tunnel that serves it, and
// nothing else is.
func (r *Relay) serveMCP(w http.ResponseWriter, hr *http.Request, log *slog.Logger) {
	start := time.Now()
	status := r.passOn(w, hr)
	// What was asked and answered is not logged, nor who by: a header is
	// the token. The revision the agent says it speaks is another
	// header, and says which agents speak what.
	log.LogAttrs(hr.Context(), slog.LevelDebug, "mcp",
		slog.String("method", hr.Method),
		slog.Int("status", status),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
		slog.String("protocol", hr.Header.Get("MCP-Protocol-Version")),
		slog.String("remote", r.clientAddr(hr)),
	)
}

// passOn answers a request and returns the status it was answered with.
func (r *Relay) passOn(w http.ResponseWriter, hr *http.Request) int {
	if hr.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "the endpoint takes POST alone", http.StatusMethodNotAllowed)
		return http.StatusMethodNotAllowed
	}
	endpoint := hr.PathValue("endpoint")
	if _, ok := tunnel.DecodeEndpointID(endpoint); !ok {
		http.NotFound(w, hr)
		return http.StatusNotFound
	}
	// A token of another endpoint is as none.
	token, ok := r.token(hr)
	if !ok || token.Endpoint != endpoint {
		return r.unauthorized(w, endpoint)
	}
	ct, _, _ := mime.ParseMediaType(hr.Header.Get("Content-Type"))
	if ct != "application/json" {
		http.Error(w, "the Content-Type is not application/json", http.StatusUnsupportedMediaType)
		return http.StatusUnsupportedMediaType
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, hr.Body, maxBody))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "the message is too large", http.StatusRequestEntityTooLarge)
			return http.StatusRequestEntityTooLarge
		}
		http.Error(w, "the message was not read", http.StatusBadRequest)
		return http.StatusBadRequest
	}
	// The id is the agent's, and an error of the relay's has it too.
	var message struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
	}
	if err := json.Unmarshal(body, &message); err != nil {
		return writeError(w, http.StatusBadRequest, rpcError{
			Code:    codeParseError,
			Message: "Parse error",
		})
	}
	id := message.ID
	// A request that names no revision is of one before the header was,
	// which is what its handshake begins with.
	version := hr.Header.Get("MCP-Protocol-Version")
	if version != "" && !slices.Contains(protocolVersions, version) {
		return writeError(w, http.StatusBadRequest, rpcError{
			ID:      id,
			Code:    codeUnsupportedVersion,
			Message: "Unsupported protocol version",
			Data: map[string]any{
				"supported": protocolVersions,
				"requested": version,
			},
		})
	}

	// With a notification before the response the answer is a stream of
	// events, and without one it is the response.
	var stream *eventStream
	res, err := r.Do(hr.Context(), DoRequest{
		Endpoint: endpoint,
		Grant:    token.Grant,
		Protocol: version,
		Message:  body,
		Notify: func(m json.RawMessage) {
			if stream == nil {
				stream = newEventStream(w)
			}
			stream.write(m)
		},
	})
	var failure rpcError
	switch {
	case err == nil:
		switch {
		case stream != nil:
			stream.write(res)
		case len(res) == 0:
			w.WriteHeader(http.StatusAccepted)
			return http.StatusAccepted
		default:
			w.Header().Set("Content-Type", "application/json")
			w.Write(res)
		}
		return http.StatusOK

	case errors.Is(err, ErrRefused) && stream == nil:
		return r.unauthorized(w, endpoint)

	case errors.Is(err, ErrTimeout):
		failure = rpcError{
			ID:      id,
			Code:    codeTimeout,
			Message: timeoutMessage,
			status:  http.StatusGatewayTimeout,
		}

	case hr.Context().Err() != nil:
		// Nobody waits for an answer. 499 is what a log says of that.
		return 499

	default:
		failure = rpcError{
			ID:      id,
			Code:    codeAway,
			Message: awayMessage,
			status:  http.StatusBadGateway,
		}
	}
	// The error is for a model to read and tell a person, and an agent
	// that is answered 502 takes the server for broken and shows
	// neither: the protocol names no status for the error of a request,
	// so a request is answered 200 with it. The call of a tool is
	// answered as a tool that failed, which is what a model is given
	// for certain; that much of the tools the relay knows. A
	// notification has no response to carry an error, and its status
	// says it.
	var (
		answer = failure.encode()
		status = failure.status
	)
	switch {
	case len(id) == 0:
	case message.Method == methodCallTool:
		answer = toolError(id, failure.Message)
		status = http.StatusOK
	default:
		status = http.StatusOK
	}
	// A stream that began was answered 200, and ends with the error.
	if stream != nil {
		stream.write(answer)
		return http.StatusOK
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(answer)
	return status
}

// methodCallTool is the method of the protocol that calls a tool.
const methodCallTool = "tools/call"

// What an agent is told of a tunnel that did not answer. A model reads
// it, and is to tell the person what to do.
const (
	awayMessage = "The user's machine is not connected to the relay, so" +
		" nothing can be read or changed now. Ask the user to run" +
		" `ad tunnel serve` in the project's directory, and try again." +
		" If it runs already, it runs with another profile than this" +
		" agent was paired with, and prints another address: the user" +
		" then adds that address as a connector, and pairs with it."

	timeoutMessage = "The user's machine did not answer in time. Try" +
		" again; if it keeps happening, ask the user whether" +
		" `ad tunnel serve` still runs."
)

// toolError returns the response to the call of a tool that says the
// tool failed, with why as its text.
func toolError(id json.RawMessage, text string) []byte {
	type content struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	type result struct {
		Content []content `json:"content"`
		IsError bool      `json:"isError"`
	}
	data, err := json.Marshal(struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Result  result          `json:"result"`
	}{
		Version: "2.0",
		ID:      id,
		Result: result{
			Content: []content{
				{
					Type: "text",
					Text: text,
				},
			},
			IsError: true,
		},
	})
	if err != nil {
		panic(err)
	}
	return data
}

// token returns what the token of a request says, if it is good.
func (r *Relay) token(hr *http.Request) (Token, bool) {
	sent, ok := strings.CutPrefix(hr.Header.Get("Authorization"), "Bearer ")
	if !ok || r.Signing == nil {
		return Token{}, false
	}
	now := time.Now()
	if r.Now != nil {
		now = r.Now()
	}
	t, err := r.Signing.Verify(r.Host, sent, now)
	return t, err == nil
}

// ResourceMetadataPath is what the path begins with at which a relay
// says which authorization server an endpoint's tokens are from: the
// endpoint's path follows it (RFC 9728).
const ResourceMetadataPath = "/.well-known/oauth-protected-resource"

// unauthorized answers a request to an endpoint that has no good token
// for it, or whose grant the machine no longer has, with where an agent
// begins to get one.
func (r *Relay) unauthorized(w http.ResponseWriter, endpoint string) int {
	metadata := r.url() + ResourceMetadataPath + EndpointPath(endpoint)
	w.Header().Set("WWW-Authenticate",
		`Bearer resource_metadata="`+metadata+`"`,
	)
	http.Error(w, "a token of this relay is needed", http.StatusUnauthorized)
	return http.StatusUnauthorized
}

// url returns the address an agent reaches the relay at. It is under TLS
// unless the host is this machine's, as in a trial.
func (r *Relay) url() string {
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	ip := net.ParseIP(host)
	if host == "localhost" || ip != nil && ip.IsLoopback() {
		return "http://" + r.Host
	}
	return "https://" + r.Host
}

// rpcError is a JSON-RPC error the relay answers with itself.
type rpcError struct {
	ID      json.RawMessage
	Code    int
	Message string
	Data    any

	// status is the HTTP status the error is answered with.
	status int
}

func (e rpcError) encode() []byte {
	type body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data,omitempty"`
	}
	id := e.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	data, err := json.Marshal(struct {
		Version string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   body            `json:"error"`
	}{
		Version: "2.0",
		ID:      id,
		Error: body{
			Code:    e.Code,
			Message: e.Message,
			Data:    e.Data,
		},
	})
	if err != nil {
		panic(err)
	}
	return data
}

func writeError(w http.ResponseWriter, status int, e rpcError) int {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(e.encode())
	return status
}

// eventStream is an answer that is a stream of events, each a JSON-RPC
// message.
type eventStream struct {
	w   http.ResponseWriter
	buf bytes.Buffer
}

func newEventStream(w http.ResponseWriter) *eventStream {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	return &eventStream{
		w: w,
	}
}

func (s *eventStream) write(m []byte) {
	s.buf.Reset()
	s.buf.WriteString("event: message\ndata: ")
	// An event's data is a line.
	if err := json.Compact(&s.buf, m); err != nil {
		return
	}
	s.buf.WriteString("\n\n")
	s.w.Write(s.buf.Bytes())
	http.NewResponseController(s.w).Flush()
}
