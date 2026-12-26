package conn

import (
	"errors"
	"net"
	"syscall"
	"testing"
)

func TestSingleFamilyPort(t *testing.T) {
	for _, family := range []string{"udp4", "udp6"} {
		t.Run(family, func(t *testing.T) {
			address := &net.UDPAddr{IP: net.IPv4zero}
			if family == "udp6" {
				address.IP = net.IPv6zero
			}
			holder, err := net.ListenUDP(family, address)
			if errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EADDRNOTAVAIL) {
				t.Skipf("%s unavailable: %v", family, err)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer holder.Close()
			port := uint16(holder.LocalAddr().(*net.UDPAddr).Port)
			bind := NewStdNetBind(func(network, _ string, _ syscall.RawConn) error {
				if network != family {
					return syscall.EAFNOSUPPORT
				}
				return nil
			}).(*StdNetBind)
			defer bind.Close()
			if _, _, err = bind.Open(port); err == nil {
				t.Fatal("opened another port despite a fixed port conflict")
			}
			if err = holder.Close(); err != nil {
				t.Fatal(err)
			}
			if _, actual, err := bind.Open(port); err != nil || actual != port {
				t.Fatalf("reopen port = %d, want %d, err = %v", actual, port, err)
			}
			if err = bind.Close(); err != nil {
				t.Fatal(err)
			}
			if _, actual, err := bind.Open(0); err != nil || actual == 0 {
				t.Fatalf("automatic port = %d, err = %v", actual, err)
			}
		})
	}
}
