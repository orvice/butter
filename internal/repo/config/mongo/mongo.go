package mongo

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"

	configrepo "go.orx.me/apps/butter/internal/repo/config"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	agentsCollection         = "config_agents"
	globalMCPCollection      = "config_global_mcpservers"
	mcpServersCollection     = "config_mcpservers"
	remoteAgentsCollection   = "config_remoteagents"
	daemonRuntimesCollection = "config_daemon_runtimes"
	channelsCollection       = "config_channels"
	modelProvidersCollection = "config_modelproviders"
	modelGroupsCollection    = "config_modelgroups"
	notifyGroupsCollection   = "config_notifygroups"
)

// configDoc is the generic MongoDB document for a config entity. For most
// entities the _id is a composite of "workspace_id:name" (or
// "workspace_id:entity_id"); workspace_id and name are duplicated as
// queryable fields.
//
// Agent documents are the exception: their logical primary key is
// (workspace_id, agent_id), enforced by a unique index, and application code
// never queries agents by _id. Legacy agent documents keep their historical
// "workspace_id:name" _id as an opaque physical identifier; new agent
// documents get a random ObjectID-hex _id so legacy name-shaped values can
// never collide with them.
type configDoc struct {
	ID          string `bson:"_id"`
	WorkspaceID string `bson:"workspace_id"`
	Name        string `bson:"name"`
	Spec        string `bson:"spec"`
	// AgentID is a top-level queryable copy of the Agent's slug ID.
	// Populated only for agent documents; empty for other entity types.
	AgentID string `bson:"agent_id,omitempty"`
	// Version is a top-level queryable copy of the Agent's optimistic-
	// concurrency counter, enabling atomic compare-and-swap in UpdateAgentCAS.
	// Populated only for agent documents.
	Version int64 `bson:"version"`
}

// Store implements all config repository interfaces backed by MongoDB.
type Store struct {
	agents         *mongo.Collection
	globalMCP      *mongo.Collection
	mcpServers     *mongo.Collection
	remoteAgents   *mongo.Collection
	daemonRuntimes *mongo.Collection
	channels       *mongo.Collection
	modelProviders *mongo.Collection
	modelGroups    *mongo.Collection
	notifyGroups   *mongo.Collection
}

func New(db *mongo.Database) *Store {
	return &Store{
		agents:         db.Collection(agentsCollection),
		globalMCP:      db.Collection(globalMCPCollection),
		mcpServers:     db.Collection(mcpServersCollection),
		remoteAgents:   db.Collection(remoteAgentsCollection),
		daemonRuntimes: db.Collection(daemonRuntimesCollection),
		channels:       db.Collection(channelsCollection),
		modelProviders: db.Collection(modelProvidersCollection),
		modelGroups:    db.Collection(modelGroupsCollection),
		notifyGroups:   db.Collection(notifyGroupsCollection),
	}
}

// EnsureIndexes creates the (workspace_id, name) compound indexes for fast
// per-workspace listings and the partial unique index on agent_id.
func (s *Store) EnsureIndexes(ctx context.Context) error {
	collections := []*mongo.Collection{s.agents, s.globalMCP, s.mcpServers, s.remoteAgents, s.daemonRuntimes, s.channels, s.modelProviders, s.modelGroups, s.notifyGroups}
	for _, c := range collections {
		_, err := c.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys: bson.D{{Key: "workspace_id", Value: 1}, {Key: "name", Value: 1}},
		})
		if err != nil {
			return fmt.Errorf("create %s index: %w", c.Name(), err)
		}
	}

	// Unique index on (workspace_id, agent_id): the logical primary key for
	// all Agent CRUD and CAS operations. Kept partial so historical documents
	// that never carried an agent_id cannot block index creation; the
	// repository rejects empty agent IDs, so every document it writes is
	// covered.
	_, err := s.agents.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "workspace_id", Value: 1}, {Key: "agent_id", Value: 1}},
		Options: options.Index().
			SetUnique(true).
			SetPartialFilterExpression(bson.M{
				"agent_id": bson.M{"$exists": true, "$gt": ""},
			}),
	})
	if err != nil {
		return fmt.Errorf("create agents agent_id unique index: %w", err)
	}

	// Partial unique index preserving per-workspace runtime-name uniqueness.
	// The legacy _id scheme (workspace_id:name) used to enforce this
	// implicitly; new agent documents carry a random _id, so the invariant
	// moves to an explicit index. Partial (name non-empty) so it registers as
	// a distinct index signature next to the non-unique (workspace_id, name)
	// listing index above, and explicitly named because the auto-generated
	// name would collide with that index.
	_, err = s.agents.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "workspace_id", Value: 1}, {Key: "name", Value: 1}},
		Options: options.Index().
			SetName("agents_workspace_name_unique").
			SetUnique(true).
			SetPartialFilterExpression(bson.M{
				"name": bson.M{"$exists": true, "$gt": ""},
			}),
	})
	if err != nil {
		return fmt.Errorf("create agents name unique index: %w", err)
	}

	return nil
}

