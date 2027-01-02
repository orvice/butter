package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/achetronic/adk-utils-go/plugin/langfuse"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type AppConfig struct {
	// Agents, Channels, ModelProviders, ModelGroups, MCPServerConfigs, and RemoteAgents are
	// NOT configuration inputs — they are the flattened runtime snapshot of the
	// persisted configs, rebuilt from the config store on every reload (see
	// app.ConfigStore.SyncToConfig). Anything YAML supplied here would be
	// discarded before the first reader sees it, so the fields are explicitly
	// excluded from unmarshalling. These resources are managed through the
	// Dashboard / RPC services and live in the database.
	Agents           []agentsv1.Agent         `yaml:"-"`
	Channels         []agentsv1.AgentChannel  `yaml:"-"`
	ModelProviders   []agentsv1.ModelProvider `yaml:"-"`
	ModelGroups      []agentsv1.ModelGroup    `yaml:"-"`
	MCPServerConfigs []agentsv1.MCPServer     `yaml:"-"`
	RemoteAgents     []agentsv1.RemoteAgent   `yaml:"-"`

	APIToken         string     `yaml:"apiToken"`
	Auth             AuthConfig `yaml:"auth"`
	SystemAgentModel string     `yaml:"system_agent_model"`
	ChatTitleModel   string     `yaml:"chat_title_model"`

	Langfuse langfuse.Config `yaml:"langfuse"`

	RedisAddr     string `yaml:"redis_addr"`
	RedisPassword string `yaml:"redis_password"`

	HTTP           HTTPConfig        `yaml:"http"`
	Static         StaticConfig      `yaml:"static"`
	Artifact       ArtifactConfig    `yaml:"artifact"`
	AgentFiles     AgentFilesConfig  `yaml:"agent_files"`
	Skills         SkillsConfig      `yaml:"skills"`
	MCPOAuth       MCPOAuthConfig    `yaml:"mcp_oauth"`
	Git            GitConfig         `yaml:"git"`
	AGUI           AGUIConfig        `yaml:"agui"`
	StorageBackend string            `yaml:"storage_backend"` // see Backend
	Postgres       PostgresConfig    `yaml:"postgres"`
	Sessions       SessionsConfig    `yaml:"sessions"`
	Invocations    InvocationsConfig `yaml:"invocations"`
	WorkStation    WorkStationConfig `yaml:"work_station"`
	Plane          PlaneConfig       `yaml:"plane"`
	Outbound       OutboundConfig    `yaml:"outbound"`
}

// The values of storage_backend.
const (
	BackendPostgres = "postgres"
	// BackendMemory forgets everything when the program ends. It is for tests
	// and local development.
	BackendMemory = "memory"
)

// Backend returns the storage backend storage_backend selects: PostgreSQL if it
// is empty.
func (c *AppConfig) Backend() (string, error) {
	switch backend := strings.ToLower(strings.TrimSpace(c.StorageBackend)); backend {
	case "", BackendPostgres:
		return BackendPostgres, nil
	case BackendMemory:
		return BackendMemory, nil
	case "mongo":
		return "", errors.New(`storage_backend "mongo" no longer exists: use "postgres", see docs/postgres.md`)
	default:
		return "", fmt.Errorf("storage_backend %q is neither %q nor %q", c.StorageBackend, BackendPostgres, BackendMemory)
	}
}

// PostgresConfig tunes the pool used when storage_backend is postgres. The
// connection itself (host, credentials, TLS) is configured with butterfly core
// under `store.db.<Store>`.
type PostgresConfig struct {
	// Store is the key under `store.db` to use. Empty means "butter".
	Store string `yaml:"store"`

	// MaxOpenConns caps this process's connections. Zero means 20. Every Pod
	// has its own pool, so keep Pods times this value under the server's
	// max_connections.
	MaxOpenConns int `yaml:"max_open_conns"`

	// MaxIdleConns caps the idle connections kept open. Zero means 10.
	MaxIdleConns int `yaml:"max_idle_conns"`

	// ConnMaxLifetime is how long a connection is reused. Zero means 30m.
	ConnMaxLifetime time.Duration `yaml:"conn_max_lifetime"`
}

func (c PostgresConfig) EffectiveStore() string {
	if name := strings.TrimSpace(c.Store); name != "" {
		return name
	}
	return "butter"
}

func (c PostgresConfig) EffectiveMaxOpenConns() int {
	if c.MaxOpenConns <= 0 {
		return 20
	}
	// The janitor keeps one for itself while some of its tasks use another.
	return max(c.MaxOpenConns, 2)
}

