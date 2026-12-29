// Package netguard is the way to addresses that users enter: of models, MCP
// servers, webhooks and so on. Butter runs inside a network whose services often
// trust whoever reaches them, so only public addresses may be connected to, and
// what the administrator allows.
//
// The check is made on the IP address of each connection. A name that resolves
// to something else later, and a redirect, therefore do not get around it.
//
// A transparent proxy that answers DNS with made-up addresses (the "fake IP" mode
// of Clash and others, usually 198.18.0.0/15) makes every name look internal.
// Behind one, that network has to be allowed.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// ErrNotAllowed is wrapped by the error of a request to an address that is
// neither public nor allowed.
var ErrNotAllowed = errors.New("is not a public address; an administrator can allow it in outbound.allow")

// policy is what may be reached beside public addresses.
type policy struct {
	hosts    map[string]bool
	suffixes []string // with their leading dot
	networks []netip.Prefix
}

var current atomic.Pointer[policy]

func init() { current.Store(&policy{}) }

// Configure sets what may be reached beside public addresses, for the whole
// process: IP addresses, networks such as 10.1.0.0/16, host names, and all names
// below a domain such as *.svc.cluster.local.
func Configure(allow []string) error {
	p := &policy{hosts: map[string]bool{}}
	for _, entry := range allow {
		entry = strings.ToLower(strings.TrimSpace(entry))
		if network, err := netip.ParsePrefix(entry); err == nil {
			p.networks = append(p.networks, network.Masked())
			continue
		}
		if ip, err := netip.ParseAddr(entry); err == nil {
			p.networks = append(p.networks, netip.PrefixFrom(ip.Unmap(), ip.Unmap().BitLen()))
			continue
		}
		name, wildcard := strings.CutPrefix(entry, "*.")
		if name == "" || strings.ContainsAny(name, "*/:@ ") {
			return fmt.Errorf("outbound.allow: %q is no IP address, network, host name or *.domain", entry)
		}
		if wildcard {
			p.suffixes = append(p.suffixes, "."+name)
		} else {
			p.hosts[name] = true
		}
	}
	current.Store(p)
	return nil
}

func (p *policy) allowsName(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if p.hosts[host] {
		return true
	}
	for _, suffix := range p.suffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

func (p *policy) checkIP(ip netip.Addr) error {
	ip = ip.Unmap().WithZone("")
	if IsPublic(ip) {
		return nil
	}
	for _, network := range p.networks {
		if network.Contains(ip) {
			return nil
		}
	}
	return fmt.Errorf("%s %w", ip, ErrNotAllowed)
}

// special are the networks that netip has no question for, and single addresses
// at which a cloud offers something to its own machines.
var special = prefixes(
	"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24", "198.18.0.0/15",
	"198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4", "168.63.129.16/32",
	// IPv6 addresses that stand for an IPv4 address, and those for documentation
	// or sites.
	"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "2002::/16", "2001::/32", "2001:db8::/32", "3fff::/20", "fec0::/10",
)

func prefixes(texts ...string) (out []netip.Prefix) {
	for _, text := range texts {
		out = append(out, netip.MustParsePrefix(text))
	}
	return out
}

// IsPublic reports whether ip is an address on the Internet.
func IsPublic(ip netip.Addr) bool {
	ip = ip.Unmap().WithZone("")
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, network := range special {
		if network.Contains(ip) {
			return false
		}
	}
	return true
}

// proxies are the addresses of the proxies the environment names. They are the
// administrator's choice.
var proxies sync.Map

func dial(ctx context.Context, network, address string) (net.Conn, error) {
	d := net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
	p := current.Load()
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	if _, isProxy := proxies.Load(address); !isProxy && !p.allowsName(host) {
		// Called with each address the name resolves to, before connecting.
		d.Control = func(_, address string, _ syscall.RawConn) error {
			to, err := netip.ParseAddrPort(address)
			if err != nil {
				return err
			}
			return p.checkIP(to.Addr())
		}
	}
	return d.DialContext(ctx, network, address)
}

// Replaced by tests.
var (
	fromEnvironment = http.ProxyFromEnvironment
	lookup          = net.DefaultResolver.LookupNetIP
)

// proxy asks the environment. A proxy makes the connection itself, so the
// address is checked here. A name that only the proxy can resolve is left to it.
func proxy(req *http.Request) (*url.URL, error) {
	via, err := fromEnvironment(req)
	if via == nil || err != nil {
		return nil, err
	}
	host, p := req.URL.Hostname(), current.Load()
	if !p.allowsName(host) {
		ips, _ := lookup(req.Context(), "ip", host)
		for _, ip := range ips {
			if err := p.checkIP(ip); err != nil {
				return nil, err
			}
		}
	}
	proxies.Store(addressOf(via), true)
	return via, nil
}

func addressOf(u *url.URL) string {
	port := u.Port()
	if port == "" {
		port = map[string]string{"https": "443", "socks5": "1080", "socks5h": "1080"}[u.Scheme]
	}
	if port == "" {
		port = "80"
	}
	return net.JoinHostPort(u.Hostname(), port)
}

// Transport connects only to addresses that may be reached.
var Transport http.RoundTripper = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DialContext, t.Proxy = dial, proxy
	return t
}()

// Client returns a client for an address that a user entered. Zero timeout is
// none.
func Client(timeout time.Duration) *http.Client {
	return &http.Client{Transport: Transport, Timeout: timeout}
}