func mapError(entity, ws, key string, err error) error {
	if err == nil {
		return nil
	}
	if mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("%s %q (workspace %q): %w", entity, key, ws, configrepo.ErrAlreadyExists)
	}
	if errors.Is(err, mongo.ErrNoDocuments) {
		return fmt.Errorf("%s %q (workspace %q): %w", entity, key, ws, configrepo.ErrNotFound)
	}
	return fmt.Errorf("%s %q (workspace %q): %w", entity, key, ws, err)
}

func marshal(m proto.Message) (string, error) {
	b, err := protojson.Marshal(m)
	if err != nil {
		return "", fmt.Errorf("marshal protojson: %w", err)
	}
	return string(b), nil
}

func unmarshal(data string, m proto.Message) error {
	return protojson.Unmarshal([]byte(data), m)
}

func unmarshalMCPServer(data string, m *agentsv1.MCPServer) error {
	return protojson.UnmarshalOptions{DiscardUnknown: true}.Unmarshal([]byte(data), m)
}

func compositeID(workspaceID, name string) string {
	return workspaceID + ":" + name
}

func listInWorkspace(ctx context.Context, c *mongo.Collection, workspaceID string) ([]configDoc, error) {
	cursor, err := c.Find(ctx, bson.M{"workspace_id": workspaceID})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", c.Name(), err)
	}
	defer cursor.Close(ctx)
	var docs []configDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode %s: %w", c.Name(), err)
	}
	return docs, nil
}

func listAll(ctx context.Context, c *mongo.Collection) ([]configDoc, error) {
	cursor, err := c.Find(ctx, bson.M{})
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", c.Name(), err)
	}
	defer cursor.Close(ctx)
	var docs []configDoc
	if err := cursor.All(ctx, &docs); err != nil {
		return nil, fmt.Errorf("decode %s: %w", c.Name(), err)
	}
	return docs, nil
}

// --- Agents ---

func (s *Store) ListAgents(ctx context.Context, workspaceID string) ([]*agentsv1.Agent, error) {
	docs, err := listInWorkspace(ctx, s.agents, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.Agent, 0, len(docs))
	for _, d := range docs {
		a := &agentsv1.Agent{}
		if err := unmarshal(d.Spec, a); err != nil {
			return nil, fmt.Errorf("unmarshal agent %q: %w", d.ID, err)
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Store) ListAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.Agent, error) {
	docs, err := listAll(ctx, s.agents)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.Agent, 0, len(docs))
	for _, d := range docs {
		a := &agentsv1.Agent{}
		if err := unmarshal(d.Spec, a); err != nil {
			return nil, fmt.Errorf("unmarshal agent %q: %w", d.ID, err)
		}
		out = append(out, a)
	}
	return out, nil
}

// agentFilter is the logical-primary-key filter for agent documents. It never
// touches _id, so legacy "workspace_id:name" identifiers survive every
// operation untouched.
func agentFilter(workspaceID, agentID string) bson.M {
	return bson.M{"workspace_id": workspaceID, "agent_id": agentID}
}

func (s *Store) GetAgent(ctx context.Context, workspaceID, agentID string) (*agentsv1.Agent, error) {
	if agentID == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	var doc configDoc
	err := s.agents.FindOne(ctx, agentFilter(workspaceID, agentID)).Decode(&doc)
	if err != nil {
		return nil, mapError("agent", workspaceID, agentID, err)
	}
	a := &agentsv1.Agent{}
	if err := unmarshal(doc.Spec, a); err != nil {
		return nil, fmt.Errorf("unmarshal agent %q: %w", agentID, err)
	}
	return a, nil
}

