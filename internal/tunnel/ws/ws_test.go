package ws

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gobwas/ws"

	"adfile.dev/adfile/internal/tunnel"
)

// TestRead holds what the relay's end reads of the frames a client
// writes, which are not all the frames this package would write.
func TestRead(t *testing.T) {
	for _, test := range []struct {
		name string

		// frames are written by the client, masked unless unmasked.
		frames   []ws.Frame
		unmasked bool

		// exp is the type of the message that is read.
		exp    string
		expErr error

		// expAny is that there is an error, whichever.
		expAny bool
	}{
		{
			name: "a message in one frame",
			frames: []ws.Frame{
				ws.NewTextFrame([]byte(`{"type":"hello"}`)),
			},
			exp: "hello",
		},
		{
			name: "a message in three frames",
			frames: []ws.Frame{
				ws.NewFrame(ws.OpText, false, []byte(`{"type":`)),
				ws.NewFrame(ws.OpContinuation, false, []byte(`"hel`)),
				ws.NewFrame(ws.OpContinuation, true, []byte(`lo"}`)),
			},
			exp: "hello",
		},
		{
			name: "a ping between the frames of a message",
			frames: []ws.Frame{
				ws.NewFrame(ws.OpText, false, []byte(`{"type":`)),
				ws.NewPingFrame([]byte("are you there")),
				ws.NewFrame(ws.OpContinuation, true, []byte(`"hello"}`)),
			},
			exp: "hello",
		},
		{
			name: "a binary message before",
			frames: []ws.Frame{
				ws.NewBinaryFrame([]byte{1, 2, 3}),
				ws.NewTextFrame([]byte(`{"type":"hello"}`)),
			},
			exp: "hello",
		},
		{
			name: "a message that is too large",
			frames: []ws.Frame{
				ws.NewTextFrame(make([]byte, MaxMessageSize+1)),
			},
			expErr: ErrMessageTooLarge,
		},
		{
			name: "a message whose frames together are too large",
			frames: []ws.Frame{
				ws.NewFrame(ws.OpText, false, make([]byte, MaxMessageSize)),
				ws.NewFrame(ws.OpContinuation, true, []byte{0}),
			},
			expErr: ErrMessageTooLarge,
		},
		{
			name: "a close",
			frames: []ws.Frame{
				ws.NewCloseFrame(nil),
			},
			expErr: io.EOF,
		},
		{
			name: "a frame that is not masked",
			frames: []ws.Frame{
				ws.NewTextFrame([]byte(`{"type":"hello"}`)),
			},
			unmasked: true,
			expAny:   true,
		},
		{
			name: "a continuation of no message",
			frames: []ws.Frame{
				ws.NewFrame(ws.OpContinuation, true, []byte(`{}`)),
			},
			expAny: true,
		},
		{
			name: "a message inside another",
			frames: []ws.Frame{
				ws.NewFrame(ws.OpText, false, []byte(`{`)),
				ws.NewTextFrame([]byte(`{}`)),
			},
			expAny: true,
		},
		{
			name: "not JSON",
			frames: []ws.Frame{
				ws.NewTextFrame([]byte(`hello`)),
			},
			expAny: true,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			conn, client := upgrade(t)
			go func() {
				for _, f := range test.frames {
					if !test.unmasked {
						f = ws.MaskFrameInPlace(f)
					}
					if err := ws.WriteFrame(client, f); err != nil {
						return
					}
				}
			}()
			// What the other end answers is read, so that it is not
			// written into nothing.
			go io.Copy(io.Discard, client)

			m, err := conn.Read()
			switch {
			case test.expAny:
				if err == nil {
					t.Fatalf("message: %+v; want an error", m)
				}
			case !errors.Is(err, test.expErr):
				t.Fatalf("error: %v; want %v", err, test.expErr)
			case err == nil && m.Type != test.exp:
				t.Errorf("type: %q; want %q", m.Type, test.exp)
			}
		})
	}
}

// TestPing holds that a ping is answered with a pong that has what the
// ping had.
func TestPing(t *testing.T) {
	conn, client := upgrade(t)
	go conn.Read()

	ping := ws.MaskFrameInPlace(ws.NewPingFrame([]byte("are you there")))
	if err := ws.WriteFrame(client, ping); err != nil {
		t.Fatal(err)
	}
	client.SetReadDeadline(time.Now().Add(5 * time.Second))
	h, err := ws.ReadHeader(client)
	if err != nil {
		t.Fatal(err)
	}
	if act, exp := h.OpCode, ws.OpPong; act != exp {
		t.Fatalf("opcode: %v; want %v", act, exp)
	}
	if h.Length > ws.MaxControlFramePayloadSize {
		t.Fatalf("length: %d; want a control frame's", h.Length)
	}
	payload := make([]byte, h.Length)
	if _, err := io.ReadFull(client, payload); err != nil {
		t.Fatal(err)
	}
	if act, exp := string(payload), "are you there"; act != exp {
		t.Errorf("payload: %q; want %q", act, exp)
	}
}

// TestDial holds that the two ends of this package read what the other
// writes, a message larger than a buffer too.
func TestDial(t *testing.T) {
	accepted := make(chan tunnel.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		if err != nil {
			return
		}
		// A message that is written at once is read with the handshake.
		conn.Write(&tunnel.Message{
			Type: tunnel.TypeHello,
		})
		accepted <- conn
	}))
	defer srv.Close()

	a, err := Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b := <-accepted
	defer b.Close()

	m, err := a.Read()
	if err != nil {
		t.Fatal(err)
	}
	if act, exp := m.Type, tunnel.TypeHello; act != exp {
		t.Errorf("type: %q; want %q", act, exp)
	}
	for _, test := range []struct {
		name     string
		from, to tunnel.Conn
	}{
		{
			name: "from the end that dialed",
			from: a,
			to:   b,
		},
		{
			name: "to the end that dialed",
			from: b,
			to:   a,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			exp := strings.Repeat("long ", 200000)
			go test.from.Write(&tunnel.Message{
				Type:  tunnel.TypeRequest,
				Grant: exp,
			})
			m, err := test.to.Read()
			if err != nil {
				t.Fatal(err)
			}
			if act := m.Grant; act != exp {
				t.Errorf("message: %d bytes; want %d", len(act), len(exp))
			}
		})
	}
}

// upgrade returns the relay's end of a WebSocket and the bytes of the
// client's, to write frames to as they are.
func upgrade(t *testing.T) (tunnel.Conn, net.Conn) {
	t.Helper()
	accepted := make(chan tunnel.Conn, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := Upgrade(w, r)
		if err != nil {
			return
		}
		accepted <- conn
	}))
	t.Cleanup(srv.Close)

	client, _, _, err := ws.Dial(t.Context(), "ws"+strings.TrimPrefix(srv.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		client.Close()
	})
	conn := <-accepted
	t.Cleanup(func() {
		conn.Close()
	})
	return conn, client
}
