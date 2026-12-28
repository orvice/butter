package plane

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"

	"go.orx.me/apps/butter/internal/planeapi"
	cryptokeymem "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	planemem "go.orx.me/apps/butter/internal/repo/plane/memory"
	installationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	installationmem "go.orx.me/apps/butter/internal/repo/planeinstallation/memory"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

type tokenFixture struct {
	t             *testing.T
	apps          *planemem.Store
	installations *installationmem.Store
	keyring       *secretbox.Keyring
	server        *httptest.Server
	// answer runs before a request for a token is answered. It may answer it.
	answer func(http.ResponseWriter) (done bool)

	mu       sync.Mutex
	requests int
}

func newTokenFixture(t *testing.T) *tokenFixture {
	f := &tokenFixture{t: t, apps: planemem.New(), installations: installationmem.New(), keyring: secretbox.NewKeyring(cryptokeymem.New())}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id, secret, _ := r.BasicAuth(); id != "client" || secret != "secret" || r.FormValue("app_installation_id") != "plane-installation" {
			t.Errorf("request by %q with %q for %q", id, secret, r.FormValue("app_installation_id"))
		}
		f.mu.Lock()
		f.requests++
		n := f.requests
		f.mu.Unlock()
		if f.answer != nil && f.answer(w) {
			return
		}
		fmt.Fprintf(w, `{"access_token": "token-%d", "expires_in": 3600}`, n)
	}))
	t.Cleanup(f.server.Close)
	secret, keyID, err := f.keyring.Encrypt(t.Context(), []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.apps.CreateApp(t.Context(), "ws", &agentsv1.PlaneApp{Id: "app", WorkspaceId: "ws", ClientId: "client"},
		planerepo.AppCredentials{ClientSecret: planerepo.Credential{Ciphertext: secret, KeyID: keyID}}); err != nil {
		t.Fatal(err)
	}
	return f
}

// install stores the installation with a token that lasts for left.
func (f *tokenFixture) install(token string, left time.Duration) {
	f.t.Helper()
	_, err := f.installations.Upsert(context.Background(), "ws", "app", &agentsv1.PlaneInstallation{
		AppId: "app", PlaneWorkspaceId: "plane-ws", AppInstallationId: "plane-installation", Status: "installed", CredentialState: "valid",
	}, installationrepo.Tokens{AccessToken: token, ExpiresAt: time.Now().Add(left)})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f *tokenFixture) pod(guard sessionguard.Guard) *InstallationTokenSource {
	return &InstallationTokenSource{
		Apps: f.apps, Installations: f.installations, Keyring: f.keyring, Guard: guard,
		Client: planeapi.NewClient(f.server.Client(), planeapi.Profile{OAuthURL: f.server.URL, APIBaseURL: f.server.URL}),
	}
}

type tokenMethod = func(ctx context.Context, workspaceID, appID, installationID string) (string, error)

func (f *tokenFixture) want(method tokenMethod, want string) {
	f.t.Helper()
	got, err := method(f.t.Context(), "ws", "app", "plane-installation")
	if want == "" && !errors.Is(err, ErrTokenUnavailable) || want != "" && err != nil || got != want {
		f.t.Errorf("got %q, %v, want %q", got, err, want)
	}
}

func TestOneOfManyPodsRequestsAPlaneToken(t *testing.T) {
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		t.Skip("REDIS_ADDR is required for the Redis refresh lease")
	}
	prefix := "butter:test:plane:" + uuid.NewString() + ":"
	for name, start := range map[string]struct {
		left   time.Duration
		method func(*InstallationTokenSource) tokenMethod
	}{
		"expired":  {-time.Minute, func(s *InstallationTokenSource) tokenMethod { return s.Token }},
		"rejected": {time.Hour, func(s *InstallationTokenSource) tokenMethod { return s.ForceRefresh }},
	} {
		t.Run(name, func(t *testing.T) {
			f := newTokenFixture(t)
			f.install("old", start.left)
			f.answer = func(http.ResponseWriter) bool { time.Sleep(150 * time.Millisecond); return false }
			tokens := map[string]int{}
			var mu sync.Mutex
			var wg sync.WaitGroup
			for range 3 {
				rdb := redis.NewClient(&redis.Options{Addr: addr})
				t.Cleanup(func() { _ = rdb.Close() })
				pod := f.pod(sessionguard.NewRedis(rdb, uuid.NewString(), prefix, 5*time.Second))
				for range 3 {
					wg.Go(func() {
						token, err := start.method(pod)(t.Context(), "ws", "app", "plane-installation")
						if err != nil {
							t.Error(err)
						}
						mu.Lock()
						defer mu.Unlock()
						tokens[token]++
					})
				}
			}
			wg.Wait()
			if tokens["token-1"] != 9 || f.requests != 1 {
				t.Errorf("tokens %v after %d requests, want token-1 nine times after one", tokens, f.requests)
			}
		})
	}
}

