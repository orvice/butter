package postgres

import (
	"bytes"
	"encoding/json"
)

// JSONB makes a JSON document storable in a jsonb column, which refuses the NUL
// character: each \u0000 escape becomes U+FFFD. Payload columns are json and
// keep the document as it is.
func JSONB(doc json.RawMessage) json.RawMessage {
	nul := []byte(`\u0000`)
	if !bytes.Contains(doc, nul) {
		return doc
	}
	out := make([]byte, 0, len(doc))
	for i := 0; i < len(doc); {
		switch {
		case bytes.HasPrefix(doc[i:], nul):
			out = append(out, `\ufffd`...)
			i += len(nul)
		case doc[i] == '\\' && i+1 < len(doc):
			// Any other escape, such as \\, whose second character must not
			// be taken for the start of one.
			out = append(out, doc[i], doc[i+1])
			i += 2
		default:
			out = append(out, doc[i])
			i++
		}
	}
	return out
}
