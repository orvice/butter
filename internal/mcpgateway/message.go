package mcpgateway

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
)

// JSON-RPC and MCP error codes.
const (
	codeParse          = -32700
	codeInvalidRequest = -32600
	codeMethodNotFound = -32601
	codeInvalidParams  = -32602
	codeInternal       = -32603
	codeHeaderMismatch = -32020
	// -32021 and -32022 are the other two by which a client tells a server of the
	// new protocol from an older one.
	codeMissingCapability  = -32021
	codeUnsupportedVersion = -32022
)

// statelessVersion is the first protocol version without initialize and sessions.
// Versions are dates, so they compare as strings.
const statelessVersion = "2026-07-28"

const (
	headerVersion     = "Mcp-Protocol-Version"
	headerSession     = "Mcp-Session-Id"
	headerMethod      = "Mcp-Method"
	headerName        = "Mcp-Name"
	headerParamPrefix = "Mcp-Param-"
	headerLastEvent   = "Last-Event-ID"
)

// member is a field of a JSON object.
type member struct {
	name  string
	value jsontext.Value
}

// object is a JSON object whose fields keep their order and their text, so that
// what is passed on differs only where it was changed.
type object []member

// parseObject takes a JSON object apart. Names that are repeated anywhere in it
// and text that is not valid UTF-8 are errors: parsers disagree on what they mean,
// and what is checked here must be what the server acts on.
func parseObject(raw []byte) (object, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	if kind := dec.PeekKind(); kind != '{' {
		if _, err := dec.ReadToken(); err != nil {
			return nil, err
		}
		return nil, errors.New("not a JSON object")
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	obj := object{}
	for dec.PeekKind() != '}' {
		name, err := dec.ReadToken()
		if err != nil {
			return nil, err
		}
		field := name.String()
		value, err := dec.ReadValue()
		if err != nil {
			return nil, err
		}
		obj = append(obj, member{field, value.Clone()})
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, err
	}
	if rest := bytes.TrimSpace(raw[dec.InputOffset():]); len(rest) > 0 {
		return nil, errors.New("more than one JSON value")
	}
	return obj, nil
}

func (o object) get(name string) (jsontext.Value, bool) {
	for _, m := range o {
		if m.name == name {
			return m.value, true
		}
	}
	return nil, false
}

// text returns a field that is a string.
func (o object) text(name string) (string, bool) {
	value, ok := o.get(name)
	if !ok || value.Kind() != '"' {
		return "", false
	}
	unquoted, err := jsontext.AppendUnquote(nil, value)
	return string(unquoted), err == nil
}

// set replaces a field that is there.
func (o object) set(name string, value jsontext.Value) {
	for i := range o {
		if o[i].name == name {
			o[i].value = value
		}
	}
}

func (o object) encode() jsontext.Value {
	out := []byte{'{'}
	for i, m := range o {
		if i > 0 {
			out = append(out, ',')
		}
		out, _ = jsontext.AppendQuote(out, m.name)
		out = append(out, ':')
		out = append(out, m.value...)
	}
	return append(out, '}')
}

// fold returns what all spellings of a name have in common that some parser takes
// for the same. That of Go ignores case, and for it ſ is an s and the Kelvin sign
// a k, which strings.ToLower alone does not know. Others ignore - and _ as well.
func fold(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '-' || r == '_' {
			return -1
		}
		return unicode.ToLower(unicode.ToUpper(r))
	}, name)
}

// foldedNames reports a pair of names that a parser may take for the same.
func (o object) foldedNames() error {
	seen := make(map[string]bool, len(o))
	for _, m := range o {
		folded := fold(m.name)
		if seen[folded] {
			return fmt.Errorf("the name %q is there twice", m.name)
		}
		seen[folded] = true
	}
	return nil
}

// envelopeFields are all that a JSON-RPC message has.
var envelopeFields = map[string]bool{"jsonrpc": true, "id": true, "method": true, "params": true, "result": true, "error": true}

func (o object) checkEnvelope() error {
	for _, m := range o {
		if !envelopeFields[m.name] {
			return fmt.Errorf("the name %q has no meaning here", m.name)
		}
	}
	return nil
}

// checkParams reports another spelling of what is checked in the params, which a
// lenient server could still act on.
func (o object) checkParams() error {
	for _, m := range o {
		if folded := fold(m.name); m.name != folded && (folded == "name" || folded == "arguments") {
			return fmt.Errorf("the name %q must be %q", m.name, folded)
		}
	}
	return o.foldedNames()
}

// message is one checked JSON-RPC message of a client.
type message struct {
	body   jsontext.Value // what is sent on
	id     jsontext.Value // nil for a notification
	method string         // empty for a response
	params object

	tool      string // of tools/call
	arguments jsontext.Value
	version   string // the protocol version the message names, if it does
}

