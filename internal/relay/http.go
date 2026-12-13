package relay

import (
	"context"
	"io"
	"net/http"

	"adfile.dev/adfile/internal/tunnel"
	"adfile.dev/adfile/internal/tunnel/ws"
)

// TunnelPath is where a tunnel dials a relay.
const TunnelPath = "/tunnel"

// HealthPath is where a relay says that it serves, to what watches it.
const HealthPath = "/healthz"

// HandlerRequest is what a relay's handler is made with.
type HandlerRequest struct {
	// Trace is told what happens to a tunnel and what is asked of the
	// relay, less what either carries. It is optional.
	//
	// Zero means nobody is told.
	Trace Trace
}

// Handler returns the relay as an HTTP handler. A tunnel that connects
// is kept until its connection ends or ctx is done, whatever becomes of
// the request it came with.
func (r *Relay) Handler(ctx context.Context, req HandlerRequest) http.Handler {
	trace := req.Trace
	mux := http.NewServeMux()
	tunnels := http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		remote := r.clientAddr(hr)
		upgraded := trace.onTunnelUpgrade(remote)
		conn, err := ws.Upgrade(w, hr)
		upgraded(err)
		if err != nil {
			return
		}
		gone := trace.onTunnel(remote)
		gone(r.ServeTunnel(ctx, conn))
	})
	mux.Handle("GET "+TunnelPath, r.limit(LimitTunnel, tunnels))
	// A page in a browser is not an agent, whatever it was made to send.
	mcp := http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		r.serveMCP(w, hr, trace)
	})
	// An agent asks at the relay's address, where its token says which
	// endpoint it reaches, or at an endpoint's own.
	mux.Handle(MCPPath, http.NewCrossOriginProtection().Handler(mcp))
	mux.Handle(MCPPath+"/{endpoint}", http.NewCrossOriginProtection().Handler(mcp))

	// What says where to get a token is read by anything, an agent that
	// is a page of a browser too.
	// What an agent asks on its way to a token is traced, what the relay
	// has no answer to as well: that is how an agent which looks for what
	// is not here is seen.
	logged := func(h http.Handler) http.Handler {
		return r.traceRequests(trace, h)
	}
	mux.Handle("GET "+ResourceMetadataPath+MCPPath, logged(open(r.serveResourceMetadata)))
	mux.Handle("GET "+ResourceMetadataPath+MCPPath+"/{endpoint}", logged(open(r.serveResourceMetadata)))
	mux.Handle("GET "+AuthorizationMetadataPath, logged(open(r.serveAuthorizationMetadata)))
	// What is limited by address is limited inside the log, so that
	// what was refused is seen too.
	mux.Handle("POST "+TokenPath, logged(r.limit(LimitToken, open(r.serveToken))))
	mux.Handle("GET "+AuthorizePath, logged(r.limit(LimitAuthorize, http.HandlerFunc(r.serveAuthorize))))
	// The page asks this over and over, and it is not logged.
	mux.HandleFunc("GET "+AuthorizePath+"/status", r.serveAuthorizeStatus)
	// A machine pairs here, with its key's signature and no token.
	mux.Handle("POST "+tunnel.PairPath, logged(r.limit(LimitPair, http.HandlerFunc(r.servePair))))
	mux.Handle("POST "+tunnel.PairAnswerPath, logged(r.limit(LimitPair, http.HandlerFunc(r.servePairAnswer))))
	// What watches the relay asks this over and over, and it is neither
	// logged nor limited.
	mux.HandleFunc("GET "+HealthPath, serveHealth)
	mux.Handle("/", logged(http.NotFoundHandler()))
	return mux
}

// serveHealth answers that the relay serves. A relay depends on nothing
// it could ask about, no storage and no other service, so that it
// answers is all there is to say: it says nothing of the tunnels, which
// are not the relay's to keep up and are nobody's to count from outside.
func serveHealth(w http.ResponseWriter, _ *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	// An answer a proxy kept would be of a relay that may be gone.
	h.Set("Cache-Control", "no-store")
	io.WriteString(w, "ok\n")
}

// traceRequests tells a trace of each request a handler answers
// ([Trace.OnRequest]): its method, path and status, and the client id
// where it names one, which is an address anybody may read. No header
// is told, nor what else a request has.
func (r *Relay) traceRequests(trace Trace, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		rec := &statusRecorder{
			ResponseWriter: w,
			status:         http.StatusOK,
		}
		done := trace.onRequest(hr.Method, hr.URL.Path, r.clientAddr(hr))
		h.ServeHTTP(rec, hr)
		// The token's endpoint has it in the form, which is parsed by
		// then.
		id := hr.URL.Query().Get("client_id")
		if id == "" {
			id = hr.PostForm.Get("client_id")
		}
		// Where the agent asks to be answered is as public, and is what
		// a refusal is most often about.
		done(rec.status, id, hr.URL.Query().Get("redirect_uri"))
	})
}

// statusRecorder keeps the status a response was written with.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(status int) {
	r.status = status
	r.ResponseWriter.WriteHeader(status)
}

// open lets a page of any origin read what a handler answers, which is
// nothing a person's browser adds to: no cookie is read here.
func open(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		h(w, hr)
	})
}
