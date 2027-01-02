package mcpoauth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/publicurl"
	"go.orx.me/apps/butter/internal/repo/cryptokey"
	cryptokeymemory "go.orx.me/apps/butter/internal/repo/cryptokey/memory"
	repo "go.orx.me/apps/butter/internal/repo/mcpoauth"
	"go.orx.me/apps/butter/internal/secretbox"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// testKeys seal with the key that the configuration of these tests has.
var testKeys = Config{EncryptionKey: testKey}.keys()

const otherKey = "ffffffffffffffffffffffffffffffff"

// A user authorizes a server without mcp_oauth.encryption_key. The callback, and
// the refresh, happen at Pods that have not seen the key of the database yet.
func TestWithoutAConfiguredKey(t *testing.T) {
	f := newFlowFixture(t)
	masterKeys := cryptokeymemory.New()
	flows := &recorder{FlowStore: NewMemoryFlowStore()}
	pod := func() (*Service, *Resolver) {
		cfg := Config{Keyring: secretbox.NewKeyring(masterKeys)}
		config := func() Config { return cfg }
		s := NewService(f.store, flows, config)
		s.SetBaseURLs(publicurl.Fixed("http://127.0.0.1:8080"), publicurl.Fixed(""))
		return s, NewResolver(f.store, config)
	}
	first, _ := pod()
	_, state := f.start(first)
	second, _ := pod()
	done, err := second.CompleteByState(t.Context(), state, "code")
	if err != nil {
		t.Fatal(err)
	}
	conn := done.Connection
	for what, sealed := range map[string]string{"flow": flows.sealed, "token": conn.EncryptedToken, "client secret": conn.EncryptedClientSecret} {
		if sealed == "" || strings.Contains(sealed, "access-1") || strings.Contains(sealed, "client-secret") {
			t.Errorf("the %s is stored as %q", what, sealed)
		}
	}
	home := newTarget(t)
	conn.ServerAddress = home.URL
	expire(t, f, conn, Config{Keyring: secretbox.NewKeyring(masterKeys)}.keys())
	_, resolver := pod()
	if token, err := resolver.tokenSource(t.Context(), f.at(home.URL)).Bearer(t.Context()); err != nil || token != "access-1" {
		t.Errorf("Bearer = %q, %v", token, err)
	}
	if got := f.secrets[len(f.secrets)-1]; len(f.secrets) != 2 || got != "client-secret" {
		t.Errorf("%d requests, the refresh with the secret %q", len(f.secrets), got)
	}
}

