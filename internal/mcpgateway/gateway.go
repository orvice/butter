// Package mcpgateway lets MCP clients use the MCP servers of a workspace with a
// key of their own (BUTTER-38). It passes each request on with the credentials of
// the server, lets through only what the key may use, and records what was called.
//
// It keeps no state between requests, so those of one session may reach different
// Pods. Keys and servers are read from the database for every request: a change
// holds from the next one on.
package mcpgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"butterfly.orx.me/core/log"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/redact"
	configrepo "go.orx.me/apps/butter/internal/repo/config"
	repo "go.orx.me/apps/butter/internal/repo/mcpgateway"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// KeyPrefix begins every gateway key, and no other credential of Butter.
const KeyPrefix = "mgw_"

// KeyHeader is the header for the key. Authorization: Bearer works too.
const KeyHeader = "X-Mcp-Key"

// loopHeader marks the requests of the gateway. A server whose address is the
// gateway itself would otherwise have it call itself without end.
const loopHeader = "Butter-Mcp-Gateway"

const (
	// DefaultRetentionDays is how long calls are kept unless the server says so.
	DefaultRetentionDays = 30
	maxRetentionDays     = 365

	maxRequest   = 4 << 20
	maxParsed    = 8 << 20 // of an answer, or one event of it, that is filtered
	maxError     = 64 << 10
	maxArguments = 4096 // of the redacted arguments in a record

	recordTimeout = 10 * time.Second
	touchTimeout  = 2 * time.Second
	// stopGrace is how long calls that were cut short at shutdown get to say so.
	stopGrace = 3 * time.Second
)

// Servers finds the MCP servers of a workspace.
type Servers interface {
	GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error)
}

// Keys are the gateway keys.
type Keys interface {
	LookupKey(ctx context.Context, secretHash string, now time.Time) (*agentsv1.MCPGatewayKey, error)
	TouchKey(ctx context.Context, id string, now time.Time) error
}

// Calls takes the records of calls.
type Calls interface {
	RecordCall(ctx context.Context, call *agentsv1.MCPGatewayCall) error
}

// Backend is what the gateway works with.
type Backend struct {
	Keys    Keys
	Servers Servers
	Calls   Calls
	// Client returns a client that adds the credentials of the server, and sends
	// them to its address only.
	Client func(ctx context.Context, server *agentsv1.MCPServer) (*http.Client, error)
	// NeedsAuthorization reports whether a request failed because somebody has to
	// authorize the server again.
	NeedsAuthorization func(err error) bool
}

// Gateway serves the requests of MCP clients.
type Gateway struct {
	// Times that tests shorten.
	idle, heartbeat, resumeDelay, patience time.Duration

	mu      sync.Mutex
	backend *Backend
	closing bool
	serving sync.WaitGroup // requests, and the records they leave

	stop     context.Context // ends at shutdown, for calls still under way
	stopCall context.CancelCauseFunc
}

// New returns a Gateway that answers 503 until SetBackend.
func New() *Gateway {
	g := &Gateway{idle: 5 * time.Minute, heartbeat: 15 * time.Second, resumeDelay: time.Second, patience: 30 * time.Second}
	g.stop, g.stopCall = context.WithCancelCause(context.Background())
	return g
}

func (g *Gateway) SetBackend(b Backend) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.backend = &b
}

// enter counts a request in, unless the process is about to end.
func (g *Gateway) enter() (*Backend, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closing || g.backend == nil {
		return nil, false
	}
	g.serving.Add(1)
	return g.backend, true
}

// Shutdown refuses new requests and waits for those under way and their records.
// When ctx ends first, it cuts the calls short, which are then recorded as
// interrupted, and waits a moment longer. The storage must still be open.
//
// It does not rely on the HTTP servers: a record is written after the answer, and
// one of them also holds the connections of daemons, which never end.
func (g *Gateway) Shutdown(ctx context.Context) error {
	g.mu.Lock()
	g.closing = true
	g.mu.Unlock()
	done := make(chan struct{})
	go func() {
		g.serving.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
	}
	g.stopCall(errStopping)
	select {
	case <-done:
		return nil
	case <-time.After(stopGrace):
		return errors.New("mcp gateway: calls are still under way")
	}
}

