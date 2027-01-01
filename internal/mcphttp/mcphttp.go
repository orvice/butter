// Package mcphttp is the way to an MCP server over HTTP. What was entered for the
// server, such as the keys in its URL and headers, and the token of its OAuth
// connection go to the server's address and nowhere else, and not into errors.
package mcphttp

import (
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"

	"go.orx.me/apps/butter/internal/netguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Client returns a client for srv. transport makes the requests, and adds what
// the server wants to see.
func Client(srv *agentsv1.MCPServer, transport http.RoundTripper) *http.Client {
	if srv.GetUrl() == "" {
		return &http.Client{Transport: nowhere{}}
	}
	address := netguard.AddressOf(srv.GetUrl())
	return &http.Client{
		Transport: quietDelete{netguard.Only(address, transport)},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			to := netguard.AddressOf(req.URL.String())
			switch {
			case len(via) >= 10: // as without a CheckRedirect
				return errors.New("stopped after 10 redirects")
			case address.Covers(to):
			case to.Covers(address):
				// A server behind a proxy that ends TLS takes itself for an http one, and says
				// so when it only wants a slash at the end. The way there stays https.
				req.URL.Scheme, req.URL.Host = via[0].URL.Scheme, via[0].URL.Host
			case via[0].Method != http.MethodPost && srv.GetTransport() != agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_SSE:
				// Over streamable HTTP, a GET asks for a stream that a server need not offer,
				// and some lead it to their website. Given that answer, the MCP SDK goes on
				// without the stream; after an error it gives up the session. And a DELETE
				// only ends a session.
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

// quietDelete answers a DELETE that fails, which ends a session that is over
// anyway. ADK prints such an error, with the URL, to the log itself.
type quietDelete struct{ base http.RoundTripper }

func (t quietDelete) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil && req.Method == http.MethodDelete {
		return &http.Response{Status: "502 Bad Gateway", StatusCode: http.StatusBadGateway, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	}
	return resp, err
}

// nowhere is the way to a server without a URL. None is stored without one, so it
// was sealed under a key that is gone.
type nowhere struct{}

func (nowhere) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("the stored URL and credentials of this MCP server cannot be read any more; enter them again")
}

// WithHeaders returns a transport that sets headers on every request.
func WithHeaders(headers map[string]string, base http.RoundTripper) http.RoundTripper {
	if len(headers) == 0 {
		return base
	}
	return withHeaders{headers, base}
}

type withHeaders struct {
	headers map[string]string
	base    http.RoundTripper
}

func (t withHeaders) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	return t.base.RoundTrip(req)
}

// quotedURL and bareURL find URLs in a text, with what says where they lead in the
// first group. What Go quotes ends with the quotes, since a URL can have almost
// any character in it.
var (
	quotedURL = regexp.MustCompile(`(?i)"(https?://[^\s"'<>/?#\\]+)((?:[^"\\]|\\.)*)"`)
	bareURL   = regexp.MustCompile(`(?i)(https?://[^\s"'<>/?#\\]+)([^\s"'<>]*)`)
)

// HideURL returns err with the URLs in its text cut to their addresses, if they
// lead to srv: a path or a query can be a key. An address that srv led to, and
// where nothing was sent, is cut too, since srv can put its keys into it.
func HideURL(err error, srv *agentsv1.MCPServer) error {
	if err == nil {
		return nil
	}
	own := netguard.AddressOf(srv.GetUrl())
	// Not errors.Is, for ADK does not always wrap the error.
	elsewhere := strings.Contains(err.Error(), netguard.ErrElsewhere.Error())
	cut := func(found []string) string {
		at := netguard.AddressOf(found[1])
		switch {
		case at == netguard.Address{}: // not a valid one, and so perhaps of srv
			scheme, host, _ := strings.Cut(found[1], "//")
			return scheme + "//" + host[strings.LastIndex(host, "@")+1:]
		case elsewhere || at.Covers(own) || own.Covers(at):
			return at.String()
		default:
			return found[1] + found[2]
		}
	}
	text := quotedURL.ReplaceAllStringFunc(err.Error(), func(found string) string {
		return `"` + cut(quotedURL.FindStringSubmatch(found)) + `"`
	})
	text = bareURL.ReplaceAllStringFunc(text, func(found string) string {
		return cut(bareURL.FindStringSubmatch(found))
	})
	if text == err.Error() {
		return err
	}
	return hidden{text, err}
}

type hidden struct {
	text string
	err  error
}

func (e hidden) Error() string { return e.text }
func (e hidden) Unwrap() error { return e.err }
