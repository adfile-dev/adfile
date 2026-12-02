// Package ws carries a tunnel's messages over a WebSocket: a message is a
// text message that is one JSON object. It is one way to carry them, and
// [tunnel.Pipe] is another.
package ws

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"

	"adfile.dev/adfile/internal/tunnel"
)

const (
	// MaxMessageSize is the most bytes a message may have. A connection
	// that sends a larger one is closed.
	MaxMessageSize = 4 << 20

	// idleTimeout is how long a connection may say nothing before it is
	// taken to be gone. The end that dialed pings three times in it.
	idleTimeout = 90 * time.Second

	// writeTimeout is how long a frame may take to be written.
	writeTimeout = 10 * time.Second

	// keptBuffer is the most bytes of a buffer that are kept between two
	// frames.
	keptBuffer = 64 << 10
)

// ErrMessageTooLarge is the error of a connection whose other end sent a
// message of more than [MaxMessageSize] bytes.
var ErrMessageTooLarge = errors.New("ws: message too large")

// Dial connects to a relay's WebSocket at a URL, as wss://relay/tunnel.
func Dial(ctx context.Context, url string) (tunnel.Conn, error) {
	nc, br, _, err := ws.Dial(ctx, url)
	if err != nil {
		return nil, err
	}
	// What the relay sent right after the handshake was read with it.
	if br == nil {
		br = bufio.NewReader(nc)
	}
	c := newConn(nc, br, ws.StateClientSide)
	go c.ping()
	return c, nil
}

// Upgrade makes an HTTP request a relay received the WebSocket of a
// tunnel. Where it fails, the request is answered.
func Upgrade(w http.ResponseWriter, r *http.Request) (tunnel.Conn, error) {
	nc, brw, _, err := ws.UpgradeHTTP(r, w)
	if err != nil {
		return nil, err
	}
	br := bufio.NewReader(nc)
	if brw != nil {
		br = brw.Reader
	}
	return newConn(nc, br, ws.StateServerSide), nil
}

// conn is a [tunnel.Conn] over a WebSocket.
type conn struct {
	conn  net.Conn
	state ws.State

	// reader reads the frames, and the library has the rules of them: it
	// checks each header, joins the frames of a message and refuses one
	// that is too large. control answers a control frame, a ping with a
	// pong and a close with a close.
	reader  *wsutil.Reader
	control wsutil.FrameHandlerFunc

	// rbuf is the message that is being read.
	rbuf bytes.Buffer

	// wmu has one frame written at a time: a message, a ping, or the
	// answer to a control frame, which is written by who reads. It guards
	// wbuf, the frame that is being written.
	wmu  sync.Mutex
	wbuf bytes.Buffer

	stop     chan struct{}
	stopOnce sync.Once
}

func newConn(nc net.Conn, r io.Reader, state ws.State) *conn {
	c := &conn{
		conn:  nc,
		state: state,
		stop:  make(chan struct{}),
	}
	c.control = wsutil.ControlFrameHandler(writer{c}, state)
	c.reader = &wsutil.Reader{
		Source:         r,
		State:          state,
		MaxMessageSize: MaxMessageSize,
		OnIntermediate: c.control,
	}
	return c
}

// Read implements [tunnel.Conn].
func (c *conn) Read() (*tunnel.Message, error) {
	if c.rbuf.Cap() > keptBuffer {
		c.rbuf = bytes.Buffer{}
	}
	for {
		c.conn.SetReadDeadline(time.Now().Add(idleTimeout))
		h, err := c.reader.NextFrame()
		if err != nil {
			return nil, c.failed(err)
		}
		if h.OpCode.IsControl() {
			if err := c.control(h, c.reader); err != nil {
				return nil, c.failed(err)
			}
			continue
		}
		if h.OpCode != ws.OpText {
			// Nothing of the protocol is binary.
			if err := c.reader.Discard(); err != nil {
				return nil, c.failed(err)
			}
			continue
		}
		// The buffer grows as the bytes come, and not by what a header
		// says will.
		c.rbuf.Reset()
		if _, err := io.Copy(&c.rbuf, c.reader); err != nil {
			return nil, c.failed(err)
		}
		m := new(tunnel.Message)
		if err := json.Unmarshal(c.rbuf.Bytes(), m); err != nil {
			c.close(ws.StatusInvalidFramePayloadData)
			return nil, err
		}
		return m, nil
	}
}

// failed returns the error of a read that failed with err, and says why
// the connection ends where the other end still listens.
func (c *conn) failed(err error) error {
	var (
		closed   wsutil.ClosedError
		protocol ws.ProtocolError
	)
	switch {
	case errors.As(err, &closed):
		// The close was answered by who read it.
		return io.EOF

	case errors.Is(err, wsutil.ErrMessageTooLarge):
		c.close(ws.StatusMessageTooBig)
		return ErrMessageTooLarge

	case errors.As(err, &protocol):
		c.close(ws.StatusProtocolError)
	}
	return err
}

// Write implements [tunnel.Conn].
func (c *conn) Write(m *tunnel.Message) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if len(data) > MaxMessageSize {
		return ErrMessageTooLarge
	}
	return c.writeFrame(ws.OpText, data)
}

// Close implements [tunnel.Conn].
func (c *conn) Close() error {
	c.stopOnce.Do(func() {
		close(c.stop)
	})
	return c.conn.Close()
}

// close says why the connection ends.
func (c *conn) close(code ws.StatusCode) {
	c.writeFrame(ws.OpClose, ws.NewCloseFrameBody(code, ""))
}

// writeFrame writes a frame whole, in one write.
func (c *conn) writeFrame(op ws.OpCode, p []byte) error {
	h := ws.Header{
		Fin:    true,
		OpCode: op,
		Length: int64(len(p)),
	}
	if c.state.ClientSide() {
		h.Masked = true
		h.Mask = ws.NewMask()
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()

	if c.wbuf.Cap() > keptBuffer {
		c.wbuf = bytes.Buffer{}
	}
	c.wbuf.Reset()
	if err := ws.WriteHeader(&c.wbuf, h); err != nil {
		return err
	}
	n := c.wbuf.Len()
	c.wbuf.Write(p)
	if h.Masked {
		ws.Cipher(c.wbuf.Bytes()[n:], h.Mask, 0)
	}
	return c.write(c.wbuf.Bytes())
}

// write writes the bytes of a frame. It is called with wmu held.
func (c *conn) write(p []byte) error {
	c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
	_, err := c.conn.Write(p)
	return err
}

// ping keeps the connection from being idle until it is closed.
func (c *conn) ping() {
	t := time.NewTicker(idleTimeout / 3)
	defer t.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-t.C:
			if err := c.writeFrame(ws.OpPing, nil); err != nil {
				return
			}
		}
	}
}

// writer is where the answer to a control frame is written: a frame in
// one write, as the library makes it, between two frames of this end's
// own.
type writer struct {
	c *conn
}

func (w writer) Write(p []byte) (int, error) {
	w.c.wmu.Lock()
	defer w.c.wmu.Unlock()
	if err := w.c.write(p); err != nil {
		return 0, err
	}
	return len(p), nil
}
