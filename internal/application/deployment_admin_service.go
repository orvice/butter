package application

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/publicurl"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/deploymentsetting"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// DeploymentAdminServiceServer implements
// agentsv1connect.DeploymentAdminServiceHandler (ADR-0025): where the deployment
// is reached from outside, for global admins only. Otherwise the owner of one
// workspace could send the callbacks of the others somewhere else.
type DeploymentAdminServiceServer struct {
	repo deploymentsetting.Repository
	urls *publicurl.URLs
}

func NewDeploymentAdminServiceServer(urls *publicurl.URLs) *DeploymentAdminServiceServer {
	return &DeploymentAdminServiceServer{urls: urls}
}

func (s *DeploymentAdminServiceServer) SetRepo(repo deploymentsetting.Repository) { s.repo = repo }

func (s *DeploymentAdminServiceServer) requireAdmin(ctx context.Context) error {
	if !auth.IsAdmin(ctx) {
		return connect.NewError(connect.CodePermissionDenied, errors.New("admin role required"))
	}
	if s.repo == nil {
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("deployment settings repository not configured"))
	}
	return nil
}

func (s *DeploymentAdminServiceServer) GetDeploymentSettings(ctx context.Context, _ *connect.Request[agentsv1.GetDeploymentSettingsRequest]) (*connect.Response[agentsv1.GetDeploymentSettingsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	settings, err := s.repo.Get(ctx)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	addresses, err := s.urls.Addresses(ctx, settings)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.GetDeploymentSettingsResponse{Settings: settings, Addresses: addresses}), nil
}

func (s *DeploymentAdminServiceServer) UpdateDeploymentSettings(ctx context.Context, req *connect.Request[agentsv1.UpdateDeploymentSettingsRequest]) (*connect.Response[agentsv1.UpdateDeploymentSettingsResponse], error) {
	if err := s.requireAdmin(ctx); err != nil {
		return nil, err
	}
	in := req.Msg.GetSettings()
	if in == nil {
		// Otherwise a client that gets the name of the field wrong would reset all.
		return nil, connectx.RequiredArgument("settings")
	}
	settings := &agentsv1.DeploymentSettings{
		PublicBaseUrl:    strings.TrimRight(strings.TrimSpace(in.GetPublicBaseUrl()), "/"),
		DashboardBaseUrl: strings.TrimRight(strings.TrimSpace(in.GetDashboardBaseUrl()), "/"),
	}
	for field, address := range map[string]string{
		"settings.public_base_url": settings.PublicBaseUrl, "settings.dashboard_base_url": settings.DashboardBaseUrl,
	} {
		if address == "" {
			continue
		}
		if err := validateBaseURL(field, address); err != nil {
			return nil, err
		}
	}
	stored, err := s.repo.Put(ctx, settings)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	user, _ := auth.UserFromContext(ctx)
	log.FromContext(ctx).Info("addresses of the deployment changed", "audit", "deployment_settings_update", "user_id", user.GetId(),
		"public_base_url", stored.GetPublicBaseUrl(), "dashboard_base_url", stored.GetDashboardBaseUrl())
	addresses, err := s.urls.Addresses(ctx, stored)
	if err != nil {
		return nil, connectx.InternalWith(err)
	}
	return connect.NewResponse(&agentsv1.UpdateDeploymentSettingsResponse{Settings: stored, Addresses: addresses}), nil
}

// validateBaseURL accepts an https origin, or a plain-http one of this machine
// for local development. Anything after the host is refused, since paths are
// added to it.
func validateBaseURL(field, raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return connectx.InvalidArgument(field, "must be an absolute URL, e.g. https://butter.example.com")
	}
	if parsed.Path != "" && parsed.Path != "/" || strings.ContainsAny(raw, "?#") {
		return connectx.InvalidArgument(field, "must not include a path; callback and webhook paths are derived")
	}
	if parsed.Scheme == "https" || parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname()) {
		return nil
	}
	return connectx.InvalidArgument(field, "must use https (plain http is only accepted for localhost)")
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