func (s *Store) CreateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error) {
	if agent.GetAgentId() == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	clone := proto.Clone(agent).(*agentsv1.Agent)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	// New documents get a physical _id independent of the runtime name so a
	// legacy name-shaped _id can never collide with them. Uniqueness of both
	// agent_id and name is enforced by the indexes, closing create races.
	doc := configDoc{ID: bson.NewObjectID().Hex(), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec, AgentID: clone.GetAgentId(), Version: clone.GetVersion()}
	if _, err := s.agents.InsertOne(ctx, doc); err != nil {
		return nil, mapError("agent", workspaceID, clone.GetAgentId(), err)
	}
	return clone, nil
}

// agentSet builds the $set update that rewrites everything about an agent
// document except its physical _id and its immutable logical key.
func agentSet(workspaceID string, clone *agentsv1.Agent, spec string) bson.M {
	return bson.M{"$set": bson.M{
		"workspace_id": workspaceID,
		"name":         clone.GetName(),
		"spec":         spec,
		"version":      clone.GetVersion(),
	}}
}

func (s *Store) UpdateAgent(ctx context.Context, workspaceID string, agent *agentsv1.Agent) (*agentsv1.Agent, error) {
	if agent.GetAgentId() == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	clone := proto.Clone(agent).(*agentsv1.Agent)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	res, err := s.agents.UpdateOne(ctx, agentFilter(workspaceID, clone.GetAgentId()), agentSet(workspaceID, clone, spec))
	if err != nil {
		return nil, mapError("agent", workspaceID, clone.GetAgentId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("agent", workspaceID, clone.GetAgentId(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

// UpdateAgentCAS replaces the agent only when the stored version equals
// expectedVersion, then bumps the version by one. The CAS is atomic: the
// filter matches the logical key (workspace_id, agent_id) and the expected
// version (treating a missing version field as 0 for legacy rows). A miss is
// disambiguated into ErrVersionConflict vs ErrNotFound by a follow-up
// existence check.
func (s *Store) UpdateAgentCAS(ctx context.Context, workspaceID string, agent *agentsv1.Agent, expectedVersion int64) (*agentsv1.Agent, error) {
	if agent.GetAgentId() == "" {
		return nil, configrepo.ErrMissingAgentID
	}
	clone := proto.Clone(agent).(*agentsv1.Agent)
	clone.WorkspaceId = workspaceID
	clone.Version = expectedVersion + 1
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}

	filter := agentFilter(workspaceID, clone.GetAgentId())
	if expectedVersion == 0 {
		// Legacy rows created before the promoted version field carry no
		// "version" key; treat absent as 0.
		filter["$or"] = bson.A{bson.M{"version": expectedVersion}, bson.M{"version": bson.M{"$exists": false}}}
	} else {
		filter["version"] = expectedVersion
	}

	res, err := s.agents.UpdateOne(ctx, filter, agentSet(workspaceID, clone, spec))
	if err != nil {
		return nil, mapError("agent", workspaceID, clone.GetAgentId(), err)
	}
	if res.MatchedCount == 0 {
		n, cErr := s.agents.CountDocuments(ctx, agentFilter(workspaceID, clone.GetAgentId()))
		if cErr != nil {
			return nil, mapError("agent", workspaceID, clone.GetAgentId(), cErr)
		}
		if n == 0 {
			return nil, configrepo.ErrNotFound
		}
		return nil, configrepo.ErrVersionConflict
	}
	return clone, nil
}

func (s *Store) DeleteAgent(ctx context.Context, workspaceID, agentID string) error {
	if agentID == "" {
		return configrepo.ErrMissingAgentID
	}
	res, err := s.agents.DeleteOne(ctx, agentFilter(workspaceID, agentID))
	if err != nil {
		return mapError("agent", workspaceID, agentID, err)
	}
	if res.DeletedCount == 0 {
		return mapError("agent", workspaceID, agentID, mongo.ErrNoDocuments)
	}
	return nil
}

// --- MCP Servers ---

func (s *Store) ListMCPServers(ctx context.Context, workspaceID string) ([]*agentsv1.MCPServer, error) {
	docs, err := listInWorkspace(ctx, s.mcpServers, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.MCPServer, 0, len(docs))
	for _, d := range docs {
		m := &agentsv1.MCPServer{}
		if err := unmarshalMCPServer(d.Spec, m); err != nil {
			return nil, fmt.Errorf("unmarshal mcp server %q: %w", d.ID, err)
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Store) ListMCPServersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.MCPServer, error) {
	docs, err := listAll(ctx, s.mcpServers)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.MCPServer, 0, len(docs))
	for _, d := range docs {
		m := &agentsv1.MCPServer{}
		if err := unmarshalMCPServer(d.Spec, m); err != nil {
			return nil, fmt.Errorf("unmarshal mcp server %q: %w", d.ID, err)
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Store) GetMCPServer(ctx context.Context, workspaceID, id string) (*agentsv1.MCPServer, error) {
	var doc configDoc
	err := s.mcpServers.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, id)}).Decode(&doc)
	if err != nil {
		return nil, mapError("mcp server", workspaceID, id, err)
	}
	m := &agentsv1.MCPServer{}
	if err := unmarshalMCPServer(doc.Spec, m); err != nil {
		return nil, fmt.Errorf("unmarshal mcp server %q: %w", id, err)
	}
	return m, nil
}

func (s *Store) CreateMCPServer(ctx context.Context, workspaceID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	clone := proto.Clone(server).(*agentsv1.MCPServer)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetId()), WorkspaceID: workspaceID, Name: clone.GetId(), Spec: spec}
	if _, err := s.mcpServers.InsertOne(ctx, doc); err != nil {
		return nil, mapError("mcp server", workspaceID, clone.GetId(), err)
	}
	return clone, nil
}

func (s *Store) UpdateMCPServer(ctx context.Context, workspaceID string, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	clone := proto.Clone(server).(*agentsv1.MCPServer)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetId()), WorkspaceID: workspaceID, Name: clone.GetId(), Spec: spec}
	res, err := s.mcpServers.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("mcp server", workspaceID, clone.GetId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("mcp server", workspaceID, clone.GetId(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteMCPServer(ctx context.Context, workspaceID, id string) error {
	res, err := s.mcpServers.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, id)})
	if err != nil {
		return mapError("mcp server", workspaceID, id, err)
	}
	if res.DeletedCount == 0 {
		return mapError("mcp server", workspaceID, id, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Global MCP Servers ---

func (s *Store) ListGlobalMCPServers(ctx context.Context) ([]*agentsv1.MCPServer, error) {
	docs, err := listAll(ctx, s.globalMCP)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.MCPServer, 0, len(docs))
	for _, d := range docs {
		m := &agentsv1.MCPServer{}
		if err := unmarshalMCPServer(d.Spec, m); err != nil {
			return nil, fmt.Errorf("unmarshal global mcp server %q: %w", d.ID, err)
		}
		out = append(out, m)
	}
	return out, nil
}

func (s *Store) GetGlobalMCPServer(ctx context.Context, id string) (*agentsv1.MCPServer, error) {
	var doc configDoc
	err := s.globalMCP.FindOne(ctx, bson.M{"_id": id}).Decode(&doc)
	if err != nil {
		return nil, mapError("global mcp server", "", id, err)
	}
	m := &agentsv1.MCPServer{}
	if err := unmarshalMCPServer(doc.Spec, m); err != nil {
		return nil, fmt.Errorf("unmarshal global mcp server %q: %w", id, err)
	}
	return m, nil
}

func (s *Store) CreateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	clone := proto.Clone(server).(*agentsv1.MCPServer)
	clone.WorkspaceId = ""
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: clone.GetId(), Name: clone.GetId(), Spec: spec}
	if _, err := s.globalMCP.InsertOne(ctx, doc); err != nil {
		return nil, mapError("global mcp server", "", clone.GetId(), err)
	}
	return clone, nil
}

