package checker

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/GokhanOfficial/GeekDomainWatch/internal/ssrf"
)

// fakeConn is a connection to peer that yields body and then fails with err.
type fakeConn struct {
	net.Conn
	peer string
	body string
	err  error
}

func (f *fakeConn) Read(b []byte) (int, error) {
	if f.body == "" {
		return 0, f.err
	}
	n := copy(b, f.body)
	f.body = f.body[n:]
	return n, nil
}
func (f *fakeConn) Write(b []byte) (int, error) { return len(b), nil }
func (f *fakeConn) Close() error                { return nil }
func (f *fakeConn) SetDeadline(time.Time) error { return nil }
func (f *fakeConn) RemoteAddr() net.Addr {
	return net.TCPAddrFromAddrPort(netip.MustParseAddrPort(f.peer))
}

var errReset = &net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}

func TestWHOISFailsOverToOtherAddresses(t *testing.T) {
	const good = "Expires: 2028-09-13\n"
	eof := func(peer, body string) *fakeConn { return &fakeConn{peer: peer, body: body, err: io.EOF} }
	reset := func(peer, body string) *fakeConn { return &fakeConn{peer: peer, body: body, err: errReset} }
	v4 := func(n int) string { return fmt.Sprintf("192.0.2.%d", n) }
	all := []string{"2001:db8::1", v4(1), "2001:db8::2", v4(2), v4(3), v4(4)}
	timeout := &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}
	for _, tc := range []struct {
		name    string
		conns   map[string]*fakeConn // by dialed host; missing hosts refuse
		addrs   []string
		blocked bool
		dialed  []string
		ok      bool
	}{
		{"reset, same family first", map[string]*fakeConn{"h": reset(v4(1)+":43", ""), v4(2): eof(v4(2)+":43", good)}, all, false, []string{"h", v4(2)}, true},
		{"silent close", map[string]*fakeConn{"h": eof(v4(1)+":43", ""), v4(2): eof(v4(2)+":43", good)}, all, false, []string{"h", v4(2)}, true},
		{"second alternative", map[string]*fakeConn{"h": reset(v4(1)+":43", ""), v4(2): reset(v4(2)+":43", ""), v4(3): eof(v4(3)+":43", good)}, all, false, []string{"h", v4(2), v4(3)}, true},
		{"at most three addresses", map[string]*fakeConn{"h": reset(v4(1)+":43", ""), v4(4): eof(v4(4)+":43", good)}, all, false, []string{"h", v4(2), v4(3)}, false},
		{"other family", map[string]*fakeConn{"h": reset("[2001:db8::1]:43", ""), v4(1): eof(v4(1)+":43", good)}, all[:2], false, []string{"h", v4(1)}, true},
		{"single address", map[string]*fakeConn{"h": reset(v4(1)+":43", "")}, []string{v4(1), v4(1)}, false, []string{"h"}, false},
		{"unsafe answer", map[string]*fakeConn{"h": reset(v4(1)+":43", ""), v4(2): eof(v4(2)+":43", good)}, all, true, []string{"h"}, false},
		{"partial reply", map[string]*fakeConn{"h": reset(v4(1)+":43", "Expi")}, all, false, []string{"h"}, false},
		{"timeout", map[string]*fakeConn{"h": {peer: v4(1) + ":43", err: timeout}}, all, false, []string{"h"}, false},
		{"refused", nil, all, false, []string{"h"}, false},
		{"answered", map[string]*fakeConn{"h": eof(v4(1)+":43", good)}, all, false, []string{"h"}, true},
	} {
		c := New()
		var dialed []string
		c.dial = func(_ context.Context, _, addr string) (net.Conn, error) {
			host, _, _ := net.SplitHostPort(addr)
			if host == "whois.example.com" {
				host = "h"
			}
			dialed = append(dialed, host)
			if f := tc.conns[host]; f != nil {
				return f, nil
			}
			return nil, errors.New("refused")
		}
		c.resolve = func(context.Context, string) ([]netip.Addr, error) {
			if tc.blocked {
				return nil, ssrf.ErrBlocked
			}
			var out []netip.Addr
			for _, a := range tc.addrs {
				out = append(out, netip.MustParseAddr(a))
			}
			return out, nil
		}
		s, e := c.exchangeHost(context.Background(), "whois.example.com", "example.com")
		if (e == nil && s == good) != tc.ok || !slices.Equal(dialed, tc.dialed) {
			t.Errorf("%s: %q %v, dialed %v", tc.name, s, e, dialed)
		}
	}
}

