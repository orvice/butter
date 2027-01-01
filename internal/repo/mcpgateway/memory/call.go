package memory

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/mcpgateway"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// What follows is shared with the PostgreSQL store: both keep a call in the same
// form and use the same page tokens.

// maxNameBytes bounds the names a client can make up. Without it a long server ID
// would not fit in a PostgreSQL index, and the call would leave no record.
const maxNameBytes = 256

// cleanText replaces what a PostgreSQL text column refuses: NUL bytes and invalid
// UTF-8.
func cleanText(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\uFFFD"), "\x00", "\uFFFD")
}

// cleanName is cleanText, cut to maxNameBytes between two characters.
func cleanName(s string) string {
	s = cleanText(s)
	if len(s) <= maxNameBytes {
		return s
	}
	end := maxNameBytes
	for !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end]
}

func millis(t time.Time) time.Time { return t.UTC().Truncate(time.Millisecond) }

// CleanCall returns the call as it is stored: with names and arguments that every
// store accepts, and started_at in whole milliseconds, like the page token.
func CleanCall(call *agentsv1.MCPGatewayCall) *agentsv1.MCPGatewayCall {
	stored := proto.Clone(call).(*agentsv1.MCPGatewayCall)
	stored.StartedAt = timestamppb.New(millis(call.GetStartedAt().AsTime()))
	stored.KeyId = cleanName(call.GetKeyId())
	stored.KeyName = cleanText(call.GetKeyName())
	stored.ServerId = cleanName(call.GetServerId())
	stored.Method = cleanName(call.GetMethod())
	stored.Tool = cleanName(call.GetTool())
	stored.ErrorCode = cleanText(call.GetErrorCode())
	stored.Arguments = cleanText(call.GetArguments())
	return stored
}

// CleanFilter does to the filter what CleanCall does to calls, so that a call is
// found by the name the client sent.
func CleanFilter(filter mcpgateway.CallFilter) mcpgateway.CallFilter {
	filter.KeyID = cleanName(filter.KeyID)
	filter.ServerID = cleanName(filter.ServerID)
	filter.Tool = cleanName(filter.Tool)
	filter.From = millis(filter.From)
	filter.To = millis(filter.To)
	return filter
}

const pageTokenVersion = "v1"

// EncodePageToken builds the cursor for the page after the given stored call.
func EncodePageToken(last *agentsv1.MCPGatewayCall) string {
	raw := fmt.Sprintf("%s:%d:%s", pageTokenVersion, last.GetStartedAt().AsTime().UnixMilli(), last.GetId())
	return base64.StdEncoding.EncodeToString([]byte(raw))
}

// DecodePageToken returns the started_at and ID of the last call the client has.
// It fails with mcpgateway.ErrInvalidPageToken.
func DecodePageToken(token string) (startedAt time.Time, id string, err error) {
	raw, err := base64.StdEncoding.DecodeString(token)
	if err != nil {
		return time.Time{}, "", mcpgateway.ErrInvalidPageToken
	}
	parts := strings.SplitN(string(raw), ":", 3)
	if len(parts) != 3 || parts[0] != pageTokenVersion || parts[2] != cleanText(parts[2]) {
		return time.Time{}, "", mcpgateway.ErrInvalidPageToken
	}
	ms, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return time.Time{}, "", mcpgateway.ErrInvalidPageToken
	}
	startedAt = time.UnixMilli(ms).UTC()
	// PostgreSQL has no timestamp for the years a token can be made to name.
	if timestamppb.New(startedAt).CheckValid() != nil {
		return time.Time{}, "", mcpgateway.ErrInvalidPageToken
	}
	return startedAt, parts[2], nil
}
