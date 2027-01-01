package mcpgateway

import (
	"strings"
	"testing"
)

func TestScannerTellsHowACallEnded(t *testing.T) {
	for _, tt := range []struct {
		in   string
		want outcome
	}{
		{`{"jsonrpc":"2.0","id":1,"result":{"content":[]}}`, outcomeSuccess},
		{`{"jsonrpc":"2.0","id":1,"result":{"content":[],"isError":false}}`, outcomeSuccess},
		{`{"jsonrpc":"2.0","id":1,"result":{"isError":true,"content":[]}}`, outcomeToolError},
		{"{\"result\" : {\"content\" : [ ] , \"isError\" : true\n}\n}", outcomeToolError},
		{`{"jsonrpc":"2.0","id":1,"error":{"code":-32602,"message":"no"}}`, outcomeToolError},
		{`{"result":{"ok":1},"error":null}`, outcomeSuccess},
		{`{"result":{"resultType":"complete","content":[]}}`, outcomeSuccess},
		{`{"result":{"resultType":"input_required","inputRequests":{}}}`, outcomeNeedsInput},
		// The same words elsewhere mean nothing.
		{`{"result":{"content":[{"isError":true}],"structuredContent":{"isError":true,"error":1}}}`, outcomeSuccess},
		{`{"result":{"content":[{"text":"\"isError\":true, {\\"}]}}`, outcomeSuccess},
		{`{"result":{"text":"isError","x":true}}`, outcomeSuccess},
		{`{"result":"isError"}`, outcomeSuccess},
		{`{"result":[["isError",true]]}`, outcomeSuccess},
		// Not responses, or not whole ones.
		{`{"jsonrpc":"2.0","method":"notifications/progress","params":{"result":1,"error":2}}`, outcomeNone},
		{`{"jsonrpc":"2.0","id":7,"method":"elicitation/create","params":{}}`, outcomeNone},
		{`{"jsonrpc":"2.0","id":1,"result":{"content":[`, outcomeNone},
		{``, outcomeNone},
		{`[]`, outcomeNone},
	} {
		whole := &scanner{}
		whole.write([]byte(tt.in))
		pieces := &scanner{}
		for i := range len(tt.in) {
			pieces.write([]byte(tt.in[i : i+1]))
		}
		if whole.outcome() != tt.want || pieces.outcome() != tt.want {
			t.Errorf("%s: whole = %v, in pieces = %v, want %v", tt.in, whole.outcome(), pieces.outcome(), tt.want)
		}
	}
}

func TestScannerHoldsLittle(t *testing.T) {
	s := &scanner{}
	s.write([]byte(`{"result":{"content":"` + strings.Repeat("x", 1<<20) + `","isError":true}}`))
	if s.outcome() != outcomeToolError || cap(s.token) > 2*maxToken {
		t.Errorf("outcome = %v, %d bytes held", s.outcome(), cap(s.token))
	}
}

func FuzzScanner(f *testing.F) {
	f.Add(`{"result":{"isError":true}}`)
	f.Add(`}}}]]`)
	f.Fuzz(func(_ *testing.T, in string) { (&scanner{}).write([]byte(in)) })
}