func (c PostgresConfig) EffectiveMaxIdleConns() int {
	if c.MaxIdleConns <= 0 {
		return 10
	}
	return c.MaxIdleConns
}

func (c PostgresConfig) EffectiveConnMaxLifetime() time.Duration {
	if c.ConnMaxLifetime <= 0 {
		return 30 * time.Minute
	}
	return c.ConnMaxLifetime
}

// SessionsConfig applies to conversations when storage_backend is postgres.
type SessionsConfig struct {
	// S3Bucket is the key under `store.s3` for the images and other binary
	// parts of messages. Required: they are not kept in the database.
	S3Bucket string `yaml:"s3_bucket"`

	// KeyPrefix is prepended to every object key. Nothing else may use it.
	KeyPrefix string `yaml:"key_prefix"`

	// RetentionDays is how long a session is kept after its last message. Zero
	// means 90; a negative value keeps sessions forever.
	RetentionDays int `yaml:"retention_days"`
}

// EffectiveRetention returns how long an unused session is kept, or zero to
// keep it forever.
func (c SessionsConfig) EffectiveRetention() time.Duration { return retention(c.RetentionDays) }

// InvocationsConfig applies to the records of agent runs, those of Plane runs
// and their replies included, when storage_backend is postgres.
type InvocationsConfig struct {
	// RetentionDays is how long the record of a run that ended is kept. Zero
	// means 90; a negative value keeps records forever.
	RetentionDays int `yaml:"retention_days"`
}

// EffectiveRetention returns how long a record is kept, or zero to keep it
// forever.
func (c InvocationsConfig) EffectiveRetention() time.Duration { return retention(c.RetentionDays) }

func retention(days int) time.Duration {
	if days == 0 {
		days = 90
	}
	return time.Duration(max(days, 0)) * 24 * time.Hour
}

// PlaneConfig fixes the one Plane provider profile this deployment registers
// Apps against (spec #487, ticket #497).
//
// The origins are operator configuration, not workspace input, so a tenant can
// never redirect Plane credentials or callbacks. Empty fields fall back to
// Plane Cloud only when the profile is the default "cloud" profile; naming
// another profile without origins is a startup error, not a silent default.
type PlaneConfig struct {
	ProfileName    string `yaml:"profile_name"` // default "cloud"
	APIBaseURL     string `yaml:"api_base_url"`
	OAuthBaseURL   string `yaml:"oauth_base_url"`
	WebBaseURL     string `yaml:"web_base_url"`
	Edition        string `yaml:"edition"`         // "cloud" (default) or "selfhosted"
	SchemaVerified bool   `yaml:"schema_verified"` // only after #496 confirms the protocol
}

// WithDefaults fills the Plane Cloud origins for the default profile. It
// leaves a non-Cloud profile untouched so validation can reject it.
func (c PlaneConfig) WithDefaults() PlaneConfig {
	name := strings.TrimSpace(c.ProfileName)
	if name == "" {
		name = "cloud"
	}
	out := c
	out.ProfileName = name
	if name != "cloud" {
		return out
	}
	if strings.TrimSpace(out.APIBaseURL) == "" {
		out.APIBaseURL = "https://api.plane.so"
	}
	if strings.TrimSpace(out.OAuthBaseURL) == "" {
		out.OAuthBaseURL = "https://api.plane.so"
	}
	if strings.TrimSpace(out.WebBaseURL) == "" {
		out.WebBaseURL = "https://app.plane.so"
	}
	if strings.TrimSpace(out.Edition) == "" {
		out.Edition = "cloud"
	}
	return out
}

type WorkStationConfig struct {
	ProviderKind string `yaml:"provider_kind"`
	Host         string `yaml:"host"`
	Profile      string `yaml:"profile"`
}

// ArtifactConfig configures the S3-backed ADK artifact service. Artifacts are
// per-(app, user, session) blobs produced or consumed by agents (e.g. a tool
// returning a generated image, a session-scoped attachment).
//
// Storage is delegated to the S3 client registered with butterfly core under
// `store.s3.<S3Bucket>` (see https://butterfly.orz.ee/stores/s3.html). Keep
// this bucket private — unlike static assets, artifacts are not served from
// a CDN and may contain user-specific or model-generated content.
//
// When S3Bucket is empty the artifact service is disabled and ADK falls back
// to its in-process behavior (artifact writes are no-ops / reads fail).
type ArtifactConfig struct {
	// S3Bucket is the key under `store.s3` to use for artifact storage
	// (e.g. "artifacts"). If empty, the artifact service is disabled.
	S3Bucket string `yaml:"s3_bucket"`

	// KeyPrefix is prepended to every object key (e.g. "artifacts/").
	// Optional. Use it to share a bucket with other workloads.
	KeyPrefix string `yaml:"key_prefix"`
}

