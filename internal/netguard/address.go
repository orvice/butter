package netguard

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// Address is who a URL leads to: its scheme, host and port. Credentials are
// entered for an address. The zero Address is nobody's.
type Address struct{ scheme, host, port string }

// AddressOf returns the address of an http or https URL, and the zero Address
// for anything else.
func AddressOf(raw string) Address {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return Address{}
	}
	return addressIn(u)
}

func addressIn(u *url.URL) Address {
	a := Address{scheme: u.Scheme, host: u.Hostname(), port: u.Port()}
	if a.port == "" {
		a.port = map[string]string{"http": "80", "https": "443"}[a.scheme]
	}
	if a.host == "" || a.scheme != "http" && a.scheme != "https" {
		return Address{}
	}
	// Other letters are left alone: two spellings that only Unicode takes for the
	// same need not be the same host to everyone on the way.
	if isASCII(a.host) {
		a.host = strings.ToLower(a.host)
	}
	return a
}

func isASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= 0x80 })
}

// String returns the address as a URL without a path, and "" for the zero
// Address.
func (a Address) String() string {
	if a == (Address{}) {
		return ""
	}
	host := a.host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if a.scheme == "http" && a.port != "80" || a.scheme == "https" && a.port != "443" {
		host += ":" + a.port
	}
	return a.scheme + "://" + host
}

// Covers reports whether credentials entered for a may be sent to b: to the same
// host and port, and from http also to https, but never back.
func (a Address) Covers(b Address) bool {
	switch {
	case a == Address{} || a.host != b.host:
		return false
	case a.scheme == b.scheme:
		return a.port == b.port
	default:
		return a.scheme == "http" && (a.port == b.port || a.port == "80" && b.port == "443")
	}
}

// ErrElsewhere is wrapped by the error of a request that Only refused.
var ErrElsewhere = errors.New("is another address, and requests do not follow there; enter it instead if it is the right one")

// Only returns a transport for requests with credentials for one address. It
// sends nothing anywhere else, wherever a redirect or an answer leads.
func Only(to Address, base http.RoundTripper) http.RoundTripper { return only{to, base} }

type only struct {
	to   Address
	base http.RoundTripper
}

func (t only) RoundTrip(req *http.Request) (*http.Response, error) {
	if at := addressIn(req.URL); !t.to.Covers(at) {
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, fmt.Errorf("%s leads to %s, which %w", t.to, at, ErrElsewhere)
	}
	return t.base.RoundTrip(req)
}
