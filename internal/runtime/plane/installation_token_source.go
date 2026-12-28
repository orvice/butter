package plane

import (
	"context"
	"errors"
	"fmt"
	"time"

	"butterfly.orx.me/core/log"

	"go.orx.me/apps/butter/internal/planeapi"
	planerepo "go.orx.me/apps/butter/internal/repo/plane"
	installationrepo "go.orx.me/apps/butter/internal/repo/planeinstallation"
	"go.orx.me/apps/butter/internal/runtime/sessionguard"
	"go.orx.me/apps/butter/internal/secretbox"
)

const (
	// tokenRequestTimeout bounds one request for a token.
	tokenRequestTimeout = 30 * time.Second
	// tokenWait bounds how long a caller waits for another one's request, and
	// tokenPoll is how often it looks.
	tokenWait = 10 * time.Second
	tokenPoll = 100 * time.Millisecond
)

// InstallationTokenSource hands out the bot tokens of Plane installations and
// requests new ones shortly before they expire.
//
// One caller at a time requests a token for an installation, across Pods. Its
// write counts only if the token's revision is still the one it read.
type InstallationTokenSource struct {
	Apps          planerepo.Repository
	Installations installationrepo.Repository
	Keyring       *secretbox.Keyring
	Client        *planeapi.Client
	Guard         sessionguard.Guard
	RefreshBefore time.Duration
}

var ErrTokenUnavailable = errors.New("plane installation token unavailable")

// Token returns a token that is valid for a while.
func (s *InstallationTokenSource) Token(ctx context.Context, workspaceID, appID, installationID string) (string, error) {
	return s.token(ctx, workspaceID, appID, installationID, false)
}

// ForceRefresh replaces a token that Plane rejected before it expired.
func (s *InstallationTokenSource) ForceRefresh(ctx context.Context, workspaceID, appID, installationID string) (string, error) {
	return s.token(ctx, workspaceID, appID, installationID, true)
}

func (s *InstallationTokenSource) token(ctx context.Context, workspaceID, appID, installationID string, force bool) (string, error) {
	if s == nil || s.Apps == nil || s.Installations == nil || s.Keyring == nil || s.Client == nil || s.Guard == nil {
		return "", ErrTokenUnavailable
	}
	token, err := s.find(ctx, workspaceID, appID, installationID, force)
	if err != nil {
		log.FromContext(ctx).Warn("no plane installation token",
			"workspace_id", workspaceID, "app_id", appID, "installation_id", installationID, "err", err)
		return "", ErrTokenUnavailable
	}
	return token, nil
}

func valid(t installationrepo.TokenMaterial, left time.Duration) bool {
	return t.AccessToken != "" && time.Until(t.ExpiresAt) > left
}

func (s *InstallationTokenSource) find(ctx context.Context, workspaceID, appID, installationID string, force bool) (string, error) {
	refreshBefore := s.RefreshBefore
	if refreshBefore <= 0 {
		refreshBefore = 5 * time.Minute
	}
	first, err := s.read(ctx, workspaceID, appID, installationID)
	if err != nil {
		return "", err
	}
	// usable reports whether a stored token will do. With force, the first one
	// will not: it is the one Plane rejected.
	usable := func(t installationrepo.TokenMaterial, left time.Duration) bool {
		return valid(t, left) && (!force || t.Revision != first.Revision)
	}
	stored, deadline := first, time.Now().Add(tokenWait)
	for !usable(stored, refreshBefore) {
		_, release, acquired, err := s.Guard.Acquire(ctx, workspaceID+":"+appID+":"+installationID)
		switch {
		case acquired:
			defer release()
			// Somebody may have stored a token before this caller got the lease.
			if stored, err = s.read(ctx, workspaceID, appID, installationID); err != nil {
				return "", err
			}
			if usable(stored, refreshBefore) {
				return stored.AccessToken, nil
			}
			token, err := s.request(ctx, workspaceID, appID, installationID, stored.Revision)
			if err != nil && usable(stored, 0) {
				log.FromContext(ctx).Warn("plane token refresh failed; using the current token", "installation_id", installationID, "err", err)
				return stored.AccessToken, nil
			}
			return token, err
		case usable(stored, 0):
			// Another caller is on it. There is no need to wait for it.
			return stored.AccessToken, nil
		case err != nil:
			return "", err
		case time.Now().After(deadline):
			return "", errors.New("another caller's token request takes too long")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(tokenPoll):
		}
		if stored, err = s.read(ctx, workspaceID, appID, installationID); err != nil {
			return "", err
		}
	}
	return stored.AccessToken, nil
}

func (s *InstallationTokenSource) read(ctx context.Context, workspaceID, appID, installationID string) (installationrepo.TokenMaterial, error) {
	installation, err := s.Installations.GetScoped(ctx, workspaceID, appID, installationID)
	if err != nil {
		return installationrepo.TokenMaterial{}, err
	}
	if installation.GetStatus() != "installed" || installation.GetCredentialState() != "valid" {
		return installationrepo.TokenMaterial{}, fmt.Errorf("installation is %s, its credentials are %s", installation.GetStatus(), installation.GetCredentialState())
	}
	return s.Installations.GetRuntimeToken(ctx, workspaceID, appID, installationID)
}

// request gets a token from Plane and stores it in place of the one with the
// given revision.
func (s *InstallationTokenSource) request(ctx context.Context, workspaceID, appID, installationID string, revision int64) (string, error) {
	installation, err := s.Installations.GetScoped(ctx, workspaceID, appID, installationID)
	if err != nil {
		return "", err
	}
	app, err := s.Apps.GetApp(ctx, workspaceID, appID)
	if err != nil {
		return "", err
	}
	creds, err := s.Apps.GetAppCredentials(ctx, workspaceID, appID)
	if err != nil {
		return "", err
	}
	if !creds.ClientSecret.Set() {
		return "", errors.New("the app has no client secret")
	}
	secret, err := s.Keyring.Decrypt(ctx, creds.ClientSecret.Ciphertext, creds.ClientSecret.KeyID)
	if err != nil {
		return "", err
	}
	defer clear(secret)
	requestCtx, cancel := context.WithTimeout(ctx, tokenRequestTimeout)
	defer cancel()
	token, err := s.Client.BotToken(requestCtx, app.GetClientId(), string(secret), installation.GetAppInstallationId())
	if err != nil {
		return "", err
	}
	saved, err := s.Installations.CASRuntimeToken(ctx, workspaceID, appID, installationID, revision,
		installationrepo.Tokens{AccessToken: token.AccessToken, ExpiresAt: time.Now().UTC().Add(token.ExpiresIn)})
	if errors.Is(err, installationrepo.ErrTokenCAS) {
		// The app was installed again meanwhile. That token counts.
		current, err := s.read(ctx, workspaceID, appID, installationID)
		if err != nil {
			return "", err
		}
		if !valid(current, 0) {
			return "", installationrepo.ErrTokenCAS
		}
		return current.AccessToken, nil
	}
	return saved.AccessToken, err
}
