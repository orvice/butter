package mcpgateway

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"time"

	"butterfly.orx.me/core/log"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Why a call was cut short.
var (
	errStopping = errors.New("butter is stopping")
	errIdle     = errors.New("no data for too long")
	errTimeout  = errors.New("the time of the server is up")
)

// What a server sent that is not passed on.
var (
	errTooLarge  = errors.New("the answer is too large")
	errMalformed = errors.New("the answer is not understood")
)

const (
	maxResumes     = 5 // in a row that bring nothing new
	maxResumeDelay = 30 * time.Second
)

// upstream is the exchange with the server.
type upstream struct {
	*call
	ctx    context.Context
	client *http.Client
	alive  *time.Timer // ends ctx unless data arrives
	// patience is how long the server may be silent.
	patience time.Duration
}

// forward sends the message to the server and its answer to the client.
func (c *call) forward() {
	ctx, cancel := context.WithCancelCause(c.r.Context())
	defer cancel(nil)
	defer context.AfterFunc(c.stop, func() { cancel(errStopping) })()
	idle := c.idle
	if limit := time.Duration(c.server.GetTimeoutSeconds()) * time.Second; limit > 0 {
		// The time for a whole call, as for Butter's own agents. Within it, a tool
		// may be silent for as long as it likes.
		var done context.CancelFunc
		ctx, done = context.WithTimeoutCause(ctx, limit, errTimeout)
		defer done()
		idle = max(idle, limit)
	}
	alive := time.AfterFunc(idle, func() { cancel(errIdle) })
	defer alive.Stop()

	client, err := c.Client(ctx, c.server)
	if err != nil {
		c.failed(ctx, err)
		return
	}
	u := &upstream{call: c, ctx: ctx, client: client, alive: alive, patience: idle}
	resp, err := u.send(http.MethodPost, c.msg.body, c.requestHeaders())
	if err != nil {
		c.failed(ctx, err)
		return
	}
	defer resp.Body.Close()
	u.answer(resp)
}

func (u *upstream) send(method string, body []byte, headers http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(u.ctx, method, u.server.GetUrl(), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header = headers
	resp, err := u.client.Do(req)
	if err == nil {
		u.alive.Reset(u.patience)
	}
	return resp, err
}

// failed answers for a request that got no answer. What err says can hold the
// server's URL, which can hold a key, so it goes nowhere.
func (c *call) failed(ctx context.Context, err error) {
	code, text := c.reason(ctx, err)
	log.FromContext(ctx).Warn("mcp gateway request failed", "workspace_id", c.workspaceID, "server_id", c.serverID, "reason", code)
	c.fail(code, text)
	c.interrupted(ctx)
}

func (c *call) reason(ctx context.Context, err error) (code, text string) {
	cause := context.Cause(ctx)
	switch {
	case errors.Is(cause, errStopping):
		return "interrupted", "Butter is restarting. Try again in a moment"
	case errors.Is(cause, errTimeout), errors.Is(cause, errIdle):
		return "timeout", "The MCP server did not answer in time"
	case err != nil && c.NeedsAuthorization != nil && c.NeedsAuthorization(err):
		return "needs_authorization", "The MCP server has to be authorized again in the Butter dashboard"
	case errors.Is(err, errTooLarge):
		return "too_large", "The answer of the MCP server is too large"
	case errors.Is(err, errMalformed):
		return "malformed_answer", "The MCP server gave an answer that is not understood"
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return "no_response", "The MCP server ended the connection without an answer"
	default:
		return "unreachable", "The MCP server cannot be reached"
	}
}

// interrupted corrects the result of a call that the client or a shutdown ended.
func (c *call) interrupted(ctx context.Context) {
	if c.r.Context().Err() != nil || errors.Is(context.Cause(ctx), errStopping) {
		c.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_INTERRUPTED, "interrupted")
	}
}

// answer passes on what the server said, as far as it is for the client.
func (u *upstream) answer(resp *http.Response) {
	if session := resp.Header.Get(headerSession); session != "" {
		u.w.Header().Set(headerSession, session)
	}
	switch status := resp.StatusCode; {
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		u.fail("needs_authorization", "The MCP server refuses its credentials. They have to be renewed in the Butter dashboard")
	case status >= 300 && status < 400:
		// Where it leads can hold a key.
		u.fail("redirect", "The MCP server redirects to another address")
	case status == http.StatusBadRequest || status == http.StatusNotFound:
		u.clientError(resp)
	case status < 200 || status >= 300:
		u.fail(fmt.Sprintf("http_%d", status), fmt.Sprintf("The MCP server answered with HTTP status %d", status))
	case u.msg.id == nil || u.msg.method == "":
		u.w.WriteHeader(http.StatusAccepted)
	default:
		u.response(resp)
	}
}

