package laravelvat_test

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	var baseDialer net.Dialer
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, fmt.Errorf("test dial blocked invalid address %q: %w", addr, err)
		}
		if !isLoopbackHost(host) {
			return nil, fmt.Errorf("test tried to dial non-loopback host %q", host)
		}
		return baseDialer.DialContext(ctx, network, addr)
	}
	http.DefaultTransport = transport
	os.Exit(m.Run())
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}
