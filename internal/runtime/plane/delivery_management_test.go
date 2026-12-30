package plane

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// sendFunc is a publisher's target.
type sendFunc func(ctx context.Context, e *Event, reply string) error

func (f sendFunc) PublishReply(ctx context.Context, e *Event, reply string) error {
	return f(ctx, e, reply)
}

// stuckDelivery is a delivery of ws-a that nobody but a manager can send again.
func stuckDelivery(t *testing.T, store *MemoryDeliveryStore, change func(*DeliveryAttempt)) string {
	t.Helper()
	e := &Event{WorkspaceID: "ws-a", InstallationID: "i", AgentRunID: "r", ActivityID: "a", BotUserID: "bot"}
	row := &DeliveryAttempt{Key: DeliveryKey(e), WorkspaceID: "ws-a", Event: e, Reply: "the reply", Status: DeliveryUnknown, Attempts: 3, LastError: "timeout"}
	if change != nil {
		change(row)
	}
	if err := store.Create(t.Context(), row); err != nil {
		t.Fatal(err)
	}
	return row.Key
}

func TestRetrySendsTheStoredReplyAgain(t *testing.T) {
	store := NewMemoryDeliveryStore()
	key := stuckDelivery(t, store, nil)
	sent := ""
	p := NewDurablePublisher(sendFunc(func(_ context.Context, _ *Event, reply string) error { sent += reply; return nil }), store)
	var observed []DeliveryStatus
	p.observe = func(_ context.Context, r *DeliveryAttempt) error { observed = append(observed, r.Status); return nil }

	got, err := NewDeliveryManagement(p, store).Retry(t.Context(), "ws-a", key, "bot")
	if err != nil || got.Status != DeliveryDelivered || got.Attempts != 4 || got.LastError != "" || !got.OwnerConfirmed {
		t.Errorf("Retry = %+v, %v", got, err)
	}
	if sent != "the reply" {
		t.Errorf("Plane got %q", sent)
	}
	if len(observed) != 1 || observed[0] != DeliveryDelivered {
		t.Errorf("the processing record learned of %v", observed)
	}
	if row, _ := store.Get(t.Context(), key); row.ClaimToken != "" || row.LeaseUntil != nil {
		t.Errorf("the delivery is still claimed: %+v", row)
	}
}

func TestRetryRefusals(t *testing.T) {
	for name, tc := range map[string]struct {
		change           func(*DeliveryAttempt)
		workspace, owner string
		want             error
	}{
		"of another workspace":  {nil, "ws-b", "bot", ErrDeliveryNotFound},
		"without a bot user":    {nil, "ws-a", "", ErrDeliveryNotOwner},
		"with another bot user": {nil, "ws-a", "other", ErrDeliveryNotOwner},
		"without its event":     {func(r *DeliveryAttempt) { r.Event = nil }, "ws-a", "", ErrDeliveryNotOwner},
		"that has no bot user":  {func(r *DeliveryAttempt) { r.Event.BotUserID = "" }, "ws-a", "", ErrDeliveryNotOwner},
		"that arrived":          {func(r *DeliveryAttempt) { r.Status = DeliveryDelivered }, "ws-a", "bot", ErrDeliveryAlreadyDone},
		"that is being sent":    {func(r *DeliveryAttempt) { r.Status = DeliveryPending }, "ws-a", "bot", ErrDeliveryInProgress},
	} {
		t.Run(name, func(t *testing.T) {
			store := NewMemoryDeliveryStore()
			key := stuckDelivery(t, store, tc.change)
			before, _ := store.Get(t.Context(), key)
			m := NewDeliveryManagement(NewDurablePublisher(sendFunc(func(context.Context, *Event, string) error {
				t.Error("it was sent")
				return nil
			}), store), store)
			if _, err := m.Retry(t.Context(), tc.workspace, key, tc.owner); !errors.Is(err, tc.want) {
				t.Errorf("Retry: %v, want %v", err, tc.want)
			}
			if after, _ := store.Get(t.Context(), key); after.Status != before.Status || after.Attempts != before.Attempts || after.OwnerConfirmed {
				t.Errorf("a refused retry changed the delivery to %+v", after)
			}
		})
	}
}