// clientError passes on the two errors that clients act on: 400 by which they tell
// the versions of the protocol apart, and 404 for a session that has ended.
func (u *upstream) clientError(resp *http.Response) {
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxError+1))
	if body, ok := serverError(raw, u.msg.id, u.server.GetUrl()); ok && len(raw) <= maxError {
		u.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_TOOL_ERROR, fmt.Sprintf("http_%d", resp.StatusCode))
		u.reply(resp.StatusCode, body)
		return
	}
	u.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE, fmt.Sprintf("http_%d", resp.StatusCode))
	http.Error(u.w, fmt.Sprintf("The MCP server answered with HTTP status %d", resp.StatusCode), resp.StatusCode)
}

func (c *call) succeed(result outcome) {
	switch result {
	case outcomeSuccess:
		c.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_SUCCESS, "")
	case outcomeToolError:
		c.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_TOOL_ERROR, "tool_error")
	case outcomeNeedsInput:
		c.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_INPUT_REQUIRED, "")
	}
}

func (u *upstream) filter(raw []byte) ([]byte, outcome, error) {
	return filterMessage(u.msg.method, raw, u.allowed())
}

func (u *upstream) response(resp *http.Response) {
	switch kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); {
	case kind == "text/event-stream":
		u.stream(resp)
	case kind != "application/json":
		u.fail("malformed_answer", "The MCP server gave an answer that is not understood")
	case u.msg.method == methodCall:
		u.copyResult(resp)
	default:
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxParsed+1))
		if err == nil && len(raw) > maxParsed {
			err = errTooLarge
		}
		if err != nil {
			u.failed(u.ctx, err)
			return
		}
		body, result, err := u.filter(raw)
		if err != nil || result == outcomeNone {
			u.failed(u.ctx, errMalformed)
			return
		}
		u.succeed(result)
		u.reply(http.StatusOK, body)
	}
}

// copyResult passes the result of a call on while it arrives.
func (u *upstream) copyResult(resp *http.Response) {
	var scan scanner
	buf := make([]byte, 32<<10)
	begun := false
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			u.alive.Reset(u.patience)
			if !begun {
				begun = true
				u.w.Header().Set("Content-Type", "application/json")
				u.w.WriteHeader(http.StatusOK)
			}
			scan.write(buf[:n])
			if _, werr := u.w.Write(buf[:n]); werr != nil {
				u.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_INTERRUPTED, "interrupted")
				return
			}
			_ = http.NewResponseController(u.w).Flush()
		}
		if err == nil {
			continue
		}
		if result := scan.outcome(); errors.Is(err, io.EOF) && result != outcomeNone {
			u.succeed(result)
			return
		}
		if !begun {
			u.failed(u.ctx, err)
			return
		}
		// Too late for another answer. What the client has is not whole JSON.
		code, _ := u.reason(u.ctx, err)
		u.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE, code)
		u.interrupted(u.ctx)
		return
	}
}

type chunk struct {
	data []byte
	err  error
}

