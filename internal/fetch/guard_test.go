package fetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
)

func TestCheckIP(t *testing.T) {
	tests := []struct {
		ip     string
		public bool
	}{
		{"104.16.1.1", true},
		{"185.4.36.10", true},
		{"9.255.255.255", true},
		{"11.0.0.0", true},
		{"100.63.255.255", true},
		{"100.128.0.0", true},
		{"172.15.255.255", true},
		{"172.32.0.0", true},
		{"223.255.255.255", true},
		{"0.0.0.0", false},
		{"0.1.2.3", false},
		{"10.0.0.1", false},
		{"100.64.0.1", false},
		{"100.127.255.255", false},
		{"127.0.0.1", false},
		{"127.255.255.254", false},
		{"169.254.169.254", false},
		{"172.16.0.1", false},
		{"172.31.255.255", false},
		{"192.0.0.1", false},
		{"192.0.2.1", false},
		{"192.88.99.1", false},
		{"192.168.1.1", false},
		{"198.18.0.1", false},
		{"198.19.255.255", false},
		{"198.51.100.1", false},
		{"203.0.113.1", false},
		{"224.0.0.1", false},
		{"239.255.255.250", false},
		{"240.0.0.1", false},
		{"255.255.255.255", false},
		{"::", false},
		{"::1", false},
		{"::ffff:192.168.1.1", false},
		{"::ffff:104.16.1.1", false},
		{"fe80::1", false},
		{"fe80::1%eth0", false},
		{"fd00::1", false},
		{"ff02::1", false},
		{"64:ff9b::c0a8:101", false},
		{"2002:c0a8:101::1", false},
		{"2001:0:c0a8:101::1", false},
		{"2606:4700::1111", false},
	}
	for _, tt := range tests {
		err := checkIP(netip.MustParseAddr(tt.ip))
		if (err == nil) != tt.public {
			t.Errorf("checkIP(%s) = %v, want public = %v", tt.ip, err, tt.public)
		}
		if err != nil && !errors.Is(err, ErrForbidden) {
			t.Errorf("checkIP(%s) = %v, want ErrForbidden", tt.ip, err)
		}
	}
}

func TestCheckURL(t *testing.T) {
	tests := []struct {
		url string
		ok  bool
	}{
		{"https://www.proshop.dk/x/1?a=b", true},
		{"http://www.proshop.dk:80/", true},
		{"https://www.proshop.dk:443/", true},
		{"https://1.1.1.1/", true},
		{"ftp://www.proshop.dk/", false},
		{"file:///etc/passwd", false},
		{"javascript:alert(1)", false},
		{"//www.proshop.dk/", false},
		{"https:///path", false},
		{"https://user:pw@www.proshop.dk/", false},
		{"https://user@www.proshop.dk/", false},
		{"http://www.proshop.dk:8080/", false},
		{"http://www.proshop.dk:22/", false},
		{"http://127.0.0.1/", false},
		{"http://[::1]/", false},
		{"http://[::ffff:10.0.0.1]/", false},
	}
	for _, tt := range tests {
		u, err := url.Parse(tt.url)
		if err != nil {
			t.Fatal(err)
		}
		if err := checkURL(u); (err == nil) != tt.ok {
			t.Errorf("checkURL(%s) = %v, want ok = %v", tt.url, err, tt.ok)
		}
	}
}

func TestControlDialChecksPort(t *testing.T) {
	if err := controlDial("tcp4", "1.1.1.1:443", nil); err != nil {
		t.Errorf("public address on 443: %v", err)
	}
	for _, a := range []string{"1.1.1.1:22", "10.0.0.1:443", "nonsense"} {
		if err := controlDial("tcp4", a, nil); !errors.Is(err, ErrForbidden) {
			t.Errorf("controlDial(%s) = %v, want ErrForbidden", a, err)
		}
	}
}

// The production client must refuse names that resolve to a private address, and
// other ways to write one, even though the link itself looks fine.
func TestProductionClientRefusesLoopback(t *testing.T) {
	reached := false
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer srv.Close()

	c := New(Options{})
	_, err := c.Get(context.Background(), "http://localhost/")
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("localhost: %v, want ErrForbidden", err)
	}

	// Go below the link check, to the socket.
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	conn, err := newTransport().DialContext(context.Background(), "tcp", net.JoinHostPort("localhost", port))
	if err == nil {
		conn.Close()
	}
	if !errors.Is(err, ErrForbidden) {
		t.Errorf("dial: %v, want ErrForbidden", err)
	}
	if reached {
		t.Error("the local server was reached")
	}
}

func TestProductionTransportIgnoresProxy(t *testing.T) {
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	if tr := newTransport(); tr.Proxy != nil {
		t.Error("the transport uses a proxy")
	}
}