// Enabled reports whether artifact storage is configured.
func (a ArtifactConfig) Enabled() bool {
	return a.S3Bucket != ""
}

// AgentFilesConfig configures the workspace-scoped text file spaces that
// agents can mount through the built-in agent_files toolset.
type AgentFilesConfig struct {
	// S3Bucket is the key under `store.s3` to use for file contents. Required
	// when storage_backend is postgres, which holds only the metadata. The memory
	// backend keeps contents in memory.
	S3Bucket string `yaml:"s3_bucket"`

	// KeyPrefix is prepended to every object key.
	KeyPrefix string `yaml:"key_prefix"`

	// MaxFileBytes caps one text file write. 0 means use the default 256 KiB.
	MaxFileBytes int64 `yaml:"max_file_bytes"`
}

func (a AgentFilesConfig) EffectiveMaxFileBytes() int64 {
	if a.MaxFileBytes <= 0 {
		return 256 * 1024
	}
	return a.MaxFileBytes
}

// SkillsConfig configures the workspace-scoped Skills that agents attach
// through the built-in skill toolset. The database holds the metadata, S3 the
// SKILL.md bodies (ADR 0004).
type SkillsConfig struct {
	// S3Bucket is the key under `store.s3` to use for SKILL.md bodies. Required
	// when storage_backend is postgres. The memory backend keeps them in memory.
	S3Bucket string `yaml:"s3_bucket"`

	// KeyPrefix is prepended to every object key:
	// <key_prefix>/<workspace_id>/<skill_name>/SKILL.md for the document,
	// <key_prefix>/<workspace_id>/<skill_name>/<resource_path> for resources.
	KeyPrefix string `yaml:"key_prefix"`

	// MaxSkillMDBytes caps one SKILL.md write. 0 means use the default 256 KiB.
	MaxSkillMDBytes int64 `yaml:"max_skill_md_bytes"`

	// MaxResourcesPerSkill caps the number of resource files attached to one
	// skill. 0 means use the default of 100. The per-resource size cap is
	// fixed at 10 MiB (aligned with ADK's read limit) and not configurable.
	MaxResourcesPerSkill int `yaml:"max_resources_per_skill"`
}

func (s SkillsConfig) EffectiveMaxSkillMDBytes() int64 {
	if s.MaxSkillMDBytes <= 0 {
		return 256 * 1024
	}
	return s.MaxSkillMDBytes
}

func (s SkillsConfig) EffectiveMaxResourcesPerSkill() int {
	if s.MaxResourcesPerSkill <= 0 {
		return 100
	}
	return s.MaxResourcesPerSkill
}

// MCPOAuthConfig controls the browser-based OAuth2 flow used for protected
// remote MCP servers. Token material is always persisted server-side.
type MCPOAuthConfig struct {
	// CallbackBaseURL is the externally reachable base URL for this service, unless
	// an admin set one in the dashboard (internal/publicurl).
	// The OAuth redirect URI is built as:
	//   <callback_base_url>/api/mcp/oauth/callback
	CallbackBaseURL string `yaml:"callback_base_url"`

	// DashboardBaseURL is where the dashboard is, unless an admin set that in the
	// dashboard (internal/publicurl). Browsers are sent there after the callbacks
	// of MCP servers, Linear and Plane, and links from Linear lead there.
	DashboardBaseURL string `yaml:"dashboard_base_url"`

	// EncryptionKey protects stored token material. It may be raw 32-byte text,
	// hex-encoded bytes, or base64-encoded bytes. Without it, the master key of the
	// database does (internal/repo/cryptokey).
	EncryptionKey string `yaml:"encryption_key"`

	// AllowInsecureHTTP permits non-localhost HTTP OAuth endpoints. It is
	// intended for development only; HTTPS is required otherwise.
	AllowInsecureHTTP bool `yaml:"allow_insecure_http"`
}

// OutboundConfig says where Butter may connect to on behalf of a workspace.
type OutboundConfig struct {
	// Allow lists what the addresses users enter (of models, MCP servers, remote
	// agents, ButterBoxes, mem0 servers, webhooks) may point to besides public
	// addresses: IP addresses, networks such as 10.1.0.0/16, host names, and
	// *.domain for every name below it. See internal/netguard.
	Allow []string `yaml:"allow"`
}

