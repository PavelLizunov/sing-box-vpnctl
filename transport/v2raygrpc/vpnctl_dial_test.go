package v2raygrpc

import (
	"context"
	"errors"
	"io"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"

	"google.golang.org/grpc"
	"google.golang.org/grpc/test/bufconn"
)

type testDialer struct {
	N.DefaultDialer
	started  chan struct{}
	listener *bufconn.Listener
	online   atomic.Bool
}

func (d *testDialer) DialContext(ctx context.Context, network string, destination M.Socksaddr) (net.Conn, error) {
	if d.online.Load() {
		return d.listener.DialContext(ctx)
	}
	select {
	case d.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

type echoService struct {
	UnimplementedGunServiceServer
}

func (echoService) Tun(stream GunService_TunServer) error {
	hunk, err := stream.Recv()
	if err != nil {
		return err
	}
	return stream.Send(hunk)
}

func TestGRPCDialCancellation(t *testing.T) {
	for _, cause := range []string{"caller", "interface", "client"} {
		t.Run(cause, func(t *testing.T) {
			dialer := &testDialer{started: make(chan struct{}, 1), listener: bufconn.Listen(1 << 16)}
			defer dialer.listener.Close()
			server := grpc.NewServer()
			RegisterGunServiceCustomNameServer(server, echoService{}, "test")
			go server.Serve(dialer.listener)
			defer server.Stop()
			parent, cancelClient := context.WithCancel(t.Context())
			defer cancelClient()
			client, err := NewClient(parent, dialer, M.ParseSocksaddr("127.0.0.1:1"), option.V2RayGRPCOptions{ServiceName: "test"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer client.Close()
			dial := func(ctx context.Context) <-chan error {
				result := make(chan error, 1)
				go func() {
					conn, err := client.DialContext(ctx)
					if conn != nil {
						conn.Close()
					}
					result <- err
				}()
				return result
			}
			firstCtx, cancelFirst := context.WithCancel(t.Context())
			defer cancelFirst()
			first := dial(firstCtx)
			select {
			case <-dialer.started:
			case <-time.After(3 * time.Second):
				t.Fatal("first dial did not start")
			}
			waitCtx, cancelWait := context.WithTimeout(t.Context(), 100*time.Millisecond)
			defer cancelWait()
			select {
			case err := <-dial(waitCtx):
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("waiting dial: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("waiting dial ignored its own deadline")
			}
			switch cause {
			case "caller":
				cancelFirst()
			case "interface":
				client.Close()
			case "client":
				cancelClient()
			}
			select {
			case err := <-first:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("first dial: %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("first dial ignored cancellation")
			}
			if cause == "client" {
				return
			}
			dialer.online.Store(true)
			for range 2 {
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
				conn, err := client.DialContext(ctx)
				cancel()
				if err != nil {
					t.Fatal(err)
				}
				timer := time.AfterFunc(3*time.Second, func() { conn.Close() })
				if _, err := conn.Write([]byte("echo")); err != nil {
					t.Fatal(err)
				}
				var reply [4]byte
				if _, err := io.ReadFull(conn, reply[:]); err != nil || string(reply[:]) != "echo" {
					t.Fatalf("reply %q, error %v", reply, err)
				}
				timer.Stop()
				conn.Close()
				client.Close()
			}
		})
	}
}