// call is one request on its way through the gateway.
type call struct {
	*Gateway
	*Backend
	w           *connection
	r           *http.Request
	workspaceID string
	serverID    string

	key    *agentsv1.MCPGatewayKey
	server *agentsv1.MCPServer
	msg    message
	modern bool // of the protocol without sessions

	started time.Time
	result  agentsv1.MCPGatewayCallResult
	code    string
}

// Serve answers a request for a server of a workspace.
func (g *Gateway) Serve(w http.ResponseWriter, r *http.Request, workspaceID, serverID string) {
	// Nothing but the lookup may see the secret: not the server, and not a log
	// that takes the request as it is.
	secret, given := takeSecret(r.Header)
	w.Header().Set("Cache-Control", "no-store")
	if len(r.Header.Values(loopHeader)) > 0 {
		http.Error(w, "The MCP gateway does not call itself", http.StatusLoopDetected)
		return
	}
	backend, ok := g.enter()
	if !ok {
		http.Error(w, "The MCP gateway is not available right now", http.StatusServiceUnavailable)
		return
	}
	conn := newConnection(w, g.patience)
	defer conn.release()
	defer context.AfterFunc(g.stop, conn.hurryUp)()
	w = conn
	c := &call{Gateway: g, Backend: backend, w: conn, r: r, workspaceID: workspaceID, serverID: serverID, started: time.Now()}
	defer c.finish()

	if !given || !strings.HasPrefix(secret, KeyPrefix) {
		unauthorized(w)
		return
	}
	key, err := backend.Keys.LookupKey(r.Context(), hash(secret), c.started)
	if err != nil && !errors.Is(err, repo.ErrNotFound) {
		log.FromContext(r.Context()).Error("mcp gateway key lookup failed", "err", err)
		http.Error(w, "The key cannot be checked right now", http.StatusServiceUnavailable)
		return
	}
	// A key of another workspace is answered like one that does not exist.
	if err != nil || key.GetWorkspaceId() != workspaceID {
		log.FromContext(r.Context()).Warn("mcp gateway key refused", "workspace_id", workspaceID)
		unauthorized(w)
		return
	}
	c.key = key
	go touch(backend.Keys, key.GetId(), c.started)

	switch r.Method {
	case http.MethodPost:
		c.post()
	case http.MethodDelete:
		c.endSession()
	default:
		// A GET would open a stream for what the server has to say on its own.
		// Clients do without one.
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

// takeSecret removes every credential from the headers and returns the key. Where
// X-MCP-Key is given, only it counts.
func takeSecret(h http.Header) (string, bool) {
	own, bearer := h.Values(KeyHeader), h.Values("Authorization")
	for _, name := range []string{KeyHeader, "Authorization", "Proxy-Authorization", "Cookie"} {
		h.Del(name)
	}
	if len(own) > 0 {
		return strings.TrimSpace(own[0]), len(own) == 1
	}
	if len(bearer) != 1 {
		return "", false
	}
	scheme, secret, ok := strings.Cut(bearer[0], " ")
	return strings.TrimSpace(secret), ok && strings.EqualFold(scheme, "Bearer")
}

func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func touch(keys Keys, id string, now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), touchTimeout)
	defer cancel()
	_ = keys.TouchKey(ctx, id, now)
}

// unauthorized does not say why, nor does it name a way to sign in: clients would
// follow one that is not there.
func unauthorized(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	_, _ = io.WriteString(w, `{"error":"invalid MCP gateway key"}`)
}

func (c *call) end(result agentsv1.MCPGatewayCallResult, code string) {
	c.result, c.code = result, code
}

func (c *call) denied(code string) {
	c.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_DENIED, code)
}

