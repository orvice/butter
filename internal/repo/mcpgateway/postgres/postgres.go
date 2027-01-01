// Package postgres implements the mcpgateway repositories backed by PostgreSQL.
package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"entgo.io/ent/dialect/sql"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/ent"
	entcall "go.orx.me/apps/butter/internal/ent/mcpgatewaycall"
	entkey "go.orx.me/apps/butter/internal/ent/mcpgatewaykey"
	"go.orx.me/apps/butter/internal/postgres"
	"go.orx.me/apps/butter/internal/repo/mcpgateway"
	"go.orx.me/apps/butter/internal/repo/mcpgateway/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Store implements mcpgateway.KeyRepository and mcpgateway.CallRepository backed
// by PostgreSQL.
type Store struct {
	client *ent.Client
}

var (
	_ mcpgateway.KeyRepository  = (*Store)(nil)
	_ mcpgateway.CallRepository = (*Store)(nil)
)

func New(client *ent.Client) *Store { return &Store{client: client} }

// CleanupTasks are the janitor's work on call records: each has its own expiry.
func CleanupTasks() []postgres.CleanupTask {
	return []postgres.CleanupTask{postgres.DeleteWhere("expired mcp gateway calls", "mcp_gateway_calls", `expires_at <= now()`)}
}

// --- Keys ------------------------------------------------------------------

func keyError(op string, err error) error {
	if ent.IsNotFound(err) {
		return mcpgateway.ErrNotFound
	}
	return fmt.Errorf("%s mcp gateway key: %w", op, err)
}

func encodeGrants(grants []*agentsv1.MCPGatewayGrant) (json.RawMessage, error) {
	docs := make([]json.RawMessage, 0, len(grants))
	for _, grant := range grants {
		doc, err := postgres.EncodeSpec(grant)
		if err != nil {
			return nil, fmt.Errorf("marshal mcp gateway grant: %w", err)
		}
		docs = append(docs, doc)
	}
	return json.Marshal(docs)
}

func decodeGrants(row *ent.MCPGatewayKey) ([]*agentsv1.MCPGatewayGrant, error) {
	var docs []json.RawMessage
	if err := json.Unmarshal(row.Grants, &docs); err != nil {
		return nil, fmt.Errorf("unmarshal the grants of mcp gateway key %q: %w", row.ID, err)
	}
	grants := make([]*agentsv1.MCPGatewayGrant, 0, len(docs))
	for _, doc := range docs {
		grant := &agentsv1.MCPGatewayGrant{}
		if err := postgres.DecodeSpec(doc, grant); err != nil {
			return nil, fmt.Errorf("unmarshal the grants of mcp gateway key %q: %w", row.ID, err)
		}
		grants = append(grants, grant)
	}
	return grants, nil
}

func decodeKey(row *ent.MCPGatewayKey) (*agentsv1.MCPGatewayKey, error) {
	grants, err := decodeGrants(row)
	if err != nil {
		return nil, err
	}
	key := &agentsv1.MCPGatewayKey{
		Id:          row.ID,
		WorkspaceId: row.WorkspaceID,
		Name:        row.Name,
		Prefix:      row.Prefix,
		Grants:      grants,
		CreatedBy:   row.CreatedBy,
		CreatedAt:   timestamppb.New(row.CreatedAt),
		Revoked:     row.Revoked,
	}
	if row.ExpiresAt != nil {
		key.ExpiresAt = timestamppb.New(*row.ExpiresAt)
	}
	if row.LastUsedAt != nil {
		key.LastUsedAt = timestamppb.New(*row.LastUsedAt)
	}
	return key, nil
}

func (s *Store) ListKeys(ctx context.Context, workspaceID string) ([]*agentsv1.MCPGatewayKey, error) {
	rows, err := s.client.MCPGatewayKey.Query().
		Where(entkey.WorkspaceID(workspaceID)).
		Order(entkey.ByCreatedAt(sql.OrderDesc()), entkey.ByID(sql.OrderDesc())).
		All(ctx)
	if err != nil {
		return nil, fmt.Errorf("list mcp gateway keys: %w", err)
	}
	out := make([]*agentsv1.MCPGatewayKey, 0, len(rows))
	for _, row := range rows {
		key, err := decodeKey(row)
		if err != nil {
			return nil, err
		}
		out = append(out, key)
	}
	return out, nil
}

