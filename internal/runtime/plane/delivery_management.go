package plane

import (
	"context"
	"time"
)

// maxListedDeliveries is how many deliveries a list has at most.
const maxListedDeliveries = 200

// DeliveryManagement shows the managers of a workspace what became of its
// replies, and sends one again on their word. It never runs an Agent.
type DeliveryManagement struct {
	publisher *DurablePublisher
	store     DeliveryStore
}

// DeliveryView is what a manager sees of a delivery: not the reply itself.
type DeliveryView struct {
	Key            string
	Status         DeliveryStatus
	Attempts       int
	LastError      string
	UpdatedAt      time.Time
	OwnerConfirmed bool
}

// NewDeliveryManagement returns the management of what p delivers. p has to be
// the publisher of the running worker, which keeps the processing records in
// step with the deliveries.
func NewDeliveryManagement(p *DurablePublisher, s DeliveryStore) *DeliveryManagement {
	return &DeliveryManagement{publisher: p, store: s}
}

// List returns the latest deliveries of a workspace.
func (m *DeliveryManagement) List(ctx context.Context, workspaceID string) ([]DeliveryView, error) {
	rows, err := m.store.ListByWorkspace(ctx, workspaceID, maxListedDeliveries)
	if err != nil {
		return nil, err
	}
	out := make([]DeliveryView, 0, len(rows))
	for _, r := range rows {
		out = append(out, deliveryView(r))
	}
	return out, nil
}

// Get returns a delivery of a workspace. One of another does not exist either.
func (m *DeliveryManagement) Get(ctx context.Context, workspaceID, key string) (DeliveryView, error) {
	r, err := m.store.Get(ctx, key)
	if err != nil {
		return DeliveryView{}, err
	}
	if r.WorkspaceID != workspaceID {
		return DeliveryView{}, ErrDeliveryNotFound
	}
	return deliveryView(r), nil
}

// Retry sends a delivery of a workspace again, see ConfirmAndRetry.
func (m *DeliveryManagement) Retry(ctx context.Context, workspaceID, key, owner string) (DeliveryView, error) {
	if _, err := m.Get(ctx, workspaceID, key); err != nil {
		return DeliveryView{}, err
	}
	if err := m.publisher.ConfirmAndRetry(ctx, key, owner); err != nil {
		return DeliveryView{}, err
	}
	return m.Get(ctx, workspaceID, key)
}

func deliveryView(r *DeliveryAttempt) DeliveryView {
	return DeliveryView{Key: r.Key, Status: r.Status, Attempts: r.Attempts, LastError: r.LastError, UpdatedAt: r.UpdatedAt, OwnerConfirmed: r.OwnerConfirmed}
}
