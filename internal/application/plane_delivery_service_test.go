package application

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	"go.orx.me/apps/butter/internal/runtime/plane"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// planeTarget stands for Plane: it takes replies until it has an error.
type planeTarget struct {
	err     error
	replies []string
}

func (p *planeTarget) PublishReply(_ context.Context, _ *plane.Event, reply string) error {
	if p.err == nil {
		p.replies = append(p.replies, reply)
	}
	return p.err
}

func TestPlaneDeliveries(t *testing.T) {
	fx := newPlaneFixture(t)
	list := func(ctx context.Context) ([]*agentsv1.PlaneDelivery, error) {
		res, err := fx.apps.ListPlaneDeliveries(ctx, connect.NewRequest(&agentsv1.ListPlaneDeliveriesRequest{}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetDeliveries(), nil
	}
	get := func(ctx context.Context, key string) (*agentsv1.PlaneDelivery, error) {
		res, err := fx.apps.GetPlaneDelivery(ctx, connect.NewRequest(&agentsv1.GetPlaneDeliveryRequest{Key: key}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetDelivery(), nil
	}
	retry := func(ctx context.Context, key, owner string) (*agentsv1.PlaneDelivery, error) {
		res, err := fx.apps.RetryPlaneDelivery(ctx, connect.NewRequest(&agentsv1.RetryPlaneDeliveryRequest{Key: key, Owner: owner}))
		if err != nil {
			return nil, err
		}
		return res.Msg.GetDelivery(), nil
	}
	refused := func(what string, err error, want connect.Code) {
		t.Helper()
		if connect.CodeOf(err) != want {
			t.Errorf("%s: %v, want %s", what, err, want)
		}
	}
	_, err := list(planeOwnerA())
	refused("before the runtime is up", err, connect.CodeFailedPrecondition)

	store, target := plane.NewMemoryDeliveryStore(), &planeTarget{}
	fx.apps.SetPlaneDeliveryManagement(plane.NewDeliveryManagement(plane.NewDurablePublisher(target, store), store))
	at := time.Date(2026, 12, 30, 1, 2, 3, 4e6, time.UTC)
	for i, d := range []struct {
		ws, key string
		status  plane.DeliveryStatus
	}{{"ws-a", "stuck", plane.DeliveryUnknown}, {"ws-b", "theirs", plane.DeliveryUnknown}, {"ws-a", "arrived", plane.DeliveryDelivered}, {"ws-a", "on its way", plane.DeliveryPending}} {
		if err := store.Create(t.Context(), &plane.DeliveryAttempt{
			Key: d.key, WorkspaceID: d.ws, Status: d.status, Reply: "reply " + d.key, Attempts: 1, LastError: "timeout",
			UpdatedAt: at.Add(time.Duration(i) * time.Minute), Event: &plane.Event{WorkspaceID: d.ws, BotUserID: "bot"},
		}); err != nil {
			t.Fatal(err)
		}
	}

	for name, ctx := range map[string]context.Context{"owner": planeOwnerA(), "admin": planeAdminA()} {
		rows, err := list(ctx)
		if err != nil || len(rows) != 3 || rows[0].GetKey() != "on its way" || rows[1].GetKey() != "arrived" || rows[2].GetKey() != "stuck" {
			t.Errorf("the %s sees %v, %v", name, rows, err)
		}
	}
	d, err := get(planeOwnerA(), "stuck")
	if err != nil || d.GetStatus() != "unknown" || d.GetAttempts() != 1 || d.GetLastError() != "timeout" || d.GetUpdatedAt() != "2026-12-30T01:02:03.004Z" || d.GetOwnerConfirmed() {
		t.Errorf("GetPlaneDelivery = %v, %v", d, err)
	}

	_, err = list(planeMemberA())
	refused("a member lists", err, connect.CodePermissionDenied)
	_, err = get(planeMemberA(), "stuck")
	refused("a member reads", err, connect.CodePermissionDenied)
	_, err = retry(planeMemberA(), "stuck", "bot")
	refused("a member retries", err, connect.CodePermissionDenied)
	for _, key := range []string{"theirs", "none"} { // which the caller cannot tell apart
		_, err = get(planeOwnerA(), key)
		refused("reading "+key, err, connect.CodeNotFound)
		_, err = retry(planeOwnerA(), key, "bot")
		refused("retrying "+key, err, connect.CodeNotFound)
	}
	_, err = retry(planeOwnerA(), "stuck", "")
	refused("without the bot user", err, connect.CodeInvalidArgument)
	_, err = retry(planeOwnerA(), "arrived", "bot")
	refused("one that arrived", err, connect.CodeFailedPrecondition)
	_, err = retry(planeOwnerA(), "on its way", "bot")
	refused("one on its way", err, connect.CodeAborted)
	target.err = errors.New("plane activity http status 502")
	_, err = retry(planeOwnerA(), "stuck", "bot")
	refused("while Plane is down", err, connect.CodeUnavailable)
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Errorf("the error does not say why: %v", err)
	}
	if len(target.replies) != 0 {
		t.Errorf("Plane got %q", target.replies)
	}

	target.err = nil
	d, err = retry(planeOwnerA(), "stuck", "bot")
	if err != nil || d.GetStatus() != "delivered" || d.GetAttempts() != 3 || d.GetLastError() != "" || !d.GetOwnerConfirmed() {
		t.Errorf("RetryPlaneDelivery = %v, %v", d, err)
	}
	if len(target.replies) != 1 || target.replies[0] != "reply stuck" {
		t.Errorf("Plane got %q", target.replies)
	}
}
