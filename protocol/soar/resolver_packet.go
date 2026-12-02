//go:build with_soar

package soar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"sync"
	"time"

	C "github.com/sagernet/sing-box/constant"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	"github.com/sagernet/sing/common/pipe"
)

type resolverSocket struct {
	destination M.Socksaddr
	conn        net.PacketConn
	err         error
}

type resolverPacket struct {
	data []byte
	from net.Addr
}

type resolverPacketConn struct {
	ctx       context.Context
	cancel    context.CancelFunc
	stop      func() bool
	closeOnce sync.Once
	closeErr  error

	sockets   map[M.Socksaddr]resolverSocket
	localAddr net.Addr
	single    net.PacketConn
	packets   chan resolverPacket
	readLimit pipe.Deadline
}

func listenResolverPackets(ctx context.Context, dialer N.Dialer, resolvers []string, tcp string) (net.PacketConn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	sockets := make(map[M.Socksaddr]resolverSocket, len(resolvers))
	if tcp != "only" {
		if len(resolvers) == 1 {
			destination := M.ParseSocksaddr(resolvers[0])
			sockets[destination] = openResolverSocket(ctx, dialer, destination)
		} else {
			openResolverSockets(ctx, dialer, resolvers, sockets)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	c := &resolverPacketConn{
		ctx: ctx, cancel: cancel, sockets: sockets, localAddr: &net.UDPAddr{},
		readLimit: pipe.MakeDeadline(),
	}
	var openErrors []error
	var opened []net.PacketConn
	for _, resolver := range resolvers {
		socket := sockets[M.ParseSocksaddr(resolver)]
		if socket.conn != nil {
			opened = append(opened, socket.conn)
		} else if socket.err != nil {
			openErrors = append(openErrors, socket.err)
		}
	}
	if err := ctx.Err(); err != nil {
		_ = c.closeSockets()
		return nil, err
	}
	if len(opened) == 0 && tcp == "off" {
		_ = c.closeSockets()
		return nil, errors.Join(openErrors...)
	}
	if len(opened) > 0 {
		c.localAddr = opened[0].LocalAddr()
	}
	if len(opened) == 1 {
		c.single = opened[0]
	} else if len(opened) > 1 {
		c.packets = make(chan resolverPacket)
		for _, conn := range opened {
			go c.readSocket(conn)
		}
	}
	// Invariant: Soar always receives a PacketConn, so with no UDP sockets the bundle must keep the library waiting for TCP instead of ending its receive loop.
	c.stop = context.AfterFunc(ctx, func() { _ = c.closeSockets() })
	return c, nil
}

func openResolverSocket(ctx context.Context, dialer N.Dialer, destination M.Socksaddr) resolverSocket {
	conn, err := dialer.ListenPacket(ctx, destination)
	if err != nil {
		if conn != nil {
			_ = conn.Close()
			conn = nil
		}
		err = fmt.Errorf("open soar resolver socket for %s: %w", destination, err)
	}
	return resolverSocket{destination: destination, conn: conn, err: err}
}

func openResolverSockets(ctx context.Context, dialer N.Dialer, resolvers []string, sockets map[M.Socksaddr]resolverSocket) {
	ctx, cancel := context.WithTimeout(ctx, C.TCPTimeout)
	defer cancel()
	results := make(chan resolverSocket)
	for _, resolver := range resolvers {
		destination := M.ParseSocksaddr(resolver)
		sockets[destination] = resolverSocket{err: fmt.Errorf("open soar resolver socket for %s: %w", destination, context.DeadlineExceeded)}
		go func() {
			socket := openResolverSocket(ctx, dialer, destination)
			select {
			case results <- socket:
			case <-ctx.Done():
				if socket.conn != nil {
					_ = socket.conn.Close()
				}
			}
		}()
	}
	for range resolvers {
		select {
		case socket := <-results:
			sockets[socket.destination] = socket
		case <-ctx.Done():
			return
		}
	}
}

func (c *resolverPacketConn) readSocket(conn net.PacketConn) {
	// Quirk: 4096 matches the receive buffer of Soar's own UDP read loop.
	buffer := make([]byte, 4096)
	for {
		n, from, err := conn.ReadFrom(buffer)
		if err != nil {
			return
		}
		select {
		case c.packets <- resolverPacket{data: bytes.Clone(buffer[:n]), from: from}:
		case <-c.ctx.Done():
			return
		}
	}
}

func (c *resolverPacketConn) ReadFrom(p []byte) (int, net.Addr, error) {
	if c.single != nil {
		return c.single.ReadFrom(p)
	}
	select {
	case <-c.ctx.Done():
		return 0, nil, net.ErrClosed
	case <-c.readLimit.Wait():
		return 0, nil, os.ErrDeadlineExceeded
	case packet := <-c.packets:
		return copy(p, packet.data), packet.from, nil
	}
}

func (c *resolverPacketConn) WriteTo(p []byte, addr net.Addr) (int, error) {
	if c.ctx.Err() != nil {
		return 0, net.ErrClosed
	}
	var destination M.Socksaddr
	if udpAddr, ok := addr.(*net.UDPAddr); ok {
		// Quirk: SocksaddrFromNet drops the IPv6 zone on a *net.UDPAddr.
		destination = M.SocksaddrFromNetIP(udpAddr.AddrPort()).Unwrap()
	} else {
		destination = M.SocksaddrFromNet(addr).Unwrap()
	}
	socket, found := c.sockets[destination]
	if !found {
		return 0, fmt.Errorf("no soar UDP socket for resolver %s", destination)
	}
	if socket.err != nil {
		return 0, socket.err
	}
	return socket.conn.WriteTo(p, addr)
}

func (c *resolverPacketConn) Close() error {
	c.stop()
	return c.closeSockets()
}

func (c *resolverPacketConn) closeSockets() error {
	c.closeOnce.Do(func() {
		c.cancel()
		for _, socket := range c.sockets {
			if socket.conn != nil {
				c.closeErr = errors.Join(c.closeErr, socket.conn.Close())
			}
		}
	})
	return c.closeErr
}

func (c *resolverPacketConn) LocalAddr() net.Addr { return c.localAddr }

func (c *resolverPacketConn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}

func (c *resolverPacketConn) SetReadDeadline(t time.Time) error {
	if c.single != nil {
		return c.single.SetReadDeadline(t)
	}
	c.readLimit.Set(t)
	return nil
}

func (c *resolverPacketConn) SetWriteDeadline(t time.Time) error {
	var err error
	for _, socket := range c.sockets {
		if socket.conn != nil {
			err = errors.Join(err, socket.conn.SetWriteDeadline(t))
		}
	}
	return err
}
