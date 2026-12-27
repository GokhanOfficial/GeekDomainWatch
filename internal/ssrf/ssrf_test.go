package ssrf

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
	"time"
)

func TestReserved(t *testing.T) {
	for _, s := range []string{"0.0.0.0", "127.1.1.1", "10.0.0.1", "100.64.0.1", "169.254.169.254", "192.0.2.1", "172.16.0.1", "198.18.0.1", "198.51.100.1", "203.0.113.1", "224.0.0.1", "240.0.0.1", "::", "::1", "fc00::1", "fe80::1", "::ffff:192.168.1.2", "64:ff9b::1", "2001:db8::1", "2002::1", "3fff::1", "2001::1"} {
		if Public(netip.MustParseAddr(s)) {
			t.Fatal(s)
		}
	}
	for _, s := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !Public(netip.MustParseAddr(s)) {
			t.Fatal(s)
		}
	}
	_, e := Client().Get("http://127.0.0.1/")
	if !errors.Is(e, ErrBlocked) {
		t.Fatal(e)
	}
	req, _ := http.NewRequest("GET", "https://example.com", nil)
	if Client().CheckRedirect(req, make([]*http.Request, 6)) == nil {
		t.Fatal("redirect")
	}
}

func TestPinnedDualStack(t *testing.T) {
	v6 := netip.MustParseAddr("2606:4700:4700::1111")
	v4 := netip.MustParseAddr("8.8.8.8")
	var seen []string
	dial := func(ctx context.Context, n, a string) (net.Conn, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 4*time.Second {
			t.Fatal("budget")
		}
		seen = append(seen, a)
		return nil, errors.New("down")
	}
	_, e := connect(context.Background(), "tcp", "443", []netip.Addr{v6, netip.MustParseAddr("::1")}, dial)
	if !errors.Is(e, ErrBlocked) || len(seen) > 0 {
		t.Fatal(e)
	}
	connect(context.Background(), "tcp", "443", []netip.Addr{v6, v6, v4}, dial)
	if len(seen) < 2 || seen[1] != "8.8.8.8:443" {
		t.Fatal(seen)
	}
}

func TestResolveRejectsPrivateAddresses(t *testing.T) {
	for _, s := range []string{"127.0.0.1", "::1", "::ffff:10.0.0.1", "169.254.169.254"} {
		if ips, e := Resolve(context.Background(), s); !errors.Is(e, ErrBlocked) || ips != nil {
			t.Fatal(s, ips, e)
		}
	}
	if ips, e := Resolve(context.Background(), "::ffff:8.8.8.8"); e != nil || len(ips) != 1 || ips[0].String() != "8.8.8.8" {
		t.Fatal(ips, e)
	}
}
