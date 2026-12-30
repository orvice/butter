package application

import (
	"context"
	"errors"

	"butterfly.orx.me/core/log"
	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/runtime/plane"
	"go.orx.me/apps/butter/internal/transport/connectx"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// deliveryReady returns the workspace whose deliveries the caller may manage.
func (s *PlaneAppServiceServer) deliveryReady(ctx context.Context) (string, error) {
	ws, err := requireWorkspace(ctx)
	if err != nil {
		return "", err
	}
	if err := requireWorkspaceManageRole(ctx, s.workspaceRepo, ws, "plane"); err != nil {
		return "", err
	}
	if s.delivery == nil {
		return "", connect.NewError(connect.CodeFailedPrecondition, errors.New("plane delivery management is not configured"))
	}
	return ws, nil
}

func mapPlaneDeliveryErr(err error) *connect.Error {
	switch {
	case errors.Is(err, plane.ErrDeliveryNotFound):
		return connectx.NotFound(err.Error())
	case errors.Is(err, plane.ErrDeliveryNotOwner):
		return connectx.InvalidArgument("owner", "must be the ID of the Plane bot user that posts this reply")
	case errors.Is(err, plane.ErrDeliveryAlreadyDone):
		return connect.NewError(connect.CodeFailedPrecondition, err)
	case errors.Is(err, plane.ErrDeliveryInProgress):
		return connect.NewError(connect.CodeAborted, err)
	case errors.Is(err, plane.ErrDeliveryNotConfirmed):
		// The delivery says why, and can be retried again.
		return connect.NewError(connect.CodeUnavailable, err)
	default:
		return connectx.InternalWith(err)
	}
}

func planeDeliveryToProto(v plane.DeliveryView) *agentsv1.PlaneDelivery {
	return &agentsv1.PlaneDelivery{
		Key: v.Key, Status: string(v.Status), Attempts: int32(v.Attempts), LastError: v.LastError,
		UpdatedAt: v.UpdatedAt.UTC().Format("2006-01-02T15:04:05.000Z07:00"), OwnerConfirmed: v.OwnerConfirmed,
	}
}

func (s *PlaneAppServiceServer) ListPlaneDeliveries(ctx context.Context, _ *connect.Request[agentsv1.ListPlaneDeliveriesRequest]) (*connect.Response[agentsv1.ListPlaneDeliveriesResponse], error) {
	ws, err := s.deliveryReady(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.delivery.List(ctx, ws)
	if err != nil {
		return nil, mapPlaneDeliveryErr(err)
	}
	out := make([]*agentsv1.PlaneDelivery, 0, len(rows))
	for _, r := range rows {
		out = append(out, planeDeliveryToProto(r))
	}
	return connect.NewResponse(&agentsv1.ListPlaneDeliveriesResponse{Deliveries: out}), nil
}

func (s *PlaneAppServiceServer) GetPlaneDelivery(ctx context.Context, req *connect.Request[agentsv1.GetPlaneDeliveryRequest]) (*connect.Response[agentsv1.GetPlaneDeliveryResponse], error) {
	ws, err := s.deliveryReady(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.delivery.Get(ctx, ws, req.Msg.GetKey())
	if err != nil {
		return nil, mapPlaneDeliveryErr(err)
	}
	return connect.NewResponse(&agentsv1.GetPlaneDeliveryResponse{Delivery: planeDeliveryToProto(r)}), nil
}

func (s *PlaneAppServiceServer) RetryPlaneDelivery(ctx context.Context, req *connect.Request[agentsv1.RetryPlaneDeliveryRequest]) (*connect.Response[agentsv1.RetryPlaneDeliveryResponse], error) {
	ws, err := s.deliveryReady(ctx)
	if err != nil {
		return nil, err
	}
	r, err := s.delivery.Retry(ctx, ws, req.Msg.GetKey(), req.Msg.GetOwner())
	if err != nil {
		return nil, mapPlaneDeliveryErr(err)
	}
	log.FromContext(ctx).Info("plane reply resent", "workspace_id", ws, "key", r.Key)
	return connect.NewResponse(&agentsv1.RetryPlaneDeliveryResponse{Delivery: planeDeliveryToProto(r)}), nil
}