// expire stores conn with a token that has to be refreshed.
func expire(t *testing.T, f *flowFixture, conn *repo.Connection, k keys) {
	t.Helper()
	var err error
	if conn.EncryptedToken, err = k.sealToken(t.Context(), TokenPayload{AccessToken: "old", RefreshToken: "refresh-1", Expiry: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Save(t.Context(), conn); err != nil {
		t.Fatal(err)
	}
}

// What the key of the database sealed stays readable when a key is configured,
// and moves to that one with the next refresh. The other way round it is gone.
func TestTheConfiguredKeyComesAndGoes(t *testing.T) {
	f := newFlowFixture(t)
	home := newTarget(t)
	srv := f.at(home.URL)
	without := Config{Keyring: secretbox.NewKeyring(cryptokeymemory.New())}
	with := without
	with.EncryptionKey = testKey
	use := func(cfg Config) (string, error) {
		return NewResolver(f.store, func() Config { return cfg }).tokenSource(t.Context(), srv).Bearer(t.Context())
	}
	status := func(cfg Config) agentsv1.MCPOAuthConnectionState {
		conn, err := NewService(f.store, NewMemoryFlowStore(), func() Config { return cfg }).Status(t.Context(), "ws", srv)
		if err != nil {
			t.Fatal(err)
		}
		return conn.State
	}
	secret, err := without.keys().seal(t.Context(), []byte("client-secret"))
	if err != nil {
		t.Fatal(err)
	}
	expire(t, f, &repo.Connection{
		WorkspaceID: "ws", ServerID: "srv", ServerAddress: home.URL, State: connected, ClientID: "client", TokenURL: f.server.URL, EncryptedClientSecret: secret,
	}, without.keys())

	if token, err := use(with); err != nil || token != "access-1" || status(with) != connected {
		t.Fatalf("with a key that was added: %q, %v", token, err)
	}
	conn, err := f.store.Get(t.Context(), "ws", "srv")
	if err != nil {
		t.Fatal(err)
	}
	for _, sealed := range []string{conn.EncryptedToken, conn.EncryptedClientSecret} {
		// As a version without the other key reads it.
		cipher, err := secretbox.NewCipher(testKey)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := cipher.Decrypt(sealed); err != nil {
			t.Errorf("the refresh did not seal it with the configured key: %v", err)
		}
	}

	if token, err := use(without); !errors.Is(err, ErrAuthorizationRequired) || status(without) != reauth {
		t.Errorf("without the key: %q, %v", token, err)
	}
	if token, err := use(with); err != nil || token != "access-1" || status(with) != connected {
		t.Errorf("once the key is back: %q, %v", token, err)
	}
}

// A mistake in the configuration must not go unnoticed, or cost a connection.
func TestAConfiguredKeyThatIsNotValid(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", time.Hour)
	cfg := Config{EncryptionKey: "too short", Keyring: secretbox.NewKeyring(cryptokeymemory.New())}
	config := func() Config { return cfg }
	s := NewService(f.store, NewMemoryFlowStore(), config)
	s.SetBaseURLs(publicurl.Fixed("http://127.0.0.1:8080"), publicurl.Fixed(""))
	_, err := s.Start(t.Context(), "ws", "user", oauthServer("srv", f.server.URL, f.server.URL), "")
	if err == nil || !strings.Contains(err.Error(), "mcp_oauth.encryption_key") || strings.Contains(err.Error(), "too short") {
		t.Errorf("Start: %v", err)
	}
	if _, err := NewResolver(f.store, config).tokenSource(t.Context(), server).Bearer(t.Context()); err == nil {
		t.Error("the token was read")
	}
	f.stored(connected, "access-1", "refresh-1")

	// What the other key sealed can be read, but its refresh could not be stored.
	conn, err := f.store.Get(t.Context(), "ws", "srv")
	if err != nil {
		t.Fatal(err)
	}
	if conn.EncryptedToken, err = (Config{Keyring: cfg.Keyring}).keys().sealToken(t.Context(), TokenPayload{AccessToken: "access-1", RefreshToken: "refresh-1", Expiry: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := f.store.Save(t.Context(), conn); err != nil {
		t.Fatal(err)
	}
	if _, err := NewResolver(f.store, config).tokenSource(t.Context(), server).Bearer(t.Context()); err == nil || f.server.calls > 0 {
		t.Errorf("Bearer: %v, and the refresh token was used %d times", err, f.server.calls)
	}
}

type brokenKeys struct{ cryptokey.Repository }

func (brokenKeys) EnsureActive(context.Context, func() (cryptokey.MasterKey, error)) (cryptokey.MasterKey, error) {
	return cryptokey.MasterKey{}, errors.New("the database is down")
}

// Only a token that can never be read again needs the user.
func TestAMasterKeyThatCannotBeRead(t *testing.T) {
	for name, tc := range map[string]struct {
		keyring *secretbox.Keyring
		state   agentsv1.MCPOAuthConnectionState
	}{
		"the database is down": {secretbox.NewKeyring(brokenKeys{}), connected},
		"the key is lost":      {secretbox.NewKeyring(cryptokeymemory.New()), reauth},
	} {
		t.Run(name, func(t *testing.T) {
			f := newResolverFixture(t)
			f.connect("", "", time.Hour)
			conn, err := f.store.Get(t.Context(), "ws", "srv")
			if err != nil {
				t.Fatal(err)
			}
			if conn.EncryptedToken, err = (Config{Keyring: secretbox.NewKeyring(cryptokeymemory.New())}).keys().sealToken(t.Context(), TokenPayload{AccessToken: "access-1"}); err != nil {
				t.Fatal(err)
			}
			if err := f.store.Save(t.Context(), conn); err != nil {
				t.Fatal(err)
			}
			resolver := NewResolver(f.store, func() Config { return Config{Keyring: tc.keyring} })
			if _, err := resolver.tokenSource(t.Context(), server).Bearer(t.Context()); err == nil || errors.Is(err, ErrAuthorizationRequired) != (tc.state == reauth) {
				t.Errorf("Bearer: %v", err)
			}
			if conn, err = f.store.Get(t.Context(), "ws", "srv"); err != nil || conn.State != tc.state {
				t.Errorf("stored %v, %v, want %v", conn.State, err, tc.state)
			}
		})
	}
}

func TestAnotherConfiguredKey(t *testing.T) {
	f := newResolverFixture(t)
	f.connect("access-1", "refresh-1", time.Hour)
	resolver := NewResolver(f.store, func() Config { return Config{EncryptionKey: otherKey} })
	if _, err := resolver.tokenSource(t.Context(), server).Bearer(t.Context()); !errors.Is(err, ErrAuthorizationRequired) {
		t.Errorf("Bearer: %v", err)
	}
	f.stored(reauth, "access-1", "refresh-1")
}