// read sends what arrives on the body to a channel, which it closes after an error.
func (u *upstream) read(body io.Reader) <-chan chunk {
	out := make(chan chunk)
	go func() {
		defer close(out)
		for {
			buf := make([]byte, 16<<10)
			n, err := body.Read(buf)
			select {
			case out <- chunk{buf[:n], err}:
			case <-u.ctx.Done():
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return out
}

// stream passes a stream of events on up to the answer. The older protocols let a
// server drop the connection and have the client fetch the rest with the ID of the
// last event. The gateway does that itself, so the client keeps its one stream and
// the call its one record.
func (u *upstream) stream(resp *http.Response) {
	h := u.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("X-Accel-Buffering", "no")
	u.w.WriteHeader(http.StatusOK)
	flush := http.NewResponseController(u.w).Flush
	_ = flush()

	var done *outcome
	parser := &eventParser{}
	if u.msg.method == methodCall {
		sink := &callSink{out: u.w}
		parser.sink, done = sink, &sink.done
	} else {
		sink := &filterSink{out: u.w, filter: u.filter}
		parser.sink, done = sink, &sink.done
	}
	beat := time.NewTicker(u.heartbeat)
	defer beat.Stop()

	// While the server has nothing to say, a comment keeps proxies from closing
	// the connection.
	comment := func() error {
		if !parser.atLineStart() {
			return nil
		}
		if _, err := io.WriteString(u.w, ":\n"); err != nil {
			return err
		}
		return flush()
	}
	body, tries, events := resp.Body, 0, 0
	for {
		err := u.pump(body, parser, done, beat.C, comment, flush)
		_ = body.Close()
		if *done != outcomeNone {
			u.succeed(*done)
			return
		}
		cut := parser.drop()
		var writing *writeError
		if u.ctx.Err() != nil || errors.Is(err, errTooLarge) || errors.Is(err, errMalformed) || errors.As(err, &writing) || cut && u.msg.method == methodCall {
			u.broken(err, cut && u.msg.method == methodCall)
			return
		}
		if parser.events > events {
			events, tries = parser.events, 0
		}
		if tries++; tries > maxResumes || parser.lastID == "" || u.modern {
			u.broken(io.ErrUnexpectedEOF, false)
			return
		}
		if body, err = u.resume(parser, beat.C, comment); err != nil {
			u.broken(err, false)
			return
		}
	}
}

// writeError is an error of the connection to the client.
type writeError struct{ error }

// pump passes on what arrives until the answer, an error or the end.
func (u *upstream) pump(body io.Reader, parser *eventParser, done *outcome, beat <-chan time.Time, comment, flush func() error) error {
	chunks := u.read(body)
	for {
		select {
		case <-u.ctx.Done():
			return context.Cause(u.ctx)
		case <-beat:
			if err := comment(); err != nil {
				return &writeError{err}
			}
		case next, ok := <-chunks:
			if !ok {
				return io.ErrUnexpectedEOF
			}
			if len(next.data) > 0 {
				u.alive.Reset(u.patience)
				if err := parser.write(next.data); errors.Is(err, errTooLarge) || errors.Is(err, errMalformed) {
					return err
				} else if err != nil {
					return &writeError{err}
				}
				if err := flush(); err != nil {
					return &writeError{err}
				}
			}
			if *done != outcomeNone {
				return nil
			}
			if next.err != nil {
				return next.err
			}
		}
	}
}

// resume waits as long as the server asked for and opens the rest of the stream.
func (u *upstream) resume(parser *eventParser, beat <-chan time.Time, comment func() error) (io.ReadCloser, error) {
	delay := u.resumeDelay
	if parser.retry > 0 {
		delay = min(parser.retry, maxResumeDelay)
	}
	wait := time.NewTimer(delay)
	defer wait.Stop()
	for waiting := true; waiting; {
		select {
		case <-u.ctx.Done():
			return nil, context.Cause(u.ctx)
		case <-beat:
			if err := comment(); err != nil {
				return nil, err
			}
		case <-wait.C:
			waiting = false
		}
	}
	headers := u.requestHeaders()
	headers.Del("Content-Type")
	headers.Set("Accept", "text/event-stream")
	headers.Set(headerLastEvent, parser.lastID)
	if session := u.w.Header().Get(headerSession); session != "" {
		headers.Set(headerSession, session)
	}
	resp, err := u.send(http.MethodGet, nil, headers)
	if err != nil {
		return nil, err
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || kind != "text/event-stream" {
		_ = resp.Body.Close()
		return nil, io.ErrUnexpectedEOF
	}
	return resp.Body, nil
}

// broken ends a stream that brought no answer. Unless the client already has a part
// of an event, it is told why.
func (u *upstream) broken(err error, cut bool) {
	code, text := u.reason(u.ctx, err)
	u.end(agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_UPSTREAM_FAILURE, code)
	u.interrupted(u.ctx)
	if cut {
		return
	}
	_, _ = fmt.Fprintf(u.w, "data: %s\n\n", errorBody(u.msg.id, codeInternal, text))
	_ = http.NewResponseController(u.w).Flush()
}

// endSession ends a session of the older protocols.
func (c *call) endSession() {
	if c.r.Header.Get(headerSession) == "" {
		http.Error(c.w, "There is no session to end", http.StatusMethodNotAllowed)
		return
	}
	server, err := c.Servers.GetMCPServer(c.r.Context(), c.workspaceID, c.serverID)
	if err != nil || c.grant() == nil || server.GetTransport() != agentsv1.MCPServerTransport_MCP_SERVER_TRANSPORT_STREAMABLE_HTTP {
		http.Error(c.w, "There is no such MCP server for this key", http.StatusNotFound)
		return
	}
	c.server = server
	ctx, cancel := context.WithTimeout(c.r.Context(), 30*time.Second)
	defer cancel()
	client, err := c.Client(ctx, server)
	if err != nil {
		http.Error(c.w, "The MCP server cannot be reached", http.StatusBadGateway)
		return
	}
	u := &upstream{call: c, ctx: ctx, client: client, alive: time.NewTimer(time.Hour), patience: time.Hour}
	defer u.alive.Stop()
	headers := c.requestHeaders()
	headers.Del("Content-Type")
	resp, err := u.send(http.MethodDelete, nil, headers)
	if err != nil {
		http.Error(c.w, "The MCP server cannot be reached", http.StatusBadGateway)
		return
	}
	_ = resp.Body.Close()
	// Only the status: an error page may repeat the server's URL.
	switch status := resp.StatusCode; {
	case status >= 200 && status < 300:
		c.w.WriteHeader(http.StatusNoContent)
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		c.w.WriteHeader(status)
	default:
		c.w.WriteHeader(http.StatusBadGateway)
	}
}