func (s *Store) CreateKey(ctx context.Context, key *agentsv1.MCPGatewayKey, secretHash string) error {
	grants, err := encodeGrants(key.GetGrants())
	if err != nil {
		return err
	}
	create := s.client.MCPGatewayKey.Create().
		SetID(key.GetId()).
		SetWorkspaceID(key.GetWorkspaceId()).
		SetName(key.GetName()).
		SetPrefix(key.GetPrefix()).
		SetSecretHash(secretHash).
		SetGrants(grants).
		SetCreatedBy(key.GetCreatedBy()).
		SetCreatedAt(key.GetCreatedAt().AsTime())
	if key.GetExpiresAt() != nil {
		create.SetExpiresAt(key.GetExpiresAt().AsTime())
	}
	if err := create.Exec(ctx); err != nil {
		return keyError("create", err)
	}
	return nil
}

func (s *Store) SetGrants(ctx context.Context, workspaceID, id string, grants []*agentsv1.MCPGatewayGrant) (*agentsv1.MCPGatewayKey, error) {
	doc, err := encodeGrants(grants)
	if err != nil {
		return nil, err
	}
	var key *agentsv1.MCPGatewayKey
	err = postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		row, err := tx.MCPGatewayKey.Query().
			Where(entkey.ID(id), entkey.WorkspaceID(workspaceID), entkey.Revoked(false)).
			ForUpdate().
			Only(ctx)
		if err != nil {
			return keyError("get", err)
		}
		if row, err = row.Update().SetGrants(doc).Save(ctx); err != nil {
			return keyError("update", err)
		}
		key, err = decodeKey(row)
		return err
	})
	if err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Store) RevokeKey(ctx context.Context, workspaceID, id string) (*agentsv1.MCPGatewayKey, error) {
	row, err := s.client.MCPGatewayKey.UpdateOneID(id).Where(entkey.WorkspaceID(workspaceID)).SetRevoked(true).Save(ctx)
	if err != nil {
		return nil, keyError("revoke", err)
	}
	return decodeKey(row)
}

func (s *Store) LookupKey(ctx context.Context, secretHash string, now time.Time) (*agentsv1.MCPGatewayKey, error) {
	row, err := s.client.MCPGatewayKey.Query().
		Where(entkey.SecretHash(secretHash), entkey.Revoked(false), entkey.Or(entkey.ExpiresAtIsNil(), entkey.ExpiresAtGT(now))).
		Only(ctx)
	if err != nil {
		return nil, keyError("look up", err)
	}
	return decodeKey(row)
}

func (s *Store) TouchKey(ctx context.Context, id string, now time.Time) error {
	if err := s.client.MCPGatewayKey.Update().
		Where(entkey.ID(id), entkey.Or(entkey.LastUsedAtIsNil(), entkey.LastUsedAtLTE(now.Add(-time.Minute)))).
		SetLastUsedAt(now).
		Exec(ctx); err != nil {
		return keyError("touch", err)
	}
	return nil
}

func (s *Store) RemoveServer(ctx context.Context, workspaceID, serverID string) error {
	return postgres.WithTx(ctx, s.client, func(tx *ent.Tx) error {
		// In the order of their IDs, so that two removals cannot deadlock.
		rows, err := tx.MCPGatewayKey.Query().
			Where(entkey.WorkspaceID(workspaceID)).
			Order(entkey.ByID()).
			ForUpdate().
			All(ctx)
		if err != nil {
			return fmt.Errorf("list mcp gateway keys: %w", err)
		}
		for _, row := range rows {
			grants, err := decodeGrants(row)
			if err != nil {
				return err
			}
			left := slices.DeleteFunc(slices.Clone(grants), func(g *agentsv1.MCPGatewayGrant) bool { return g.GetServerId() == serverID })
			if len(left) == len(grants) {
				continue
			}
			doc, err := encodeGrants(left)
			if err != nil {
				return err
			}
			if err := row.Update().SetGrants(doc).Exec(ctx); err != nil {
				return keyError("update", err)
			}
		}
		return nil
	})
}

