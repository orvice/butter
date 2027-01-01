package netguard

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAddressOf(t *testing.T) {
	for raw, want := range map[string]string{
		"https://mcp.example.com/mcp?key=k#f":       "https://mcp.example.com",
		"HTTPS://MCP.Example.com:443":               "https://mcp.example.com",
		" http://mcp.example.com:80/ ":              "http://mcp.example.com",
		"http://mcp.example.com:443":                "http://mcp.example.com:443",
		"https://user:pass@mcp.example.com:8443/x":  "https://mcp.example.com:8443",
		"https://mcp.example.com@evil.example/mcp":  "https://evil.example",
		"http://[2001:DB8::1]:80/mcp":               "http://[2001:db8::1]",
		"http://[2001:db8::1]:8080/mcp":             "http://[2001:db8::1]:8080",
		"https://bücher.example/mcp":                "https://bücher.example",
		"":                                          "",
		"mcp.example.com/mcp":                       "",
		"https:mcp.example.com":                     "",
		"ftp://mcp.example.com":                     "",
		"https://":                                  "",
		"https://mcp.example.com\\@evil.example/":   "",
		"https://mcp.example.com/%zz":               "",
		"//mcp.example.com/mcp":                     "",
		"javascript://mcp.example.com/%0aalert(1)/": "",
	} {
		if got := AddressOf(raw).String(); got != want {
			t.Errorf("AddressOf(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestCovers(t *testing.T) {
	for _, tc := range []struct {
		from, to string
		want     bool
	}{
		{"https://a.example/mcp", "https://a.example/other?x=1", true},
		{"https://a.example", "https://A.example:443", true},
		{"http://a.example:8080", "http://a.example:8080", true},
		{"http://a.example", "https://a.example", true}, // what a server does that no longer wants plain text
		{"http://a.example:8080", "https://a.example:8080", true},
		{"https://a.example", "http://a.example", false},
		{"https://a.example:8443", "http://a.example:8443", false},
		{"http://a.example", "https://a.example:8443", false},
		{"http://a.example:8080", "https://a.example", false},
		{"https://a.example", "https://a.example:8443", false},
		{"https://a.example", "https://b.example", false},
		{"https://a.example", "https://www.a.example", false},
		{"https://a.example", "https://a.example.evil.example", false},
		{"https://a.example", "https://a.example.", false},
		// U+212A, the Kelvin sign, is a k to Unicode's case folding.
		{"https://bank.example", "https://ban\u212a.example", false},
		{"https://a.example", "", false},
		{"", "https://a.example", false},
		{"", "", false},
	} {
		if got := AddressOf(tc.from).Covers(AddressOf(tc.to)); got != tc.want {
			t.Errorf("%q covers %q: %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

type closer struct {
	io.Reader
	closed bool
}

func (c *closer) Close() error { c.closed = true; return nil }

func TestOnly(t *testing.T) {
	var got []string
	record := func(name string) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			got = append(got, name+r.URL.Path)
			if to := r.URL.Query().Get("to"); to != "" {
				http.Redirect(w, r, to, http.StatusTemporaryRedirect)
			}
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	home, away := record("home"), record("away")
	client := &http.Client{Transport: Only(AddressOf(home), http.DefaultTransport)}
	for _, tc := range []struct{ url, want string }{
		{home + "/a", "home/a"},
		{home + "/a?to=/b", "home/a home/b"},
		{home + "/a?to=" + away + "/b", "home/a"},
		{away + "/a", ""},
	} {
		got = nil
		resp, err := client.Post(tc.url, "text/plain", strings.NewReader("secret"))
		if err == nil {
			resp.Body.Close()
		}
		if sent := strings.Join(got, " "); sent != tc.want {
			t.Errorf("POST %s: sent %q, want %q", tc.url, sent, tc.want)
		}
		if left := strings.Contains(tc.url, away); errors.Is(err, ErrElsewhere) != left || !left && err != nil {
			t.Errorf("POST %s: %v", tc.url, err)
		}
		if err != nil && (!strings.Contains(err.Error(), home+" leads to "+away)) {
			t.Errorf("the error does not say where it leads: %v", err)
		}
	}
	// A transport closes the body of a request that it does not send, too.
	body := &closer{Reader: strings.NewReader("secret")}
	req, _ := http.NewRequest(http.MethodPost, away, body)
	if _, err := client.Transport.RoundTrip(req); err == nil || !body.closed {
		t.Errorf("RoundTrip: %v, and the body is closed: %v", err, body.closed)
	}
	// An unusable address is not everybody's.
	if _, err := (&http.Client{Transport: Only(AddressOf("nonsense"), http.DefaultTransport)}).Get(home); !errors.Is(err, ErrElsewhere) {
		t.Errorf("GET without an address: %v", err)
	}
}
