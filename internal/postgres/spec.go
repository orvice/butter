package postgres

import (
	"encoding/json"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// EncodeSpec encodes a message for a payload column.
func EncodeSpec(m proto.Message) (json.RawMessage, error) { return protojson.Marshal(m) }

// DecodeSpec decodes a payload column into m. Fields this version does not
// know are skipped, so it can read what a newer one wrote.
func DecodeSpec(spec json.RawMessage, m proto.Message) error {
	return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal(spec, m)
}
