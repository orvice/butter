package sessionstore

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// DecodeState decodes session state stored as a JSON object.
func DecodeState(raw []byte) (map[string]any, error) {
	v, err := DecodeStateValue(raw)
	if err != nil {
		return nil, err
	}
	state, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("session state is not an object: %.40s", raw)
	}
	return state, nil
}

// DecodeStateValue decodes one JSON value of session state, with whole numbers
// as int (see Store).
func DecodeStateValue(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return plainNumbers(v), nil
}

func plainNumbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return int(n)
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, e := range v {
			v[k] = plainNumbers(e)
		}
	case []any:
		for i, e := range v {
			v[i] = plainNumbers(e)
		}
	}
	return v
}
