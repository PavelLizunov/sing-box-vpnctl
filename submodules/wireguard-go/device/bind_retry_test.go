package device_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/sagernet/wireguard-go/conn"
	"github.com/sagernet/wireguard-go/device"
	"github.com/sagernet/wireguard-go/tun"
)

type retryTestBind struct {
	conn.Bind
	requests []uint16
	busy     bool
	open     bool
}

func (b *retryTestBind) Open(port uint16) ([]conn.ReceiveFunc, uint16, error) {
	b.requests = append(b.requests, port)
	if b.busy {
		return nil, 0, errors.New("port busy")
	}
	b.open = true
	if port == 0 {
		port = 40000
	}
	return nil, port, nil
}

func (b *retryTestBind) Close() error {
	b.open = false
	return nil
}

func TestBindRetryPort(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		want         []uint16
	}{
		{"fixed", "listen_port=51820", []uint16{51820, 51820, 51820}},
		{"auto", "listen_port=0", []uint16{0, 40000, 0}},
		{"reset", "listen_port=51820\nlisten_port=0", []uint16{0, 40000, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &retryTestBind{Bind: conn.NewStdNetBind(nil)}
			link := &testTUN{name: "retry", inbound: make(chan []byte), events: make(chan tun.Event), done: make(chan struct{})}
			defer close(link.events)
			d := device.NewDevice(t.Context(), link, b, device.NewLogger(device.LogLevelSilent, ""), 1)
			defer d.Close()
			if err := d.IpcSet(tc.config); err != nil {
				t.Fatal(err)
			}
			if err := d.Up(); err != nil {
				t.Fatal(err)
			}
			if err := d.Down(); err != nil {
				t.Fatal(err)
			}
			b.busy = true
			if err := d.Up(); err == nil || b.open {
				t.Fatal("busy port must leave the device down")
			}
			if err := d.BindUpdate(); err != nil {
				t.Fatal(err)
			}
			b.busy = false
			if err := d.Up(); err != nil || !b.open {
				t.Fatalf("bind did not recover: %v", err)
			}
			d.Close()
			if err := d.BindUpdate(); err != nil || b.open {
				t.Fatal("closed device reopened")
			}
			if !slices.Equal(b.requests, tc.want) {
				t.Fatalf("requested ports = %v, want %v", b.requests, tc.want)
			}
		})
	}
}