// --- Calls -----------------------------------------------------------------

func (s *Store) RecordCall(ctx context.Context, call *agentsv1.MCPGatewayCall) error {
	stored := memory.CleanCall(call)
	err := s.client.MCPGatewayCall.Create().
		SetID(stored.GetId()).
		SetWorkspaceID(stored.GetWorkspaceId()).
		SetStartedAt(stored.GetStartedAt().AsTime()).
		SetDurationMs(stored.GetDurationMs()).
		SetKeyID(stored.GetKeyId()).
		SetKeyName(stored.GetKeyName()).
		SetServerID(stored.GetServerId()).
		SetMethod(stored.GetMethod()).
		SetTool(stored.GetTool()).
		SetResult(int32(stored.GetResult())).
		SetErrorCode(stored.GetErrorCode()).
		SetArguments(stored.GetArguments()).
		SetArgumentsSize(stored.GetArgumentsSize()).
		SetArgumentsTruncated(stored.GetArgumentsTruncated()).
		SetExpiresAt(stored.GetExpiresAt().AsTime()).
		Exec(ctx)
	if err != nil {
		return fmt.Errorf("record mcp gateway call: %w", err)
	}
	return nil
}

func toCall(row *ent.MCPGatewayCall) *agentsv1.MCPGatewayCall {
	return &agentsv1.MCPGatewayCall{
		Id:                 row.ID,
		WorkspaceId:        row.WorkspaceID,
		StartedAt:          timestamppb.New(row.StartedAt),
		DurationMs:         row.DurationMs,
		KeyId:              row.KeyID,
		KeyName:            row.KeyName,
		ServerId:           row.ServerID,
		Method:             row.Method,
		Tool:               row.Tool,
		Result:             agentsv1.MCPGatewayCallResult(row.Result),
		ErrorCode:          row.ErrorCode,
		Arguments:          row.Arguments,
		ArgumentsSize:      row.ArgumentsSize,
		ArgumentsTruncated: row.ArgumentsTruncated,
		ExpiresAt:          timestamppb.New(row.ExpiresAt),
	}
}

func (s *Store) ListCalls(ctx context.Context, workspaceID string, filter mcpgateway.CallFilter, pageSize int, pageToken string, now time.Time) ([]*agentsv1.MCPGatewayCall, string, error) {
	size := max(pageSize, 1)
	query := s.client.MCPGatewayCall.Query().
		Where(entcall.WorkspaceID(workspaceID), entcall.ExpiresAtGT(now)).
		Order(entcall.ByStartedAt(sql.OrderDesc()), entcall.ByID(sql.OrderDesc())).
		Limit(size + 1)
	filter = memory.CleanFilter(filter)
	if filter.KeyID != "" {
		query.Where(entcall.KeyID(filter.KeyID))
	}
	if filter.ServerID != "" {
		query.Where(entcall.ServerID(filter.ServerID))
	}
	if filter.Tool != "" {
		query.Where(entcall.Tool(filter.Tool))
	}
	if filter.Result != agentsv1.MCPGatewayCallResult_MCP_GATEWAY_CALL_RESULT_UNSPECIFIED {
		query.Where(entcall.Result(int32(filter.Result)))
	}
	if !filter.From.IsZero() {
		query.Where(entcall.StartedAtGTE(filter.From))
	}
	if !filter.To.IsZero() {
		query.Where(entcall.StartedAtLT(filter.To))
	}
	if pageToken != "" {
		before, beforeID, err := memory.DecodePageToken(pageToken)
		if err != nil {
			return nil, "", err
		}
		// The first condition says nothing new, but lets the index skip ahead.
		query.Where(entcall.StartedAtLTE(before), entcall.Or(entcall.StartedAtLT(before), entcall.IDLT(beforeID)))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("list mcp gateway calls: %w", err)
	}
	out := make([]*agentsv1.MCPGatewayCall, 0, len(rows))
	for _, row := range rows {
		out = append(out, toCall(row))
	}
	if len(out) > size {
		out = out[:size]
		return out, memory.EncodePageToken(out[size-1]), nil
	}
	return out, "", nil
}
