package service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/objectstore"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/avatar"
	avatarmemory "go.orx.me/apps/butter/internal/repo/avatar/memory"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func TestNewUploadServiceDisabledWhenBucketEmpty(t *testing.T) {
	t.Parallel()
	if got := NewUploadService(config.StaticConfig{}); got != nil {
		t.Fatalf("expected nil service when S3Bucket empty, got %#v", got)
	}
}

func TestUploadServiceEnabled(t *testing.T) {
	t.Parallel()
	s := NewUploadService(config.StaticConfig{S3Bucket: "assets"})
	if !s.Enabled() {
		t.Fatal("expected service to be enabled")
	}
}

// TestNewUploadServiceLazyPicksUpConfigAfterConstruction guards the fix for
// the bug where the upload service was constructed with a zero-value
// StaticConfig (because route setup runs before YAML load) and never
// became enabled. The lazy provider must observe later mutations.
func TestNewUploadServiceLazyPicksUpConfigAfterConstruction(t *testing.T) {
	t.Parallel()
	var cfg config.StaticConfig
	s := NewUploadServiceLazy(func() config.StaticConfig { return cfg })
	if s == nil {
		t.Fatal("NewUploadServiceLazy should not return nil for a non-nil provider")
	}
	if s.Enabled() {
		t.Fatal("expected service disabled while bucket is empty")
	}
	cfg.S3Bucket = "assets"
	if !s.Enabled() {
		t.Fatal("expected service enabled after bucket is set")
	}
	if got := s.PublicURL("k"); got != "s3://assets/k" {
		t.Fatalf("PublicURL reflects updated config; got %q", got)
	}
}

func TestNewUploadServiceLazyNilProviderReturnsNil(t *testing.T) {
	t.Parallel()
	if s := NewUploadServiceLazy(nil); s != nil {
		t.Fatalf("expected nil, got %#v", s)
	}
}

func TestStaticConfigPublicURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  config.StaticConfig
		key  string
		want string
	}{
		{
			name: "cdn wins over public base",
			cfg:  config.StaticConfig{S3Bucket: "b", CDNBaseURL: "https://cdn.example.com/", PublicBaseURL: "https://s3.example.com"},
			key:  "/avatars/u/1.png",
			want: "https://cdn.example.com/avatars/u/1.png",
		},
		{
			name: "public base when no cdn",
			cfg:  config.StaticConfig{S3Bucket: "b", PublicBaseURL: "https://s3.example.com/b"},
			key:  "static/site.css",
			want: "https://s3.example.com/b/static/site.css",
		},
		{
			name: "fallback to s3 scheme",
			cfg:  config.StaticConfig{S3Bucket: "my-bucket"},
			key:  "foo/bar",
			want: "s3://my-bucket/foo/bar",
		},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := tc.cfg.PublicURL(tc.key)
			if got != tc.want {
				t.Fatalf("PublicURL(%q) = %q, want %q", tc.key, got, tc.want)
			}
		})
	}
}

func TestBuildAvatarKeyShape(t *testing.T) {
	t.Parallel()
	cfg := config.StaticConfig{S3Bucket: "assets", KeyPrefix: "butter"}
	s := NewUploadService(cfg)
	key := s.buildAvatarKey(cfg, "user", "u-123", ".png")
	if !strings.HasPrefix(key, "butter/avatars/user/u-123/") {
		t.Fatalf("unexpected key prefix: %q", key)
	}
	if !strings.HasSuffix(key, ".png") {
		t.Fatalf("expected .png suffix, got %q", key)
	}
}

// directory knows the agents and users that show avatars.
type directory struct {
	agents []*agentsv1.Agent
	users  map[string]*agentsv1.User
	err    error
}

func (d *directory) ListAgents(_ context.Context, workspaceID string) ([]*agentsv1.Agent, error) {
	if workspaceID != "ws" {
		return nil, nil
	}
	return d.agents, d.err
}

func (d *directory) GetUser(_ context.Context, id string) (*agentsv1.User, error) {
	if user, ok := d.users[id]; ok {
		return user, nil
	}
	return nil, auth.ErrUserNotFound
}