// Even an address that passed resolution goes through the guarded dialer.
func TestWHOISFailoverDialIsGuarded(t *testing.T) {
	c := New()
	guarded := c.dial
	c.dial = func(ctx context.Context, n, addr string) (net.Conn, error) {
		if strings.HasPrefix(addr, "whois.example.com") {
			return &fakeConn{peer: "192.0.2.1:43", err: errReset}, nil
		}
		conn, e := guarded(ctx, n, addr)
		if !errors.Is(e, ssrf.ErrBlocked) {
			t.Errorf("%s: %v", addr, e)
		}
		return conn, e
	}
	c.resolve = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	if _, e := c.exchangeHost(context.Background(), "whois.example.com", "example.com"); !errors.Is(e, syscall.ECONNRESET) {
		t.Fatal(e)
	}
}

func replies(calls *atomic.Int32, bodies ...string) ssrf.DialFunc {
	return func(context.Context, string, string) (net.Conn, error) {
		body := bodies[min(int(calls.Add(1)), len(bodies))-1]
		a, b := net.Pipe()
		go func() { defer b.Close(); bufio.NewReader(b).ReadString('\n'); fmt.Fprint(b, body) }()
		return a, nil
	}
}

func TestHKPacing(t *testing.T) {
	for host, want := range map[string]time.Duration{"whois.hkirc.hk": 11 * time.Second, "whois.example.com": 2 * time.Second} {
		c := New()
		var calls atomic.Int32
		c.dial = replies(&calls, "Expiry Date: 13-09-2028\n")
		start := time.Now()
		if _, e := c.lookup(context.Background(), host, "example.hk"); e != nil {
			t.Fatal(e)
		}
		if got := c.gates[host].next.Sub(start); got < want || got > want+time.Second {
			t.Errorf("%s: %v", host, got)
		}
	}
}

func TestIntervalNotice(t *testing.T) {
	for s, want := range map[string]time.Duration{
		"Please maintain at least 10-second interval between queries": 11 * time.Second,
		"please maintain at least a 5 seconds\r\ngap":                 6 * time.Second,
		"please maintain at least 900 seconds":                        0,
		"Query rate limit exceeded":                                   0,
	} {
		if got := intervalNotice(s); got != want {
			t.Errorf("%q: %v", s, got)
		}
	}
}

func TestIntervalNoticeIsNotALongBlock(t *testing.T) {
	const notice = "Query denied, please maintain at least 1-second interval\r\n"
	for _, tc := range []struct {
		bodies  []string
		limited bool
	}{
		{[]string{notice, "Expiry Date: 13-09-2028\n"}, false},
		{[]string{notice}, true},
	} {
		t.Run(fmt.Sprint(tc.limited), func(t *testing.T) {
			t.Parallel()
			c := NewWithBackoff(noStore{t})
			var calls atomic.Int32
			c.dial = replies(&calls, tc.bodies...)
			_, e := c.lookup(context.Background(), "whois.example.com", "example.hk")
			g := c.gates["whois.example.com"]
			if errors.Is(e, rateLimited) != tc.limited || calls.Load() != 2 || time.Until(g.blocked) > 0 {
				t.Fatal(e, calls.Load(), g.blocked)
			}
		})
	}
	c := NewWithBackoff(noStore{t})
	var calls atomic.Int32
	c.dial = replies(&calls, notice)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, e := c.lookup(ctx, "whois.example.com", "example.hk"); !errors.Is(e, context.DeadlineExceeded) || calls.Load() != 1 {
		t.Fatal(e, calls.Load())
	}
}

// noStore fails the test when a cooldown is persisted.
type noStore struct{ t *testing.T }

func (noStore) Meta(string) string { return "" }
func (s noStore) SetMeta(k, _ string) error {
	s.t.Error("persisted", k)
	return nil
}
