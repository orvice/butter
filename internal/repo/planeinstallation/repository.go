package planeinstallation

import (
	"context"
	"errors"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

var (
	ErrNotFound = errors.New("plane installation not found")
	ErrConflict = errors.New("plane installation conflict")
)

type Tokens struct {
	AccessToken      string
	AccessTokenKeyID string
	ExpiresAt        time.Time
}
type TokenMaterial struct {
	WorkspaceID, AppID, InstallationID string
	AccessToken                        string
	ExpiresAt                          time.Time
	Revision                           int64
}

var ErrTokenCAS = errors.New("plane installation token revision conflict")

// Timestamp is t, or nil for the zero time of a token whose expiry is unknown.
func Timestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

type Repository interface {
	EnsureIndexes(context.Context) error
	// Upsert stores an App's installation in one Plane workspace, with its
	// token sealed. Installing again keeps the ID and installed_at. ErrConflict
	// means Plane's installation ID belongs to another installation, or the
	// input does not name the App, the Plane workspace and that ID.
	Upsert(context.Context, string, string, *agentsv1.PlaneInstallation, Tokens) (*agentsv1.PlaneInstallation, error)
	List(context.Context, string, string) ([]*agentsv1.PlaneInstallation, error)
	Get(context.Context, string, string) (*agentsv1.PlaneInstallation, error)
	GetScoped(context.Context, string, string, string) (*agentsv1.PlaneInstallation, error)
	GetRuntimeToken(context.Context, string, string, string) (TokenMaterial, error)
	// CASRuntimeToken replaces the token if its revision is still the given
	// one, and returns ErrTokenCAS otherwise.
	CASRuntimeToken(context.Context, string, string, string, int64, Tokens) (TokenMaterial, error)
}
