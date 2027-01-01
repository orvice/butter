package mcpgateway

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"net/url"
	"strings"
)

const (
	methodInitialize = "initialize"
	methodDiscover   = "server/discover"
	methodPing       = "ping"
	methodList       = "tools/list"
	methodCall       = "tools/call"
)

// requests are the methods a client may call. Others, such as resources/read,
// would get around what a key may use.
var requests = map[string]bool{methodInitialize: true, methodDiscover: true, methodPing: true, methodList: true, methodCall: true}

// notifications are those a client may send with them.
var notifications = map[string]bool{
	"notifications/initialized": true, "notifications/cancelled": true, "notifications/progress": true, "notifications/roots/list_changed": true,
}

// lenientObject takes an object of a server apart. Of a repeated name the last
// value counts and is the only one passed on.
func lenientObject(raw []byte) (object, error) {
	dec := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	tok, err := dec.ReadToken()
	if err != nil {
		return nil, err
	}
	if tok.Kind() != '{' {
		return nil, errors.New("not a JSON object")
	}
	obj, at := object{}, map[string]int{}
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
		if i, repeated := at[field]; repeated {
			obj[i].value = value.Clone()
			continue
		}
		at[field] = len(obj)
		obj = append(obj, member{field, value.Clone()})
	}
	_, err = dec.ReadToken()
	return obj, err
}

// filterMessage makes what a server sent in answer to method fit for a key that
// may use the tools for which allowed is true. It fails for what it does not
// understand, which therefore does not reach the client.
func filterMessage(method string, raw []byte, allowed func(tool string) bool) (jsontext.Value, outcome, error) {
	envelope, err := lenientObject(raw)
	if err != nil {
		return nil, outcomeNone, err
	}
	if _, ok := envelope.get("method"); ok {
		return envelope.encode(), outcomeNone, nil // a request or notification of the server
	}
	if e, ok := envelope.get("error"); ok && e.Kind() != 'n' {
		return envelope.encode(), outcomeToolError, nil
	}
	raw, ok := envelope.get("result")
	if !ok {
		return nil, outcomeNone, errors.New("neither a request nor a response")
	}
	result, err := lenientObject(raw)
	if err != nil {
		return nil, outcomeNone, err
	}
	switch method {
	case methodInitialize, methodDiscover:
		err = filterCapabilities(result)
	case methodList:
		err = filterTools(result, allowed)
	}
	if err != nil {
		return nil, outcomeNone, err
	}
	// Each key sees something else, and a change of what it may use shows with the
	// next request only if nothing is cached.
	if _, ok := result.get("cacheScope"); ok {
		result.set("cacheScope", jsontext.Value(`"private"`))
	}
	if _, ok := result.get("ttlMs"); ok {
		result.set("ttlMs", jsontext.Value(`0`))
	}
	envelope.set("result", result.encode())
	return envelope.encode(), outcomeSuccess, nil
}

// filterCapabilities leaves the capability to offer tools. Asked for more, such as
// news about the list of tools, the gateway would refuse.
func filterCapabilities(result object) error {
	raw, ok := result.get("capabilities")
	if !ok {
		return nil
	}
	capabilities, err := lenientObject(raw)
	if err != nil {
		return err
	}
	left := jsontext.Value(`{}`)
	if tools, ok := capabilities.get("tools"); ok && tools.Kind() == '{' {
		left = jsontext.Value(`{"tools":{}}`)
	}
	result.set("capabilities", left)
	return nil
}

func filterTools(result object, allowed func(string) bool) error {
	raw, ok := result.get("tools")
	if !ok || raw.Kind() != '[' {
		return errors.New("no list of tools")
	}
	dec := jsontext.NewDecoder(bytes.NewReader(raw), jsontext.AllowDuplicateNames(true), jsontext.AllowInvalidUTF8(true))
	if _, err := dec.ReadToken(); err != nil {
		return err
	}
	left := []byte{'['}
	for dec.PeekKind() != ']' {
		value, err := dec.ReadValue()
		if err != nil {
			return err
		}
		tool, err := lenientObject(value)
		if err != nil {
			return err
		}
		if name, ok := tool.text("name"); !ok || !allowed(name) {
			continue
		}
		if len(left) > 1 {
			left = append(left, ',')
		}
		left = append(left, tool.encode()...)
	}
	result.set("tools", append(left, ']'))
	return nil
}

// serverError returns the JSON-RPC error that a server sent with an HTTP error, if
// that is what raw is. The server's URL can hold a key, and some servers repeat
// the URL they were asked for, so an error with a part of it loses its text.
func serverError(raw []byte, id jsontext.Value, serverURL string) ([]byte, bool) {
	envelope, err := lenientObject(raw)
	if err != nil {
		return nil, false
	}
	value, ok := envelope.get("error")
	if !ok || value.Kind() != '{' {
		return nil, false
	}
	e, err := lenientObject(value)
	if err != nil {
		return nil, false
	}
	code, ok := e.get("code")
	if !ok || code.Kind() != '0' {
		return nil, false
	}
	if id == nil {
		id = jsontext.Value("null")
	}
	if repeatsURL(string(raw), serverURL) {
		value = jsontext.Value(`{"code":` + string(code) + `,"message":"The MCP server reported an error"}`)
	}
	return object{{"jsonrpc", jsontext.Value(`"2.0"`)}, {"id", id}, {"error", value}}.encode(), true
}

// repeatsURL reports whether text holds the path or the query of a URL, or a part
// of them that is long enough to be a key.
func repeatsURL(text, rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return true
	}
	parts := []string{u.RawQuery}
	if len(u.Path) > 1 {
		parts = append(parts, u.Path, u.EscapedPath())
	}
	for segment := range strings.SplitSeq(u.Path, "/") {
		if len(segment) >= 12 {
			parts = append(parts, segment, url.PathEscape(segment))
		}
	}
	for _, values := range u.Query() {
		for _, value := range values {
			if len(value) >= 6 {
				parts = append(parts, value, url.QueryEscape(value))
			}
		}
	}
	if password, ok := u.User.Password(); ok {
		parts = append(parts, password)
	}
	// JSON may write a slash as \/.
	plain := strings.ReplaceAll(text, `\/`, `/`)
	for _, part := range parts {
		if part != "" && strings.Contains(plain, part) {
			return true
		}
	}
	return false
}
