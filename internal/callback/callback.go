package callback

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"time"
)

type policy struct{ public, internal string }

var configured atomic.Pointer[policy]

// Configure sets the operator-approved destinations at startup.
func Configure(public, internal string) {
	configured.Store(&policy{public: public, internal: internal})
}

var errDestination = errors.New("callback_destination_denied")

// Destinations must be approved by the operator using exact host:port pairs.
// Internal destinations require a separate explicit approval.
func approved(raw string) (*url.URL, bool, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path == "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, false, errDestination
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	target := net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	contains := func(name string) bool {
		value := os.Getenv(name)
		if p := configured.Load(); p != nil {
			if name == "OWAFS_CALLBACK_HOSTS" {
				value = p.public
			} else {
				value = p.internal
			}
		}
		for _, entry := range strings.Split(value, ",") {
			if strings.ToLower(strings.TrimSpace(entry)) == target {
				return true
			}
		}
		return false
	}
	internal := contains("OWAFS_CALLBACK_INTERNAL_HOSTS")
	if !internal && (u.Scheme != "https" || !contains("OWAFS_CALLBACK_HOSTS")) {
		return nil, false, errDestination
	}
	return u, internal, nil
}

func Valid(raw string) bool {
	_, _, err := approved(raw)
	return err == nil
}

var blocked = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2001:db8::/32"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, prefix := range blocked {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Client disables proxies and redirects. DNS is resolved at dial time and
// connections use the checked IP directly, preserving TLS hostname verification.
func Client(timeout time.Duration) *http.Client {
	return newClient(timeout, net.DefaultResolver.LookupNetIP)
}

func newClient(timeout time.Duration, resolve func(context.Context, string, string) ([]netip.Addr, error)) *http.Client {
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, errDestination
			}
			_, internal, err := approved("https://" + net.JoinHostPort(host, port) + "/")
			if err != nil {
				return nil, err
			}
			ips, err := resolve(ctx, "ip", host)
			if err != nil || len(ips) == 0 {
				return nil, errDestination
			}
			for _, ip := range ips {
				if !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || ip.Zone() != "" || (!internal && !public(ip)) {
					return nil, errDestination
				}
			}
			var last error
			dialer := net.Dialer{Timeout: timeout}
			for _, ip := range ips {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		DisableKeepAlives:     true,
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