// rejection is an answer that the gateway gives in the server's place.
type rejection struct {
	code    int
	message string
}

func (r *rejection) Error() string { return r.message }

func reject(code int, format string, args ...any) *rejection {
	return &rejection{code, fmt.Sprintf(format, args...)}
}

// parseMessage checks a request body. The message is returned as far as it was
// understood together with a rejection.
func parseMessage(body []byte) (message, *rejection) {
	var msg message
	if trimmed := bytes.TrimLeft(body, " \t\r\n"); len(trimmed) > 0 && trimmed[0] == '[' {
		return msg, reject(codeInvalidRequest, "Batches are not supported")
	}
	envelope, err := parseObject(body)
	if err != nil {
		return msg, reject(codeParse, "The body is not one valid JSON-RPC message")
	}
	if id, ok := envelope.get("id"); ok {
		if kind := id.Kind(); kind != '"' && kind != '0' {
			return msg, reject(codeInvalidRequest, "The id must be a string or a number")
		}
		msg.id = id
	}
	if err := envelope.checkEnvelope(); err != nil {
		return msg, reject(codeInvalidRequest, "Invalid message: %v", err)
	}
	if version, _ := envelope.text("jsonrpc"); version != "2.0" {
		return msg, reject(codeInvalidRequest, "jsonrpc must be \"2.0\"")
	}
	_, hasMethod := envelope.get("method")
	_, hasResult := envelope.get("result")
	_, hasError := envelope.get("error")
	if hasMethod && (hasResult || hasError) || !hasMethod && hasResult == hasError {
		return msg, reject(codeInvalidRequest, "A message is either a request or a response")
	}
	msg.body = envelope.encode()
	if !hasMethod {
		if msg.id == nil {
			return msg, reject(codeInvalidRequest, "A response needs an id")
		}
		return msg, nil
	}
	var ok bool
	if msg.method, ok = envelope.text("method"); !ok || msg.method == "" {
		return msg, reject(codeInvalidRequest, "The method must be a string")
	}
	if params, ok := envelope.get("params"); ok {
		if msg.params, err = parseObject(params); err != nil {
			return msg, reject(codeInvalidParams, "The params must be an object")
		}
		if err := msg.params.checkParams(); err != nil {
			return msg, reject(codeInvalidParams, "Invalid params: %v", err)
		}
	}
	if raw, ok := msg.params.get("_meta"); ok {
		meta, err := parseObject(raw)
		if err != nil {
			return msg, reject(codeInvalidParams, "_meta must be an object")
		}
		if err := meta.foldedNames(); err != nil {
			return msg, reject(codeInvalidParams, "Invalid _meta: %v", err)
		}
		msg.version, _ = meta.text("io.modelcontextprotocol/protocolVersion")
	}
	if msg.method == "tools/call" {
		msg.arguments, _ = msg.params.get("arguments")
		if msg.tool, ok = msg.params.text("name"); !ok || msg.tool == "" {
			return msg, reject(codeInvalidParams, "The name of the tool must be a string")
		}
	}
	return msg, nil
}

// checkHeaders holds the headers that repeat a part of the message to it. Something
// on the way, or the server, may go by the headers.
func (m message) checkHeaders(h http.Header) *rejection {
	for name, values := range h {
		if strings.HasPrefix(name, "Mcp-") && len(values) > 1 {
			return reject(codeHeaderMismatch, "The header %s is there more than once", name)
		}
	}
	version := h.Get(headerVersion)
	if version != "" && m.version != "" && version != m.version {
		return reject(codeHeaderMismatch, "Header mismatch: %s does not match the body", headerVersion)
	}
	if method := h.Get(headerMethod); method != "" && method != m.method {
		return reject(codeHeaderMismatch, "Header mismatch: %s does not match the body", headerMethod)
	}
	if value := h.Get(headerName); value != "" {
		name, ok := decodeHeader(value)
		if !ok || name != m.tool {
			return reject(codeHeaderMismatch, "Header mismatch: %s does not match the body", headerName)
		}
	}
	return nil
}

// decodeHeader undoes the encoding of a value that does not fit into a header.
func decodeHeader(value string) (string, bool) {
	encoded, ok := strings.CutPrefix(value, "=?base64?")
	if !ok {
		return value, true
	}
	if encoded, ok = strings.CutSuffix(encoded, "?="); !ok {
		return value, true
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	return string(decoded), err == nil
}

// errorBody is a JSON-RPC error response. Without an id it says null, as for a
// request that was not understood.
func errorBody(id jsontext.Value, code int, text string) []byte {
	if id == nil {
		id = jsontext.Value("null")
	}
	type rpcError struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	body, _ := json.Marshal(struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Error   rpcError        `json:"error"`
	}{"2.0", json.RawMessage(id), rpcError{code, text}})
	return body
}