// lateGuard grants the lease after something else happened.
type lateGuard struct{ first func() }

func (g lateGuard) Acquire(ctx context.Context, _ string) (context.Context, func(), bool, error) {
	g.first()
	return ctx, func() {}, true, nil
}

func TestPlaneTokenStoredBeforeTheLeaseIsUsed(t *testing.T) {
	f := newTokenFixture(t)
	other := f.pod(sessionguard.NewMemory())
	late := f.pod(lateGuard{func() { f.want(other.Token, "token-1") }})
	f.install("old", -time.Minute)
	f.want(late.Token, "token-1")
	if f.requests != 1 {
		t.Errorf("%d requests, want 1", f.requests)
	}
}

func TestPlaneTokenIsReplacedBeforeItExpires(t *testing.T) {
	f := newTokenFixture(t)
	source := f.pod(sessionguard.NewMemory())
	f.install("old", time.Hour)
	f.want(source.Token, "old")
	f.install("old", 4*time.Minute)
	f.want(source.Token, "token-1")
	f.want(source.Token, "token-1")
	f.want(source.ForceRefresh, "token-2")
	f.want(source.Token, "token-2")
}

func TestPlaneTokenStaysInUseUntilItExpires(t *testing.T) {
	f := newTokenFixture(t)
	guard := sessionguard.NewMemory()
	source := f.pod(guard)
	f.install("old", time.Minute)

	_, release, _, _ := guard.Acquire(t.Context(), "ws:app:plane-installation")
	f.want(source.Token, "old") // while another caller requests a new one
	release()

	f.answer = func(w http.ResponseWriter) bool { w.WriteHeader(http.StatusBadGateway); return true }
	f.want(source.Token, "old")
	f.want(source.ForceRefresh, "") // Plane rejected it, so it is no use
	f.install("old", -time.Minute)
	f.want(source.Token, "")
	f.answer = nil
	f.want(source.Token, fmt.Sprint("token-", f.requests+1))
}

func TestPlaneInstalledAgainDuringARequest(t *testing.T) {
	f := newTokenFixture(t)
	f.install("old", -time.Minute)
	f.answer = func(http.ResponseWriter) bool { f.install("new", time.Hour); return false }
	source := f.pod(sessionguard.NewMemory())
	f.want(source.Token, "new")
	f.answer = nil
	f.want(source.Token, "new")
}

func TestPlaneTokenOfAnUnusableInstallation(t *testing.T) {
	f := newTokenFixture(t)
	f.install("old", time.Hour)
	source := f.pod(sessionguard.NewMemory())
	if _, err := source.Token(t.Context(), "other", "app", "plane-installation"); !errors.Is(err, ErrTokenUnavailable) {
		t.Errorf("from another workspace: %v", err)
	}
	for _, change := range []*agentsv1.PlaneInstallation{{Status: "uninstalled", CredentialState: "valid"}, {Status: "installed", CredentialState: "invalid"}} {
		change.AppId, change.PlaneWorkspaceId, change.AppInstallationId = "app", "plane-ws", "plane-installation"
		if _, err := f.installations.Upsert(t.Context(), "ws", "app", change, installationrepo.Tokens{AccessToken: "old", ExpiresAt: time.Now().Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		f.want(source.Token, "")
	}
}

func TestPlaneRejectsATokenBeforeItExpires(t *testing.T) {
	f := newTokenFixture(t)
	f.install("old", time.Hour)
	var used []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.Header.Get("Authorization")
		used = append(used, token)
		if token != "Bearer token-1" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, `{"id": "activity"}`)
	}))
	defer api.Close()
	source := f.pod(sessionguard.NewMemory())
	client := NewActivityHTTPClient(api.URL, api.Client(), source.Token, source.ForceRefresh)
	reply := ActivityRequest{WorkspaceID: "ws", AppID: "app", InstallationID: "plane-installation", WorkspaceSlug: "slug", RunID: "run", Type: ActivityResponse, Body: "reply"}

	if result, err := client.CreateActivity(t.Context(), reply); err != nil || result.ID != "activity" {
		t.Errorf("CreateActivity = %+v, %v", result, err)
	}
	if want := []string{"Bearer old", "Bearer token-1"}; !slices.Equal(used, want) {
		t.Errorf("tokens used: %q, want %q", used, want)
	}

	// Without another token, the caller learns of the rejection.
	f.install("old", time.Hour)
	f.answer = func(w http.ResponseWriter) bool { w.WriteHeader(http.StatusBadGateway); return true }
	used = nil
	_, err := client.CreateActivity(t.Context(), reply)
	var rejected *activityError
	if !errors.As(err, &rejected) || rejected.status != http.StatusUnauthorized || rejected.DeliveryStatus() != DeliveryPermanentFailure || len(used) != 1 {
		t.Errorf("CreateActivity: %v after %q, want the rejection after one attempt", err, used)
	}
}
