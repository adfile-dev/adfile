package relay

import (
	"log/slog"
	"time"
)

//go:generate gtrace

// Trace is a set of runtime hooks a [Relay]'s handler calls as it
// serves. A hook that returns a func is called when a thing starts, and
// the func when it is done. No hook is given a header or what a request
// or a tunnel carries: a header is a token. Where a request came from
// is the address it is counted for ([Relay.clientAddr]), which behind a
// proxy is the client's and not the proxy's for all. Each is optional.
//
// Zero means nobody is told.
//
//gtrace:gen
type Trace struct {
	// OnTunnelUpgrade is called when a tunnel dials, and the func when
	// its request became a connection, or with why it did not.
	OnTunnelUpgrade func(remote string) func(err error)

	// OnTunnel is called when a tunnel is connected, and the func when
	// it is gone, with why.
	OnTunnel func(remote string) func(err error)

	// OnRequest is called when a request on an agent's way to a token
	// came, one the relay has no answer to as well, and the func when
	// it is answered: with its status, and with the client id and the
	// address the agent asks to be answered at where the request names
	// them, which are addresses anybody may read.
	OnRequest func(method, path, remote string) func(status int, clientID, redirectURI string)

	// OnMCP is called when an agent's request to an endpoint came, with
	// the revision of the protocol the agent says it speaks, and the
	// func when it is answered, with its status.
	OnMCP func(method, protocol, remote string) func(status int)
}

// LoggerTrace returns a [Trace] that logs every hook to a logger: a
// tunnel that connected or is gone at the info level, and the rest at
// the debug level.
func LoggerTrace(logger *slog.Logger) Trace {
	return Trace{
		OnTunnelUpgrade: func(remote string) func(error) {
			return func(err error) {
				if err == nil {
					return
				}
				logger.Debug("tunnel",
					slog.String("remote", remote),
					slog.String("error", err.Error()),
				)
			}
		},
		OnTunnel: func(remote string) func(error) {
			logger := logger.With(slog.String("remote", remote))
			logger.Info("tunnel connected")
			return func(err error) {
				logger.Info("tunnel gone",
					slog.String("error", err.Error()),
				)
			}
		},
		OnRequest: func(method, path, remote string) func(int, string, string) {
			return func(status int, clientID, redirectURI string) {
				attrs := []any{
					slog.String("method", method),
					slog.String("path", path),
					slog.Int("status", status),
					slog.String("remote", remote),
				}
				if clientID != "" {
					attrs = append(attrs, slog.String("client_id", clientID))
				}
				if redirectURI != "" {
					attrs = append(attrs, slog.String("redirect_uri", redirectURI))
				}
				logger.Debug("http", attrs...)
			}
		},
		OnMCP: func(method, protocol, remote string) func(int) {
			start := time.Now()
			return func(status int) {
				logger.Debug("mcp",
					slog.String("method", method),
					slog.Int("status", status),
					slog.Int64("duration_ms", time.Since(start).Milliseconds()),
					slog.String("protocol", protocol),
					slog.String("remote", remote),
				)
			}
		},
	}
}