// GitConfig configures workspace repository bindings (issue #214).
type GitConfig struct {
	// EncryptionKey protects stored repository PATs. It may be raw 32-byte
	// text, hex-encoded bytes, or base64-encoded bytes. When empty, binding
	// credentials cannot be set or validated.
	EncryptionKey string `yaml:"encryption_key"`

	// MaxFileBytes caps one Markdown blob cached during repository sync.
	// Zero uses the default 256 KiB.
	MaxFileBytes int64 `yaml:"max_file_bytes"`

	// MaxWorkspaceCacheBytes caps total Markdown content in one workspace
	// snapshot. Zero uses the default 20 MiB.
	MaxWorkspaceCacheBytes int64 `yaml:"max_workspace_cache_bytes"`

	// WebhookBaseURL is the externally reachable base URL for webhook
	// callbacks, unless an admin set one in the dashboard (internal/publicurl). The callback URL is <webhook_base_url>/api/webhooks/repository/<workspace_id>.
	WebhookBaseURL string `yaml:"webhook_base_url"`

	// ReconcileInterval is how often the background reconciler checks all
	// repository bindings for drift. Zero uses the default of 5 minutes.
	ReconcileInterval time.Duration `yaml:"reconcile_interval"`
}

func (g GitConfig) EffectiveMaxFileBytes() int64 {
	if g.MaxFileBytes <= 0 {
		return 256 * 1024
	}
	return g.MaxFileBytes
}

func (g GitConfig) EffectiveMaxWorkspaceCacheBytes() int64 {
	if g.MaxWorkspaceCacheBytes <= 0 {
		return 20 * 1024 * 1024
	}
	return g.MaxWorkspaceCacheBytes
}

func (g GitConfig) EffectiveReconcileInterval() time.Duration {
	if g.ReconcileInterval <= 0 {
		return 5 * time.Minute
	}
	return g.ReconcileInterval
}

type HTTPConfig struct {
	Greeting string `yaml:"greeting"`
}

// StaticConfig configures how user-uploaded static assets (avatars, etc.)
// are stored and served.
//
// Storage is delegated to the S3 client registered with butterfly core under
// `store.s3.<S3Bucket>` (see https://butterfly.orz.ee/stores/s3.html).
// When CDNBaseURL is set, public URLs returned to clients use that base
// instead of pointing at S3 directly — this is how a CDN (e.g. CloudFront,
// Cloudflare R2 custom domain, MinIO behind nginx) is wired in.
type StaticConfig struct {
	// S3Bucket is the key under `store.s3` to use for uploads (e.g. "assets").
	// If empty, upload endpoints are disabled.
	S3Bucket string `yaml:"s3_bucket"`

	// KeyPrefix is prepended to every object key (e.g. "butter/" or "prod/").
	// Optional. Helps when multiple apps share one bucket.
	KeyPrefix string `yaml:"key_prefix"`

	// CDNBaseURL is the public base URL prepended to object keys when
	// returning URLs to clients (e.g. "https://cdn.example.com").
	// If empty, URLs fall back to the configured S3 PublicBaseURL or to
	// "s3://<bucket>/<key>" as a last resort.
	CDNBaseURL string `yaml:"cdn_base_url"`

	// PublicBaseURL is an optional non-CDN public URL for the bucket
	// (e.g. "https://s3.amazonaws.com/my-bucket"). Used only when
	// CDNBaseURL is empty.
	PublicBaseURL string `yaml:"public_base_url"`

	// MaxUploadBytes caps a single upload. 0 means use the default (5 MiB).
	MaxUploadBytes int64 `yaml:"max_upload_bytes"`
}

// EffectiveMaxUploadBytes returns the upload size limit in bytes.
func (s StaticConfig) EffectiveMaxUploadBytes() int64 {
	if s.MaxUploadBytes <= 0 {
		return 5 * 1024 * 1024
	}
	return s.MaxUploadBytes
}

// PublicURL builds a public URL for the given object key honoring
// CDNBaseURL > PublicBaseURL > s3://<bucket>/<key> fallback.
func (s StaticConfig) PublicURL(key string) string {
	base := s.CDNBaseURL
	if base == "" {
		base = s.PublicBaseURL
	}
	if base == "" {
		return "s3://" + s.S3Bucket + "/" + key
	}
	// Trim trailing slash on base and leading slash on key for a clean join.
	for len(base) > 0 && base[len(base)-1] == '/' {
		base = base[:len(base)-1]
	}
	for len(key) > 0 && key[0] == '/' {
		key = key[1:]
	}
	return base + "/" + key
}

