package netguard

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func configure(t *testing.T, allow ...string) {
	t.Helper()
	t.Cleanup(func() { _ = Configure(nil) })
	if err := Configure(allow); err != nil {
		t.Fatal(err)
	}
}

func TestIsPublic(t *testing.T) {
	for _, text := range []string{"8.8.8.8", "1.1.1.1", "172.32.0.1", "100.128.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if !IsPublic(netip.MustParseAddr(text)) {
			t.Errorf("%s is refused", text)
		}
	}
	for _, text := range []string{
		"127.0.0.1", "127.8.8.8", "0.0.0.0", "0.0.0.1", "10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "100.100.100.200", "168.63.129.16", "192.0.0.192", "198.18.0.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "::7f00:1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:100.64.0.1", "fe80::1", "fe80::1%eth0", "fc00::1", "fd00:ec2::254", "fec0::1", "ff02::1",
		"64:ff9b::7f00:1", "64:ff9b:1::1", "2002:7f00:1::", "2001:0:1::1", "2001:db8::1",
	} {
		if IsPublic(netip.MustParseAddr(text)) {
			t.Errorf("%s counts as public", text)
		}
	}
}

func TestConfigure(t *testing.T) {
	configure(t, "10.1.0.0/16", " 192.168.1.5 ", "fd00::/8", "Mem0.Internal", "*.svc.cluster.local")
	p := current.Load()
	for ip, allowed := range map[string]bool{"10.1.2.3": true, "::ffff:10.1.2.3": true, "10.2.0.1": false, "192.168.1.5": true, "192.168.1.6": false, "fd12::1": true, "127.0.0.1": false} {
		if err := p.checkIP(netip.MustParseAddr(ip)); (err == nil) != allowed {
			t.Errorf("checkIP(%s) = %v, want allowed: %v", ip, err, allowed)
		}
	}
	for host, allowed := range map[string]bool{
		"mem0.internal": true, "MEM0.internal.": true, "x.mem0.internal": false, "evil-mem0.internal": false,
		"a.svc.cluster.local": true, "a.b.svc.cluster.local": true, "svc.cluster.local": false, "xsvc.cluster.local": false,
	} {
		if p.allowsName(host) != allowed {
			t.Errorf("allowsName(%s) = %v", host, !allowed)
		}
	}
	for _, wrong := range []string{"", "*", "*.", "http://mem0.internal", "mem0.internal:8000", "10.1.0.0/99", "a.*.b"} {
		if err := Configure([]string{wrong}); err == nil {
			t.Errorf("%q was accepted", wrong)
		}
	}
	if current.Load() != p {
		t.Error("a refused configuration took effect")
	}
}

// here is a server on this machine that counts its requests.
func here(t *testing.T, h http.HandlerFunc) (port string, requests func() int) {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		if h != nil {
			h(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return u.Port(), func() int { return n }
}

func get(rawURL string) (string, error) {
	resp, err := Client(5 * time.Second).Get(rawURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return string(body), err
}

func TestClientReachesOnlyWhatIsAllowed(t *testing.T) {
	port, requests := here(t, nil)
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]", "[::ffff:127.0.0.1]", "0.0.0.0", "[::]"} {
		if _, err := get("http://" + host + ":" + port); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("GET %s: %v, want ErrNotAllowed", host, err)
		}
	}
	if n := requests(); n > 0 {
		t.Fatalf("%d requests got through", n)
	}
	for allow, host := range map[string]string{"127.0.0.1": "127.0.0.1", "127.0.0.0/8": "127.0.0.1", "localhost": "localhost"} {
		configure(t, allow)
		if _, err := get("http://" + host + ":" + port); err != nil {
			t.Errorf("GET %s with %s allowed: %v", host, allow, err)
		}
	}
	if n := requests(); n != 3 {
		t.Errorf("%d requests got through, want 3", n)
	}
}

func TestARedirectIsCheckedToo(t *testing.T) {
	inner, requests := here(t, nil)
	outer, _ := here(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:"+inner, http.StatusTemporaryRedirect)
	})
	configure(t, "localhost")
	if _, err := get("http://localhost:" + outer); !errors.Is(err, ErrNotAllowed) || requests() > 0 {
		t.Errorf("GET: %v, and %d requests got through", err, requests())
	}
}

func TestBehindAProxy(t *testing.T) {
	port, requests := here(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "for "+r.Host) })
	fromEnvironment = func(r *http.Request) (*url.URL, error) {
		return url.Parse("http://127.0.0.1:" + port)
	}
	resolve := lookup
	lookup = func(ctx context.Context, network, host string) ([]netip.Addr, error) {
		if host == "known-to-the-proxy.example" {
			return nil, errors.New("no such host")
		}
		return resolve(ctx, network, host)
	}
	t.Cleanup(func() {
		fromEnvironment, lookup = http.ProxyFromEnvironment, resolve
		proxies.Clear()
	})
	for _, host := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "localhost"} {
		if _, err := get("http://" + host); !errors.Is(err, ErrNotAllowed) {
			t.Errorf("GET %s: %v, want ErrNotAllowed", host, err)
		}
	}
	if n := requests(); n > 0 {
		t.Fatalf("the proxy got %d requests", n)
	}
	for _, host := range []string{"8.8.8.8", "known-to-the-proxy.example"} {
		if body, err := get("http://" + host); err != nil || body != "for "+host {
			t.Errorf("GET %s through the proxy = %q, %v", host, body, err)
		}
	}
	configure(t, "10.0.0.1")
	if body, err := get("http://10.0.0.1"); err != nil || body != "for 10.0.0.1" {
		t.Errorf("GET of an allowed address through the proxy = %q, %v", body, err)
	}
}
