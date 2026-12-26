package v2raygrpc

import (
	"context"

	"google.golang.org/grpc"
	"google.golang.org/grpc/connectivity"
)

type pendingDial struct {
	done   chan struct{}
	cancel context.CancelFunc
}

func (c *Client) dial(ctx context.Context) (*grpc.ClientConn, error) {
	for {
		c.connAccess.Lock()
		if conn := c.conn.Load(); conn != nil && conn.GetState() != connectivity.Shutdown {
			c.connAccess.Unlock()
			return conn, nil
		}
		pending := c.pending
		if pending == nil {
			break
		}
		c.connAccess.Unlock()
		select {
		case <-pending.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-c.ctx.Done():
			return nil, c.ctx.Err()
		}
	}
	dialCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.ctx, cancel)
	c.pending = &pendingDial{make(chan struct{}), cancel}
	c.connAccess.Unlock()

	conn, err := grpc.DialContext(dialCtx, c.serverAddr, c.dialOptions...)
	c.connAccess.Lock()
	// Race: InterfaceUpdated calls Close to reset the transport, which must remain reusable.
	if dialCtx.Err() != nil {
		err = dialCtx.Err()
	} else if c.ctx.Err() != nil {
		err = c.ctx.Err()
	}
	if err == nil {
		c.conn.Store(conn)
	}
	close(c.pending.done)
	c.pending = nil
	c.connAccess.Unlock()
	stop()
	cancel()
	if err != nil {
		if conn != nil {
			conn.Close()
		}
		return nil, err
	}
	return conn, nil
}
