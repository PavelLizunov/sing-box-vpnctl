package v2raywebsocket

import (
	"bytes"
	"io"
	"net"
	"net/url"
	"testing"

	"github.com/sagernet/ws"
)

type upgradeReplyConn struct {
	net.Conn
	payload []byte
	reply   bytes.Buffer
}

func (c *upgradeReplyConn) Write(request []byte) (int, error) {
	_, err := ws.Upgrade(struct {
		io.Reader
		io.Writer
	}{bytes.NewReader(request), &c.reply})
	if err != nil {
		return 0, err
	}
	if c.payload != nil {
		err = ws.WriteFrame(&c.reply, ws.NewBinaryFrame(c.payload))
	}
	return len(request), err
}

func (c *upgradeReplyConn) Read(p []byte) (int, error) {
	return c.reply.Read(p)
}

func (c *upgradeReplyConn) Close() error {
	return nil
}

func upgradeWithReply(t testing.TB, payload []byte) *WebsocketConn {
	t.Helper()
	raw := &upgradeReplyConn{payload: payload}
	conn, err := new(Client).upgrade(t.Context(), raw, &url.URL{Scheme: "ws", Host: "example.test", Path: "/ws"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil && raw.reply.Len() >= len(payload) {
		t.Fatal("first frame was not buffered with the handshake")
	}
	return conn
}

func TestWebSocketUpgradeBufferedFrame(t *testing.T) {
	payloads := [][]byte{
		[]byte("first frame"),
		bytes.Repeat([]byte("partly buffered"), ws.DefaultClientReadBufferSize),
		[]byte("last frame"),
	}
	var conns []*WebsocketConn
	for _, payload := range payloads {
		conn := upgradeWithReply(t, payload)
		defer conn.Conn.Close()
		conns = append(conns, conn)
	}
	for i, conn := range conns {
		got := make([]byte, len(payloads[i]))
		if _, err := io.ReadFull(conn, got); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(got, payloads[i]) {
			t.Fatalf("unexpected frame on connection %d", i)
		}
	}
}

func BenchmarkWebSocketUpgrade(b *testing.B) {
	for _, tc := range []struct {
		name    string
		payload []byte
	}{
		{"HandshakeOnly", nil},
		{"WithFirstFrame", []byte("first frame")},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				conn := upgradeWithReply(b, tc.payload)
				conn.Conn.Close()
			}
		})
	}
}