func TestUploadAvatarKeepsThoseInUse(t *testing.T) {
	t.Parallel()
	objects := objectstore.NewMemory()
	known := &directory{users: map[string]*agentsv1.User{"ann": {}}}
	s := NewUploadService(config.StaticConfig{S3Bucket: "assets", CDNBaseURL: "https://cdn.example.com"})
	s.SetAvatars(avatarmemory.New(objects), known, known)
	upload := func(owner avatar.Owner) *UploadResult {
		t.Helper()
		res, err := s.UploadAvatar(t.Context(), owner, "kind", "id", "image/png", strings.NewReader("image"))
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	ws, ann := avatar.Owner{WorkspaceID: "ws"}, avatar.Owner{UserID: "ann"}
	icon, other, deleted, picture := upload(ws), upload(ws), upload(ws), upload(ann)
	known.agents = []*agentsv1.Agent{
		{Metadata: map[string]string{"icon_url": icon.URL}},
		{Metadata: map[string]string{"avatar_url": other.URL, "note": "x"}},
		{Metadata: map[string]string{"icon_url": deleted.URL}, LifecycleStatus: agentsv1.AgentLifecycleStatus_AGENT_LIFECYCLE_STATUS_DELETED},
		{},
	}
	known.users["ann"].AvatarUrl = picture.URL
	for range 2 * avatar.UnusedKept {
		upload(ws)
		upload(ann)
		upload(avatar.Owner{UserID: "nobody"})
	}
	for _, res := range []*UploadResult{icon, other, deleted, picture} {
		if data, err := objects.Get(t.Context(), res.Key); err != nil || string(data) != "image" {
			t.Errorf("%s: %q, %v", res.Key, data, err)
		}
	}
	if want := 4 + 3*avatar.UnusedKept; objects.Len() != want {
		t.Errorf("there are %d avatars, want %d", objects.Len(), want)
	}

	// Without knowing what is in use nothing may be given up.
	known.err = errors.New("the database is out of reach")
	before := objects.Len()
	if _, err := s.UploadAvatar(t.Context(), ws, "agent", "id", "image/png", strings.NewReader("image")); !errors.Is(err, known.err) {
		t.Errorf("UploadAvatar = %v", err)
	}
	if objects.Len() != before {
		t.Error("the upload was stored, or others were deleted")
	}
}

// An avatar is a public object, so it must not say where the photo was taken.
func TestUploadAvatarRemovesWhereThePhotoWasTaken(t *testing.T) {
	t.Parallel()
	objects := objectstore.NewMemory()
	known := &directory{users: map[string]*agentsv1.User{"ann": {}}}
	s := NewUploadService(config.StaticConfig{S3Bucket: "assets"})
	s.SetAvatars(avatarmemory.New(objects), known, known)
	plain := "\xff\xd8\xff\xda\x00\x02pixels\xff\xd9"
	photo := "\xff\xd8\xff\xe1\x00\x0fExif\x00\x00 52.3 N" + plain[2:]
	res, err := s.UploadAvatar(t.Context(), avatar.Owner{UserID: "ann"}, "user", "ann", "image/jpeg", strings.NewReader(photo))
	if err != nil {
		t.Fatal(err)
	}
	if data, err := objects.Get(t.Context(), res.Key); err != nil || string(data) != plain || res.Size != int64(len(plain)) {
		t.Errorf("stored %q, size %d, %v", data, res.Size, err)
	}
}

func TestSanitizePathComponent(t *testing.T) {
	t.Parallel()
	if got := sanitizePathComponent("foo/bar baz"); got != "foo_bar_baz" {
		t.Fatalf("unexpected sanitize result: %q", got)
	}
}

func TestReadAtMostRejectsTooLarge(t *testing.T) {
	t.Parallel()
	r := strings.NewReader(strings.Repeat("a", 11))
	if _, err := readAtMost(r, 10); err == nil {
		t.Fatal("expected too-large error")
	}
}

func TestReadAtMostAcceptsAtLimit(t *testing.T) {
	t.Parallel()
	r := strings.NewReader(strings.Repeat("a", 10))
	buf, err := readAtMost(r, 10)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(buf) != 10 {
		t.Fatalf("expected 10 bytes, got %d", len(buf))
	}
}