func (s *Store) UpdateGlobalMCPServer(ctx context.Context, server *agentsv1.MCPServer) (*agentsv1.MCPServer, error) {
	clone := proto.Clone(server).(*agentsv1.MCPServer)
	clone.WorkspaceId = ""
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: clone.GetId(), Name: clone.GetId(), Spec: spec}
	res, err := s.globalMCP.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("global mcp server", "", clone.GetId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("global mcp server", "", clone.GetId(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteGlobalMCPServer(ctx context.Context, id string) error {
	res, err := s.globalMCP.DeleteOne(ctx, bson.M{"_id": id})
	if err != nil {
		return mapError("global mcp server", "", id, err)
	}
	if res.DeletedCount == 0 {
		return mapError("global mcp server", "", id, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Remote Agents ---

func (s *Store) ListRemoteAgents(ctx context.Context, workspaceID string) ([]*agentsv1.RemoteAgent, error) {
	docs, err := listInWorkspace(ctx, s.remoteAgents, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.RemoteAgent, 0, len(docs))
	for _, d := range docs {
		r := &agentsv1.RemoteAgent{}
		if err := unmarshal(d.Spec, r); err != nil {
			return nil, fmt.Errorf("unmarshal remote agent %q: %w", d.ID, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) ListRemoteAgentsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.RemoteAgent, error) {
	docs, err := listAll(ctx, s.remoteAgents)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.RemoteAgent, 0, len(docs))
	for _, d := range docs {
		r := &agentsv1.RemoteAgent{}
		if err := unmarshal(d.Spec, r); err != nil {
			return nil, fmt.Errorf("unmarshal remote agent %q: %w", d.ID, err)
		}
		out = append(out, r)
	}
	return out, nil
}

func (s *Store) GetRemoteAgent(ctx context.Context, workspaceID, id string) (*agentsv1.RemoteAgent, error) {
	var doc configDoc
	err := s.remoteAgents.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, id)}).Decode(&doc)
	if err != nil {
		return nil, mapError("remote agent", workspaceID, id, err)
	}
	r := &agentsv1.RemoteAgent{}
	if err := unmarshal(doc.Spec, r); err != nil {
		return nil, fmt.Errorf("unmarshal remote agent %q: %w", id, err)
	}
	return r, nil
}

func (s *Store) CreateRemoteAgent(ctx context.Context, workspaceID string, agent *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error) {
	clone := proto.Clone(agent).(*agentsv1.RemoteAgent)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetId()), WorkspaceID: workspaceID, Name: clone.GetId(), Spec: spec}
	if _, err := s.remoteAgents.InsertOne(ctx, doc); err != nil {
		return nil, mapError("remote agent", workspaceID, clone.GetId(), err)
	}
	return clone, nil
}

func (s *Store) UpdateRemoteAgent(ctx context.Context, workspaceID string, agent *agentsv1.RemoteAgent) (*agentsv1.RemoteAgent, error) {
	clone := proto.Clone(agent).(*agentsv1.RemoteAgent)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetId()), WorkspaceID: workspaceID, Name: clone.GetId(), Spec: spec}
	res, err := s.remoteAgents.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("remote agent", workspaceID, clone.GetId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("remote agent", workspaceID, clone.GetId(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteRemoteAgent(ctx context.Context, workspaceID, id string) error {
	res, err := s.remoteAgents.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, id)})
	if err != nil {
		return mapError("remote agent", workspaceID, id, err)
	}
	if res.DeletedCount == 0 {
		return mapError("remote agent", workspaceID, id, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Daemon Configs ---

func (s *Store) ListDaemonRuntimes(ctx context.Context, workspaceID string) ([]*agentsv1.DaemonRuntime, error) {
	docs, err := listInWorkspace(ctx, s.daemonRuntimes, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.DaemonRuntime, 0, len(docs))
	for _, d := range docs {
		daemon := &agentsv1.DaemonRuntime{}
		if err := unmarshal(d.Spec, daemon); err != nil {
			return nil, fmt.Errorf("unmarshal daemon runtime %q: %w", d.ID, err)
		}
		out = append(out, daemon)
	}
	return out, nil
}

func (s *Store) ListDaemonRuntimesAcrossWorkspaces(ctx context.Context) ([]*agentsv1.DaemonRuntime, error) {
	docs, err := listAll(ctx, s.daemonRuntimes)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.DaemonRuntime, 0, len(docs))
	for _, d := range docs {
		daemon := &agentsv1.DaemonRuntime{}
		if err := unmarshal(d.Spec, daemon); err != nil {
			return nil, fmt.Errorf("unmarshal daemon runtime %q: %w", d.ID, err)
		}
		out = append(out, daemon)
	}
	return out, nil
}

func (s *Store) GetDaemonRuntime(ctx context.Context, workspaceID, id string) (*agentsv1.DaemonRuntime, error) {
	var doc configDoc
	err := s.daemonRuntimes.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, id)}).Decode(&doc)
	if err != nil {
		return nil, mapError("daemon runtime", workspaceID, id, err)
	}
	daemon := &agentsv1.DaemonRuntime{}
	if err := unmarshal(doc.Spec, daemon); err != nil {
		return nil, fmt.Errorf("unmarshal daemon runtime %q: %w", id, err)
	}
	return daemon, nil
}

