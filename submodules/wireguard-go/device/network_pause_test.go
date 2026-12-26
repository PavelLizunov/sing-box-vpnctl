package device_test

import (
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing/service"
	"github.com/sagernet/sing/service/pause"
	"github.com/sagernet/wireguard-go/conn"
	"github.com/sagernet/wireguard-go/device"
	"github.com/sagernet/wireguard-go/tun"
)

func TestStartupDuringNetworkPause(t *testing.T) {
	ctx := pause.WithDefaultManager(t.Context())
	manager := service.FromContext[pause.Manager](ctx)
	manager.NetworkPause()
	link := &testTUN{name: "paused", inbound: make(chan []byte), events: make(chan tun.Event), done: make(chan struct{})}
	dev := device.NewDevice(ctx, link, conn.NewStdNetBind(nil), device.NewLogger(device.LogLevelError, "paused: "), 1)
	defer dev.Close()
	defer close(link.events)
	for _, event := range []tun.Event{tun.EventUp, 0} {
		select {
		case link.events <- event:
		case <-time.After(5 * time.Second):
			t.Fatal("TUN event reader stalled")
		}
	}
	config, err := dev.IpcGet()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(config, "listen_port=") {
		t.Fatal("TUN startup opened a socket during a network pause")
	}
	manager.NetworkWake()
	if err := dev.Up(); err != nil {
		t.Fatal(err)
	}
	if devicePort(t, dev) == 0 {
		t.Fatal("device did not bind after network wake")
	}
}