func (c *call) post() {
	var body []byte
	var err error
	c.w.read(func() { body, err = io.ReadAll(http.MaxBytesReader(c.w.ResponseWriter, c.r.Body, maxRequest)) })
	if err != nil {
		if tooLarge := (*http.MaxBytesError)(nil); errors.As(err, &tooLarge) {
			c.reply(http.StatusRequestEntityTooLarge, errorBody(nil, codeInvalidRequest, "The request is larger than 4 MiB"))
			return
		}
		c.reply(http.StatusBadRequest, errorBody(nil, codeParse, "The body could not be read"))
		return
	}
	msg, rejected := parseMessage(body)
	c.msg = msg
	c.modern = max(c.r.Header.Get(headerVersion), msg.version) >= statelessVersion
	if rejected == nil {
		rejected = msg.checkHeaders(c.r.Header)
	}
	if rejected != nil {
		c.denied("invalid_request")
		c.reply(http.StatusBadRequest, errorBody(msg.id, rejected.code, rejected.message))
		return
	}

	// A server that the key may not use is answered like one that does not exist.
	if c.grant() == nil {
		c.unknownServer()
		return
	}
	server, err := c.Servers.GetMCPServer(c.r.Context(), c.workspaceID, c.serverID)
	if err != nil && !errors.Is(err, configrepo.ErrNotFound) {
		log.FromContext(c.r.Context()).Error("mcp gateway server lookup failed", "workspace_id", c.workspaceID, "server_id", c.serverID, "err", err)
		c.fail("internal", "The MCP server cannot be looked up right now")
		return
	}
	if err != nil {
		c.unknownServer()
		return
	}
	c.server = server
	if server.GetTransport() != agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP {
		c.fail("unsupported_transport", "The gateway serves only MCP servers with the streamable HTTP transport")
		return
	}
	if !c.msg.permitted() {
		c.denied("method_not_allowed")
		c.refuse(codeMethodNotFound, http.StatusNotFound, "Method not found")
		return
	}
	if msg.method == methodCall && !c.allows(msg.tool) {
		c.denied("tool_not_allowed")
		c.refuse(codeInvalidParams, http.StatusBadRequest, "Unknown tool: "+msg.tool)
		return
	}
	c.forward()
}

func (c *call) unknownServer() {
	c.denied("unknown_server")
	c.reply(http.StatusNotFound, errorBody(c.msg.id, codeInvalidRequest, "There is no such MCP server for this key"))
}

// permitted reports whether the message is of a kind that is passed on. Calls need
// an ID and notifications must not have one, so that nothing runs unanswered.
func (m message) permitted() bool {
	switch {
	case m.method == "": // a response
		return true
	case m.id != nil:
		return requests[m.method]
	default:
		return notifications[m.method]
	}
}

// grant returns what the key may use of the server, or nil.
func (c *call) grant() *agentsv1.MCPGatewayGrant {
	for _, grant := range c.key.GetGrants() {
		if grant.GetServerId() == c.serverID && (grant.GetAllTools() || len(grant.GetTools()) > 0) {
			return grant
		}
	}
	return nil
}

// allows reports whether the key and the server's own filter both let a tool be
// used. An empty filter lets every tool, an empty grant none.
func (c *call) allows(tool string) bool { return c.allowed()(tool) }

// allowed is allows for many tools. Both lists can be long.
func (c *call) allowed() func(tool string) bool {
	grant := c.grant()
	if grant == nil {
		return func(string) bool { return false }
	}
	granted, filter := set(grant.GetTools()), set(c.server.GetToolFilter())
	return func(tool string) bool {
		return (grant.GetAllTools() || granted[tool]) && (len(filter) == 0 || filter[tool])
	}
}

func set(names []string) map[string]bool {
	out := make(map[string]bool, len(names))
	for _, name := range names {
		out[name] = true
	}
	return out
}