func (s *Store) CreateDaemonRuntime(ctx context.Context, workspaceID string, daemon *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error) {
	clone := proto.Clone(daemon).(*agentsv1.DaemonRuntime)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetId()), WorkspaceID: workspaceID, Name: clone.GetId(), Spec: spec}
	if _, err := s.daemonRuntimes.InsertOne(ctx, doc); err != nil {
		return nil, mapError("daemon runtime", workspaceID, clone.GetId(), err)
	}
	return clone, nil
}

func (s *Store) UpdateDaemonRuntime(ctx context.Context, workspaceID string, daemon *agentsv1.DaemonRuntime) (*agentsv1.DaemonRuntime, error) {
	clone := proto.Clone(daemon).(*agentsv1.DaemonRuntime)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetId()), WorkspaceID: workspaceID, Name: clone.GetId(), Spec: spec}
	res, err := s.daemonRuntimes.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("daemon runtime", workspaceID, clone.GetId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("daemon runtime", workspaceID, clone.GetId(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteDaemonRuntime(ctx context.Context, workspaceID, id string) error {
	res, err := s.daemonRuntimes.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, id)})
	if err != nil {
		return mapError("daemon runtime", workspaceID, id, err)
	}
	if res.DeletedCount == 0 {
		return mapError("daemon runtime", workspaceID, id, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Channels ---

func (s *Store) ListChannels(ctx context.Context, workspaceID string) ([]*agentsv1.AgentChannel, error) {
	docs, err := listInWorkspace(ctx, s.channels, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.AgentChannel, 0, len(docs))
	for _, d := range docs {
		c := &agentsv1.AgentChannel{}
		if err := unmarshal(d.Spec, c); err != nil {
			return nil, fmt.Errorf("unmarshal channel %q: %w", d.ID, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) ListChannelsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.AgentChannel, error) {
	docs, err := listAll(ctx, s.channels)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.AgentChannel, 0, len(docs))
	for _, d := range docs {
		c := &agentsv1.AgentChannel{}
		if err := unmarshal(d.Spec, c); err != nil {
			return nil, fmt.Errorf("unmarshal channel %q: %w", d.ID, err)
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) GetChannel(ctx context.Context, workspaceID, name string) (*agentsv1.AgentChannel, error) {
	var doc configDoc
	err := s.channels.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, name)}).Decode(&doc)
	if err != nil {
		return nil, mapError("channel", workspaceID, name, err)
	}
	c := &agentsv1.AgentChannel{}
	if err := unmarshal(doc.Spec, c); err != nil {
		return nil, fmt.Errorf("unmarshal channel %q: %w", name, err)
	}
	return c, nil
}

func (s *Store) CreateChannel(ctx context.Context, workspaceID string, channel *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error) {
	clone := proto.Clone(channel).(*agentsv1.AgentChannel)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetName()), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec}
	if _, err := s.channels.InsertOne(ctx, doc); err != nil {
		return nil, mapError("channel", workspaceID, clone.GetName(), err)
	}
	return clone, nil
}

func (s *Store) UpdateChannel(ctx context.Context, workspaceID string, channel *agentsv1.AgentChannel) (*agentsv1.AgentChannel, error) {
	clone := proto.Clone(channel).(*agentsv1.AgentChannel)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetName()), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec}
	res, err := s.channels.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("channel", workspaceID, clone.GetName(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("channel", workspaceID, clone.GetName(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteChannel(ctx context.Context, workspaceID, name string) error {
	res, err := s.channels.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, name)})
	if err != nil {
		return mapError("channel", workspaceID, name, err)
	}
	if res.DeletedCount == 0 {
		return mapError("channel", workspaceID, name, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Model Providers ---

func (s *Store) ListModelProviders(ctx context.Context, workspaceID string) ([]*agentsv1.ModelProvider, error) {
	docs, err := listInWorkspace(ctx, s.modelProviders, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.ModelProvider, 0, len(docs))
	for _, d := range docs {
		p := &agentsv1.ModelProvider{}
		if err := unmarshal(d.Spec, p); err != nil {
			return nil, fmt.Errorf("unmarshal model provider %q: %w", d.ID, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) ListModelProvidersAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelProvider, error) {
	docs, err := listAll(ctx, s.modelProviders)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.ModelProvider, 0, len(docs))
	for _, d := range docs {
		p := &agentsv1.ModelProvider{}
		if err := unmarshal(d.Spec, p); err != nil {
			return nil, fmt.Errorf("unmarshal model provider %q: %w", d.ID, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) GetModelProvider(ctx context.Context, workspaceID, name string) (*agentsv1.ModelProvider, error) {
	var doc configDoc
	err := s.modelProviders.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, name)}).Decode(&doc)
	if err != nil {
		return nil, mapError("model provider", workspaceID, name, err)
	}
	p := &agentsv1.ModelProvider{}
	if err := unmarshal(doc.Spec, p); err != nil {
		return nil, fmt.Errorf("unmarshal model provider %q: %w", name, err)
	}
	return p, nil
}

func (s *Store) CreateModelProvider(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error) {
	clone := proto.Clone(provider).(*agentsv1.ModelProvider)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetName()), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec}
	if _, err := s.modelProviders.InsertOne(ctx, doc); err != nil {
		return nil, mapError("model provider", workspaceID, clone.GetName(), err)
	}
	return clone, nil
}

func (s *Store) UpdateModelProvider(ctx context.Context, workspaceID string, provider *agentsv1.ModelProvider) (*agentsv1.ModelProvider, error) {
	clone := proto.Clone(provider).(*agentsv1.ModelProvider)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetName()), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec}
	res, err := s.modelProviders.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("model provider", workspaceID, clone.GetName(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("model provider", workspaceID, clone.GetName(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteModelProvider(ctx context.Context, workspaceID, name string) error {
	res, err := s.modelProviders.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, name)})
	if err != nil {
		return mapError("model provider", workspaceID, name, err)
	}
	if res.DeletedCount == 0 {
		return mapError("model provider", workspaceID, name, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Model Groups ---

func (s *Store) ListModelGroups(ctx context.Context, workspaceID string) ([]*agentsv1.ModelGroup, error) {
	docs, err := listInWorkspace(ctx, s.modelGroups, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.ModelGroup, 0, len(docs))
	for _, d := range docs {
		g := &agentsv1.ModelGroup{}
		if err := unmarshal(d.Spec, g); err != nil {
			return nil, fmt.Errorf("unmarshal model group %q: %w", d.Name, err)
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) ListModelGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.ModelGroup, error) {
	docs, err := listAll(ctx, s.modelGroups)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.ModelGroup, 0, len(docs))
	for _, d := range docs {
		g := &agentsv1.ModelGroup{}
		if err := unmarshal(d.Spec, g); err != nil {
			return nil, fmt.Errorf("unmarshal model group %q: %w", d.Name, err)
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) GetModelGroup(ctx context.Context, workspaceID, groupID string) (*agentsv1.ModelGroup, error) {
	var doc configDoc
	err := s.modelGroups.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, groupID)}).Decode(&doc)
	if err != nil {
		return nil, mapError("model group", workspaceID, groupID, err)
	}
	g := &agentsv1.ModelGroup{}
	if err := unmarshal(doc.Spec, g); err != nil {
		return nil, fmt.Errorf("unmarshal model group %q: %w", groupID, err)
	}
	return g, nil
}

func (s *Store) CreateModelGroup(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error) {
	clone := proto.Clone(group).(*agentsv1.ModelGroup)
	if clone.GetGroupId() == "" {
		clone.GroupId = uuid.NewString()
	}
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetGroupId()), WorkspaceID: workspaceID, Name: clone.GetGroupId(), Spec: spec}
	if _, err := s.modelGroups.InsertOne(ctx, doc); err != nil {
		return nil, mapError("model group", workspaceID, clone.GetGroupId(), err)
	}
	return clone, nil
}

func (s *Store) UpdateModelGroup(ctx context.Context, workspaceID string, group *agentsv1.ModelGroup) (*agentsv1.ModelGroup, error) {
	clone := proto.Clone(group).(*agentsv1.ModelGroup)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetGroupId()), WorkspaceID: workspaceID, Name: clone.GetGroupId(), Spec: spec}
	res, err := s.modelGroups.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("model group", workspaceID, clone.GetGroupId(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("model group", workspaceID, clone.GetGroupId(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteModelGroup(ctx context.Context, workspaceID, groupID string) error {
	res, err := s.modelGroups.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, groupID)})
	if err != nil {
		return mapError("model group", workspaceID, groupID, err)
	}
	if res.DeletedCount == 0 {
		return mapError("model group", workspaceID, groupID, mongo.ErrNoDocuments)
	}
	return nil
}

// --- Notify Groups ---

func (s *Store) ListNotifyGroups(ctx context.Context, workspaceID string) ([]*agentsv1.NotifyGroup, error) {
	docs, err := listInWorkspace(ctx, s.notifyGroups, workspaceID)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.NotifyGroup, 0, len(docs))
	for _, d := range docs {
		g := &agentsv1.NotifyGroup{}
		if err := unmarshal(d.Spec, g); err != nil {
			return nil, fmt.Errorf("unmarshal notify group %q: %w", d.ID, err)
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) ListNotifyGroupsAcrossWorkspaces(ctx context.Context) ([]*agentsv1.NotifyGroup, error) {
	docs, err := listAll(ctx, s.notifyGroups)
	if err != nil {
		return nil, err
	}
	out := make([]*agentsv1.NotifyGroup, 0, len(docs))
	for _, d := range docs {
		g := &agentsv1.NotifyGroup{}
		if err := unmarshal(d.Spec, g); err != nil {
			return nil, fmt.Errorf("unmarshal notify group %q: %w", d.ID, err)
		}
		out = append(out, g)
	}
	return out, nil
}

func (s *Store) GetNotifyGroup(ctx context.Context, workspaceID, name string) (*agentsv1.NotifyGroup, error) {
	var doc configDoc
	err := s.notifyGroups.FindOne(ctx, bson.M{"_id": compositeID(workspaceID, name)}).Decode(&doc)
	if err != nil {
		return nil, mapError("notify group", workspaceID, name, err)
	}
	g := &agentsv1.NotifyGroup{}
	if err := unmarshal(doc.Spec, g); err != nil {
		return nil, fmt.Errorf("unmarshal notify group %q: %w", name, err)
	}
	return g, nil
}

func (s *Store) CreateNotifyGroup(ctx context.Context, workspaceID string, group *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error) {
	clone := proto.Clone(group).(*agentsv1.NotifyGroup)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetName()), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec}
	if _, err := s.notifyGroups.InsertOne(ctx, doc); err != nil {
		return nil, mapError("notify group", workspaceID, clone.GetName(), err)
	}
	return clone, nil
}

func (s *Store) UpdateNotifyGroup(ctx context.Context, workspaceID string, group *agentsv1.NotifyGroup) (*agentsv1.NotifyGroup, error) {
	clone := proto.Clone(group).(*agentsv1.NotifyGroup)
	clone.WorkspaceId = workspaceID
	spec, err := marshal(clone)
	if err != nil {
		return nil, err
	}
	doc := configDoc{ID: compositeID(workspaceID, clone.GetName()), WorkspaceID: workspaceID, Name: clone.GetName(), Spec: spec}
	res, err := s.notifyGroups.ReplaceOne(ctx, bson.M{"_id": doc.ID}, doc)
	if err != nil {
		return nil, mapError("notify group", workspaceID, clone.GetName(), err)
	}
	if res.MatchedCount == 0 {
		return nil, mapError("notify group", workspaceID, clone.GetName(), mongo.ErrNoDocuments)
	}
	return clone, nil
}

func (s *Store) DeleteNotifyGroup(ctx context.Context, workspaceID, name string) error {
	res, err := s.notifyGroups.DeleteOne(ctx, bson.M{"_id": compositeID(workspaceID, name)})
	if err != nil {
		return mapError("notify group", workspaceID, name, err)
	}
	if res.DeletedCount == 0 {
		return mapError("notify group", workspaceID, name, mongo.ErrNoDocuments)
	}
	return nil
}