type AuthConfig struct {
	InitialAdminUsername string        `yaml:"initial_admin_username"`
	InitialAdminPassword string        `yaml:"initial_admin_password"`
	SessionTTL           time.Duration `yaml:"session_ttl"`
	// AllowUnauthenticated lets the AuthMiddleware grant admin to every
	// request when no api_token, auth repo, or api-token repo is wired.
	// Intended for local development only — production deployments must
	// leave this false so a misconfigured bootstrap fails closed instead of
	// silently exposing all data.
	AllowUnauthenticated bool                           `yaml:"allow_unauthenticated"`
	OAuthProviders       map[string]OAuthProviderConfig `yaml:"oauth_providers"`
	// OAuthSignupEmails is who may create an account by signing in through an
	// OAuth provider: an address ("ann@example.com"), a domain ("@example.com"),
	// or "*" for anyone. It is matched against the addresses the provider has
	// verified. Empty (the default) lets nobody in who has no account yet.
	// Existing accounts are not affected; an admin disables those.
	OAuthSignupEmails []string `yaml:"oauth_signup_emails"`
	// NativeReturnURIs is the exact set of return URIs native (mobile) Apps
	// may use to sign in through an OAuth provider, e.g.
	// "ee.orz.butter:/oauth/callback". Empty (the default) disables native
	// OAuth sign-in; web sign-in is unaffected. Entries must be absolute URIs
	// without userinfo, query or fragment; invalid entries are ignored.
	NativeReturnURIs []string `yaml:"native_return_uris"`
}

// ValidOAuthSignupEmail reports whether entry can be in
// auth.oauth_signup_emails.
func ValidOAuthSignupEmail(entry string) bool {
	_, domain, found := strings.Cut(entry, "@")
	return entry == "*" || found && domain != "" && !strings.ContainsAny(domain, "@*") && !strings.ContainsAny(entry, " \t")
}

// ValidNativeReturnURI reports why uri cannot be an allow-listed native
// return URI, or nil. The check is deliberately strict: the server appends
// its own query, and a return URI is where a one-time handoff code is sent.
func ValidNativeReturnURI(uri string) error {
	u, err := url.Parse(uri)
	if err != nil {
		return fmt.Errorf("invalid URI: %w", err)
	}
	switch {
	case u.Scheme == "":
		return errors.New("must be an absolute URI with a scheme")
	case u.User != nil:
		return errors.New("must not contain userinfo")
	case u.RawQuery != "" || u.ForceQuery:
		return errors.New("must not contain a query")
	case u.Fragment != "" || strings.Contains(uri, "#"):
		return errors.New("must not contain a fragment")
	case u.Opaque != "":
		return errors.New("must have a path, as in scheme:/path")
	case (u.Scheme == "http" || u.Scheme == "https") && u.Host == "":
		return errors.New("an http(s) URI needs a host")
	}
	return nil
}

// OAuthProviderConfig holds the client credentials and OAuth endpoints for a
// single third-party login provider. Only providers whose ClientID and
// ClientSecret are set are exposed via ListOAuthProviders; the rest are
// effectively disabled.
type OAuthProviderConfig struct {
	ClientID     string   `yaml:"client_id"`
	ClientSecret string   `yaml:"client_secret"`
	RedirectURL  string   `yaml:"redirect_url"`
	Scopes       []string `yaml:"scopes"`
	// DisplayName is shown on the login page (e.g. "GitHub"). Defaults to a
	// titlecase version of the provider key when empty.
	DisplayName string `yaml:"display_name"`
}

// Enabled reports whether the provider has the minimum credentials needed
// to participate in the OAuth flow.
func (c OAuthProviderConfig) Enabled() bool {
	return c.ClientID != "" && c.ClientSecret != ""
}

func (c AuthConfig) EffectiveSessionTTL() time.Duration {
	if c.SessionTTL <= 0 {
		return 7 * 24 * time.Hour
	}
	return c.SessionTTL
}

// AGUIConfig configures the AG-UI endpoint.
type AGUIConfig struct {
	// MaxRunDuration bounds how long a Detached Run may execute (ADR-0016
	// decision 3). A run exceeding it is cancelled and recorded FAILED.
	// Zero uses the default of 30 minutes. Runs without the opt-in end with
	// their request instead.
	MaxRunDuration time.Duration `yaml:"max_run_duration"`
}

// EffectiveMaxRunDuration returns the configured max duration or the default.
func (c AGUIConfig) EffectiveMaxRunDuration() time.Duration {
	if c.MaxRunDuration <= 0 {
		return 30 * time.Minute
	}
	return c.MaxRunDuration
}

func (c *AppConfig) Print() {}