// refuse answers in the server's place. The new protocol wants an HTTP error too,
// where for the older ones a 404 means that the session has ended.
func (c *call) refuse(code, status int, text string) {
	if !c.modern {
		status = http.StatusOK
	}
	if c.msg.id == nil {
		c.reply(http.StatusBadRequest, errorBody(nil, code, text))
		return
	}
	c.reply(status, errorBody(c.msg.id, code, text))
}

// fail answers for a server that did not. The HTTP status is no error, and above
// all not 401 or 403: clients would end the session, or try to sign in to the
// server themselves.
func (c *call) fail(code, text string) {
	c.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE, code)
	if c.msg.id == nil || c.msg.method == "" {
		// Nobody waits for a JSON-RPC answer to a notification or a response.
		http.Error(c.w, text, http.StatusBadGateway)
		return
	}
	c.reply(http.StatusOK, errorBody(c.msg.id, codeInternal, text))
}

func (c *call) reply(status int, body []byte) {
	c.w.Header().Set("Content-Type", "application/json")
	c.w.WriteHeader(status)
	_, _ = c.w.Write(body)
}

// recorded reports whether the message leaves a record. One that was refused before
// its method was known does not, nor does the use of a key that is not valid.
func (c *call) recorded() bool {
	return c.key != nil && (c.msg.method == methodCall || c.msg.method == methodList)
}

// finish counts the request out. The record is written beside it: the client has
// its whole answer only when the handler returns, and must not wait for the
// database.
func (c *call) finish() {
	defer c.serving.Done()
	if !c.recorded() {
		return
	}
	took, logger := time.Since(c.started), log.FromContext(c.r.Context())
	c.serving.Add(1)
	go func() {
		defer c.serving.Done()
		ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
		defer cancel()
		record := c.record(ctx, took)
		if err := c.Calls.RecordCall(ctx, record); err != nil {
			logger.Warn("mcp gateway call is not on record", "workspace_id", record.GetWorkspaceId(), "server_id", record.GetServerId(), "key_id", record.GetKeyId(), "err", err)
		}
	}()
}

// record must not touch the request or the response any more.
func (c *call) record(ctx context.Context, took time.Duration) *agentsv1.MCPGatewayCall {
	if c.server == nil {
		// Refused before the server was asked for. If it exists, its retention holds
		// all the same.
		c.server, _ = c.Servers.GetMCPServer(ctx, c.workspaceID, c.serverID)
	}
	days := int(c.server.GetGatewayLogRetentionDays())
	if days <= 0 {
		days = DefaultRetentionDays
	}
	record := &agentsv1.MCPGatewayCall{
		Id:          uuid.NewString(),
		StartedAt:   timestamppb.New(c.started.UTC().Truncate(time.Millisecond)),
		DurationMs:  took.Milliseconds(),
		KeyId:       c.key.GetId(),
		KeyName:     c.key.GetName(),
		ServerId:    c.serverID,
		Method:      c.msg.method,
		Tool:        c.msg.tool,
		Result:      c.result,
		ErrorCode:   c.code,
		ExpiresAt:   timestamppb.New(c.started.UTC().AddDate(0, 0, min(days, maxRetentionDays))),
		WorkspaceId: c.workspaceID,
	}
	// Only the arguments: a second attempt of a call also brings along what the
	// server sent in answer to the first.
	if arguments := c.msg.arguments; arguments != nil {
		record.ArgumentsSize = int64(len(arguments))
		record.Arguments, record.ArgumentsTruncated = redact.JSON(arguments, maxArguments)
	}
	return record
}

// requestHeaders are the headers that go to the server, and nothing else of what
// the client sent.
func (c *call) requestHeaders() http.Header {
	h := http.Header{
		"Content-Type": {"application/json"},
		"Accept":       {"application/json, text/event-stream"},
		"User-Agent":   {"butter-mcp-gateway"},
		loopHeader:     {"1"},
	}
	for name, values := range c.r.Header {
		switch {
		case name == headerVersion, name == headerSession, name == headerMethod, name == headerName, strings.HasPrefix(name, headerParamPrefix):
			h[name] = values
		}
	}
	return h
}
