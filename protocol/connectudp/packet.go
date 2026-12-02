//go:build with_connectudp

package connectudp

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"time"

	"github.com/sagernet/quic-go"
	"github.com/sagernet/quic-go/http3"
	"github.com/sagernet/quic-go/quicvarint"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/pipe"
)

const (
	datagramCapsule = 0
	maxUDPPayload   = 65527
	maxCapsule      = 1 << 20
)

var (
	_ net.Conn       = (*packetConn)(nil)
	_ net.PacketConn = (*packetConn)(nil)
)

// Protocol: the receive loops and Context ID handling follow transport/http/capsule.go in SagerNet/sing-box v1.15.0-alpha.16 with the pinned quic-go capsule codec.
type packetConn struct {
	raw         net.Conn
	conn        *quic.Conn
	stream      *http3.RequestStream
	datagrams   bool
	destination M.Socksaddr
	packets     chan []byte
	readLimit   pipe.Deadline
	ctx         context.Context
	cancel      context.CancelCauseFunc
	stopReset   func() bool
	closeOnce   sync.Once
	writeMu     sync.Mutex
}

func newPacketConn(generation context.Context, raw net.Conn, conn *quic.Conn, stream *http3.RequestStream, datagrams bool, destination M.Socksaddr) *packetConn {
	ctx, cancel := context.WithCancelCause(generation)
	c := &packetConn{
		raw: raw, conn: conn, stream: stream, datagrams: datagrams, destination: destination,
		packets: make(chan []byte, 32), readLimit: pipe.MakeDeadline(), ctx: ctx, cancel: cancel,
	}
	c.stopReset = context.AfterFunc(generation, func() { c.closeWithError(net.ErrClosed) })
	go func() {
		c.finish(c.readCapsules())
	}()
	if datagrams {
		go func() {
			c.finish(c.readDatagrams())
		}()
	}
	return c
}

func (c *packetConn) readDatagrams() error {
	for {
		datagram, err := c.stream.ReceiveDatagram(c.ctx)
		if err != nil {
			return err
		}
		contextID, length, err := quicvarint.Parse(datagram)
		if err == nil && contextID == 0 && !c.deliver(datagram[length:]) {
			return context.Cause(c.ctx)
		}
	}
}

func (c *packetConn) readCapsules() error {
	parser := http3.NewCapsuleParser(bufio.NewReader(c.stream))
	for {
		kind, capsule, err := parser.Next()
		if err != nil {
			return err
		}
		if capsule.Remaining() > maxCapsule {
			return fmt.Errorf("connect-udp: capsule too large")
		}
		if kind == datagramCapsule {
			contextID, err := quicvarint.Read(capsule)
			if err != nil {
				return fmt.Errorf("connect-udp: invalid datagram Context ID: %w", err)
			}
			if contextID == 0 && capsule.Remaining() <= maxUDPPayload {
				packet := make([]byte, capsule.Remaining())
				if _, err := io.ReadFull(capsule, packet); err != nil {
					return err
				}
				if !c.deliver(packet) {
					return context.Cause(c.ctx)
				}
				continue
			}
		}
		if err := capsule.Discard(); err != nil {
			return err
		}
	}
}

func (c *packetConn) deliver(packet []byte) bool {
	select {
	case c.packets <- packet:
		return true
	case <-c.ctx.Done():
		return false
	}
}

func (c *packetConn) Read(b []byte) (int, error) {
	deadline := c.readLimit.Wait()
	select {
	case <-c.ctx.Done():
		return 0, context.Cause(c.ctx)
	case <-deadline:
		return 0, os.ErrDeadlineExceeded
	default:
	}
	select {
	case <-c.ctx.Done():
		return 0, context.Cause(c.ctx)
	case <-deadline:
		return 0, os.ErrDeadlineExceeded
	case packet := <-c.packets:
		return copy(b, packet), nil
	}
}

func (c *packetConn) ReadFrom(b []byte) (int, net.Addr, error) {
	n, err := c.Read(b)
	if err != nil {
		return n, nil, err
	}
	return n, c.destination, nil
}

func (c *packetConn) Write(b []byte) (int, error) {
	if c.ctx.Err() != nil {
		return 0, context.Cause(c.ctx)
	}
	if len(b) > maxUDPPayload {
		return 0, fmt.Errorf("connect-udp: UDP payload too large")
	}
	datagram := make([]byte, 1+len(b)) // RFC 9298 Context ID 0.
	copy(datagram[1:], b)
	if c.datagrams {
		if err := c.stream.SendDatagram(datagram); err != nil {
			return 0, err
		}
	} else {
		c.writeMu.Lock()
		defer c.writeMu.Unlock()
		if err := http3.WriteCapsule(quicvarint.NewWriter(c.stream), datagramCapsule, datagram); err != nil {
			// Invariant: a failed write may leave a partial capsule on the stream, so the connection is finished rather than reused.
			c.finish(err)
			return 0, err
		}
	}
	return len(b), nil
}

func (c *packetConn) WriteTo(b []byte, addr net.Addr) (int, error) {
	if M.SocksaddrFromNet(addr).Unwrap() != c.destination {
		return 0, fmt.Errorf("connect-udp: destination differs from the tunnel target")
	}
	return c.Write(b)
}

func (c *packetConn) finish(err error) {
	c.stopReset()
	c.closeWithError(err)
}

func (c *packetConn) closeWithError(err error) {
	c.closeOnce.Do(func() {
		c.cancel(err)
		c.conn.CloseWithError(quic.ApplicationErrorCode(http3.ErrCodeNoError), "")
		c.raw.Close()
	})
}

func (c *packetConn) Close() error {
	c.finish(net.ErrClosed)
	return nil
}

func (c *packetConn) LocalAddr() net.Addr  { return c.raw.LocalAddr() }
func (c *packetConn) RemoteAddr() net.Addr { return c.destination }

func (c *packetConn) SetDeadline(t time.Time) error {
	c.readLimit.Set(t)
	return c.SetWriteDeadline(t)
}

func (c *packetConn) SetReadDeadline(t time.Time) error {
	c.readLimit.Set(t)
	return nil
}

func (c *packetConn) SetWriteDeadline(t time.Time) error {
	if c.datagrams && !t.IsZero() {
		return errors.ErrUnsupported
	}
	return c.stream.SetWriteDeadline(t)
}