// While Plane takes its time, the process sends its other replies, and the
// recovery of another process leaves this one alone.
func TestRetryKeepsNothingElseWaiting(t *testing.T) {
	for _, attempts := range []int{1, 3} { // with and without automatic attempts left
		store := NewMemoryDeliveryStore()
		key := stuckDelivery(t, store, func(r *DeliveryAttempt) { r.Status, r.Attempts = DeliveryPermanentFailure, attempts })
		sending, answer := make(chan struct{}), make(chan struct{})
		target := sendFunc(func(_ context.Context, e *Event, _ string) error {
			if e.ActivityID == "a" {
				close(sending) // twice would panic
				<-answer
			}
			return nil
		})
		p := NewDurablePublisher(target, store)
		done := make(chan error, 1)
		go func() {
			_, err := NewDeliveryManagement(p, store).Retry(context.WithoutCancel(t.Context()), "ws-a", key, "bot")
			done <- err
		}()
		<-sending
		if err := NewDurablePublisher(target, store).Recover(t.Context()); err != nil {
			t.Errorf("Recover: %v", err)
		}
		if row, _ := store.Get(t.Context(), key); row.Status != DeliveryPending || row.LeaseUntil == nil {
			t.Errorf("while it is sent, the delivery is %+v", row)
		}
		other := make(chan error, 1)
		go func() {
			other <- p.PublishReply(context.WithoutCancel(t.Context()), &Event{InstallationID: "i", AgentRunID: "r", ActivityID: "b"}, "another")
		}()
		select {
		case err := <-other:
			if err != nil {
				t.Errorf("another reply: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("another reply waits for the retry")
		}
		close(answer)
		if err := <-done; err != nil {
			t.Errorf("Retry: %v", err)
		}
	}
}

// Whoever asked may be gone before Plane answers.
func TestRetryOutlivesItsRequest(t *testing.T) {
	store := NewMemoryDeliveryStore()
	key := stuckDelivery(t, store, nil)
	ctx, cancel := context.WithCancel(t.Context())
	p := NewDurablePublisher(sendFunc(func(ctx context.Context, _ *Event, _ string) error {
		cancel()
		if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > deliveryLeaseDuration/2 {
			t.Errorf("the send ends at %v, %v: its lease lapses first", deadline, ok)
		}
		return ctx.Err()
	}), store)
	_, _ = NewDeliveryManagement(p, store).Retry(ctx, "ws-a", key, "bot")
	if row, _ := store.Get(t.Context(), key); row.Status != DeliveryDelivered {
		t.Errorf("the delivery is %s: %s", row.Status, row.LastError)
	}
}

func TestAFailedRetrySaysWhyAndCanBeRepeated(t *testing.T) {
	store := NewMemoryDeliveryStore()
	key := stuckDelivery(t, store, nil)
	failure := errors.New("access_token=hunter2hunter2 " + strings.Repeat("提示", 100))
	p := NewDurablePublisher(sendFunc(func(context.Context, *Event, string) error { return failure }), store)
	m := NewDeliveryManagement(p, store)
	for attempt := 4; attempt < 6; attempt++ {
		_, err := m.Retry(t.Context(), "ws-a", key, "bot")
		if !errors.Is(err, ErrDeliveryNotConfirmed) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("Retry: %v", err)
		}
		got, err := m.Get(t.Context(), "ws-a", key)
		if err != nil || got.Status != DeliveryUnknown || got.Attempts != attempt {
			t.Errorf("Get = %+v, %v", got, err)
		}
		if got.LastError == "" || strings.Contains(got.LastError, "hunter2") || len(got.LastError) > 256 || !utf8.ValidString(got.LastError) {
			t.Errorf("LastError = %q", got.LastError)
		}
	}
	failure = nil
	if got, err := m.Retry(t.Context(), "ws-a", key, "bot"); err != nil || got.Status != DeliveryDelivered || got.LastError != "" {
		t.Errorf("the next retry = %+v, %v", got, err)
	}
}
