// Package mcphttp is the way to an MCP server over HTTP. What was entered for the
// server, such as the keys in its URL and headers, and the token of its OAuth
// connection go to the server's address and nowhere else, and not into errors.
package mcphttp

import (
	"errors"
	"net/http"
	"regexp"

	"go.orx.me/apps/butter/internal/netguard"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Client returns a client for srv. transport makes the requests, and adds what
// the server wants to see.
func Client(srv *agentsv1.MCPServer, transport http.RoundTripper) *http.Client {
	address := netguard.AddressOf(srv.GetUrl())
	client := &http.Client{Transport: netguard.Only(address, transport)}
	if srv.GetTransport() == agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_SSE {
		return client
	}
	// Over streamable HTTP, a GET asks for a stream that a server need not offer,
	// and some lead it to their website. Given that answer, the MCP SDK goes on
	// without the stream; after an error it gives up the session.
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 { // as without a CheckRedirect
			return errors.New("stopped after 10 redirects")
		}
		if via[0].Method == http.MethodGet && !address.Covers(netguard.AddressOf(req.URL.String())) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	return client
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

// urls finds URLs in a text: in the first group what says where they lead, and in
// the second the rest.
var urls = regexp.MustCompile(`(?i)(https?://[^\s"'<>/?#\\]+)([^\s"'<>]*)`)

// HideURL returns err with the URLs in its text cut to their addresses, if they
// lead to srv: a path or a query can be a key. An address that srv led to, and
// where nothing was sent, is cut too, since srv can put its keys into it.
func HideURL(err error, srv *agentsv1.MCPServer) error {
	if err == nil {
		return nil
	}
	own, elsewhere := netguard.AddressOf(srv.GetUrl()), errors.Is(err, netguard.ErrElsewhere)
	text := urls.ReplaceAllStringFunc(err.Error(), func(found string) string {
		at := netguard.AddressOf(urls.FindStringSubmatch(found)[1])
		if at == (netguard.Address{}) || !elsewhere && !at.Covers(own) && !own.Covers(at) {
			return found
		}
		return at.String()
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
