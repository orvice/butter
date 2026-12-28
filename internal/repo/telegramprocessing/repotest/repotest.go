// Package repotest is a conformance suite for telegramprocessing.Repository
// implementations: every backend must behave identically through this seam.
package repotest

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/telegramprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

func received(updateID int64) *agentsv1.TelegramProcessingRecord {
	return &agentsv1.TelegramProcessingRecord{
		WorkspaceId: "ws-a", ChannelId: "channel-a", UpdateId: updateID,
		Status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_RECEIVED,
	}
}

// Run executes the conformance suite; factory returns a fresh, empty repository.
func Run(t *testing.T, factory func(t *testing.T) telegramprocessing.Repository) {
	// Whole milliseconds, the coarsest precision a backend keeps.
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("AnUpdateHasOneRecord", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		first, action, err := repo.Claim(ctx, received(1), "lease-a", now, now.Add(time.Minute))
		if err != nil || action != telegramprocessing.ClaimRunAgent || first.GetId() == "" || first.GetInvocationId() == "" || first.GetAttempts() != 1 {
			t.Fatalf("Claim = %v, %v, %v, want a record with IDs and one attempt", first, action, err)
		}
		again, action, err := repo.Claim(ctx, received(1), "lease-b", now.Add(2*time.Minute), now.Add(3*time.Minute))
		if err != nil || action != telegramprocessing.ClaimRunAgent || again.GetId() != first.GetId() || again.GetInvocationId() != first.GetInvocationId() || again.GetAttempts() != 2 {
			t.Fatalf("Claim after the lease lapsed = %v, %v, %v, want the same record at two attempts", again, action, err)
		}
		other := received(1)
		other.ChannelId = "channel-b"
		if got, _, err := repo.Claim(ctx, other, "lease-c", now, now.Add(time.Minute)); err != nil || got.GetId() == first.GetId() {
			t.Errorf("Claim of the same update of another channel = %v, %v", got, err)
		}
	})

	t.Run("RecoveryFollowsFromTheState", func(t *testing.T) {
		segments := func(statuses ...string) (out []*agentsv1.TelegramDeliverySegment) {
			for _, status := range statuses {
				out = append(out, &agentsv1.TelegramDeliverySegment{Text: "text", Status: status})
			}
			return out
		}
		const uncertain = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED_UNCERTAIN
		for name, tc := range map[string]struct {
			status   agentsv1.TelegramProcessingStatus
			output   string
			segments []*agentsv1.TelegramDeliverySegment
			action   telegramprocessing.ClaimAction
			after    agentsv1.TelegramProcessingStatus // unspecified: as before
		}{
			"received":               {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_RECEIVED, action: telegramprocessing.ClaimRunAgent},
			"processing":             {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_PROCESSING, action: telegramprocessing.ClaimAcknowledge, after: uncertain},
			"ready":                  {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER, output: "o", segments: segments("sent", "pending"), action: telegramprocessing.ClaimResumeDelivery},
			"ready, sending":         {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER, output: "o", segments: segments("sent", "sending"), action: telegramprocessing.ClaimAcknowledge, after: uncertain},
			"failed, with output":    {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED, output: "o", segments: segments("failed"), action: telegramprocessing.ClaimResumeDelivery},
			"failed, without output": {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED, action: telegramprocessing.ClaimRunAgent},
			"succeeded":              {status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_SUCCEEDED, output: "o", segments: segments("sent"), action: telegramprocessing.ClaimAcknowledge},
			"uncertain":              {status: uncertain, action: telegramprocessing.ClaimAcknowledge},
		} {
			t.Run(name, func(t *testing.T) {
				repo := factory(t)
				ctx := t.Context()
				record, _, err := repo.Claim(ctx, received(1), "lease-a", now, now.Add(time.Second))
				if err != nil {
					t.Fatalf("Claim: %v", err)
				}
				record.Status, record.Output, record.Segments = tc.status, tc.output, tc.segments
				if _, err := repo.UpdateClaimed(ctx, record, "lease-a"); err != nil {
					t.Fatalf("UpdateClaimed: %v", err)
				}
				got, action, err := repo.Claim(ctx, received(1), "lease-b", now.Add(time.Minute), now.Add(time.Hour))
				if err != nil || action != tc.action {
					t.Fatalf("Claim = %v, %v, want %v", action, err, tc.action)
				}
				want, attempts := tc.after, int32(2)
				if want == 0 {
					want = tc.status
				}
				if action == telegramprocessing.ClaimAcknowledge {
					attempts = 1
				}
				stored, err := repo.Get(ctx, "ws-a", got.GetId())
				if err != nil || !proto.Equal(stored, got) {
					t.Errorf("Get = %v, %v, want what Claim returned: %v", stored, err, got)
				}
				if got.GetStatus() != want || got.GetDeadLettered() != (tc.after != 0) || got.GetAttempts() != attempts || got.GetOutput() != tc.output || len(got.GetSegments()) != len(tc.segments) {
					t.Errorf("Claim = %v, want status %v at %d attempts", got, want, attempts)
				}
			})
		}
	})

	t.Run("QueueAndOperatorShareTheLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received(1), "queue", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		if _, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "operator", now.Add(time.Second), now.Add(time.Hour)); !errors.Is(err, telegramprocessing.ErrInProgress) {
			t.Errorf("ClaimDelivery while the queue holds it: %v, want ErrInProgress", err)
		}
		if err := repo.RenewClaim(ctx, "ws-a", record.GetId(), "queue", now.Add(10*time.Minute)); err != nil {
			t.Fatalf("RenewClaim: %v", err)
		}
		if _, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "operator", now.Add(2*time.Minute), now.Add(time.Hour)); !errors.Is(err, telegramprocessing.ErrInProgress) {
			t.Errorf("ClaimDelivery after a renewal: %v, want ErrInProgress", err)
		}
		if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "queue"); err != nil {
			t.Fatalf("ReleaseClaim: %v", err)
		}
		resend, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "operator", now.Add(time.Second), now.Add(time.Minute))
		if err != nil || resend.GetAttempts() != 2 || !resend.GetUpdatedAt().AsTime().Equal(now.Add(time.Second)) {
			t.Fatalf("ClaimDelivery = %v, %v", resend, err)
		}
		if _, _, err := repo.Claim(ctx, received(1), "queue", now.Add(2*time.Second), now.Add(time.Minute)); !errors.Is(err, telegramprocessing.ErrInProgress) {
			t.Errorf("Claim while the operator holds it: %v, want ErrInProgress", err)
		}
	})

	t.Run("ListFiltersAndSorts", func(t *testing.T) {
		repo := factory(t)
		for i, r := range []*agentsv1.TelegramProcessingRecord{
			{Id: "1", WorkspaceId: "ws-a", ChannelId: "c-1", DestinationId: "d-1"},
			{Id: "2", WorkspaceId: "ws-a", ChannelId: "c-2", DestinationId: "d-1"},
			{Id: "3", WorkspaceId: "ws-a", ChannelId: "c-1", DestinationId: "d-2", Status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_RECEIVED},
			{Id: "4", WorkspaceId: "ws-b", ChannelId: "c-1", DestinationId: "d-1"},
		} {
			r.UpdateId = int64(i)
			if _, _, err := repo.Claim(t.Context(), r, "lease", now.Add(time.Duration(i)*time.Second), now.Add(time.Minute)); err != nil {
				t.Fatalf("Claim: %v", err)
			}
		}
		for name, tc := range map[string]struct {
			filter telegramprocessing.Filter
			want   []string
		}{
			"workspace":    {telegramprocessing.Filter{WorkspaceID: "ws-a"}, []string{"3", "2", "1"}},
			"no workspace": {telegramprocessing.Filter{}, []string{}},
			"channel":      {telegramprocessing.Filter{WorkspaceID: "ws-a", ChannelID: "c-1"}, []string{"3", "1"}},
			"destination":  {telegramprocessing.Filter{WorkspaceID: "ws-a", DestinationID: "d-1"}, []string{"2", "1"}},
			"status":       {telegramprocessing.Filter{WorkspaceID: "ws-a", Status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_RECEIVED}, []string{"3"}},
			"limit":        {telegramprocessing.Filter{WorkspaceID: "ws-a", Limit: 2}, []string{"3", "2"}},
		} {
			rows, err := repo.List(t.Context(), tc.filter)
			ids := []string{}
			for _, r := range rows {
				ids = append(ids, r.GetId())
			}
			if err != nil || !slices.Equal(ids, tc.want) {
				t.Errorf("%s: List = %q, %v, want %q", name, ids, err, tc.want)
			}
		}
		if _, err := repo.Get(t.Context(), "ws-b", "1"); !errors.Is(err, telegramprocessing.ErrNotFound) {
			t.Errorf("Get from another workspace: %v, want ErrNotFound", err)
		}
	})

	t.Run("OneOfManyClaimsWins", func(t *testing.T) {
		repo := factory(t)
		for round := range 8 {
			delivery := received(int64(10 + round))
			results := make([]error, 8)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() {
					_, _, results[i] = repo.Claim(t.Context(), delivery, fmt.Sprint(i), now, now.Add(time.Minute))
				})
			}
			wg.Wait()
			winner := -1
			for i, err := range results {
				if err == nil {
					if winner >= 0 {
						t.Fatalf("round %d: claims %d and %d both succeeded", round, winner, i)
					}
					winner = i
				} else if !errors.Is(err, telegramprocessing.ErrInProgress) {
					t.Errorf("Claim: %v, want ErrInProgress", err)
				}
			}
			record, _, err := repo.Claim(t.Context(), delivery, "late", now, now)
			if !errors.Is(err, telegramprocessing.ErrInProgress) || record.GetAttempts() != 1 {
				t.Fatalf("Claim of a claimed record = %v, %v, want the record and ErrInProgress", record, err)
			}
			if err := repo.RenewClaim(t.Context(), "ws-a", record.GetId(), fmt.Sprint(winner), now.Add(time.Second)); err != nil {
				t.Errorf("round %d: the winner %d does not hold the lease: %v", round, winner, err)
			}
			// Once more, now that the record exists and its lease has lapsed.
			for i := range results {
				wg.Go(func() {
					_, _, results[i] = repo.Claim(t.Context(), delivery, fmt.Sprint("again ", i), now.Add(time.Minute), now.Add(2*time.Minute))
				})
			}
			wg.Wait()
			won := 0
			for _, err := range results {
				if err == nil {
					won++
				}
			}
			if won != 1 {
				t.Fatalf("round %d: %d claims of a lapsed lease succeeded", round, won)
			}
		}
	})

	t.Run("RecordsRoundTrip", func(t *testing.T) {
		repo := factory(t)
		in := received(1)
		in.Id, in.InvocationId, in.Error, in.Output = "id", "inv", "失败 \x00", "输出"
		created, _, err := repo.Claim(t.Context(), in, "lease", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		want := proto.Clone(in).(*agentsv1.TelegramProcessingRecord)
		want.Attempts, want.CreatedAt, want.UpdatedAt = 1, timestamppb.New(now), timestamppb.New(now)
		want.ExpiresAt = timestamppb.New(now.Add(telegramprocessing.RetentionPeriod))
		if !proto.Equal(created, want) {
			t.Errorf("Claim = %v, want %v", created, want)
		}
		if got, err := repo.Get(t.Context(), "ws-a", "id"); err != nil || !proto.Equal(got, want) {
			t.Errorf("Get = %v, %v, want %v", got, err, want)
		}
		for name, update := range map[string]func(*agentsv1.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error){
			"UpdateClaimed": func(r *agentsv1.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error) {
				return repo.UpdateClaimed(t.Context(), r, "lease")
			},
			"Update": func(r *agentsv1.TelegramProcessingRecord) (*agentsv1.TelegramProcessingRecord, error) {
				return repo.Update(t.Context(), r)
			},
		} {
			want.Status, want.Output = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_SUCCEEDED, name
			updated, err := update(want)
			if err != nil || !updated.GetUpdatedAt().AsTime().After(now) {
				t.Fatalf("%s = %v, %v", name, updated, err)
			}
			want.UpdatedAt = updated.GetUpdatedAt()
			if !proto.Equal(updated, want) {
				t.Errorf("%s = %v, want %v", name, updated, want)
			}
			if got, err := repo.Get(t.Context(), "ws-a", "id"); err != nil || !proto.Equal(got, want) {
				t.Errorf("Get after %s = %v, %v, want %v", name, got, err, want)
			}
		}
		if rows, err := repo.List(t.Context(), telegramprocessing.Filter{WorkspaceID: "ws-a", Status: want.GetStatus()}); err != nil || len(rows) != 1 {
			t.Errorf("List by the new status = %v, %v", rows, err)
		}
	})

	t.Run("WithoutTheLeaseNothingChanges", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received(1), "lease", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		lost := func(when, ws, id, token string) {
			t.Helper()
			change := proto.Clone(record).(*agentsv1.TelegramProcessingRecord)
			change.Id, change.Output = id, "changed"
			if ws == "ws-a" { // the record names its workspace itself
				if _, err := repo.UpdateClaimed(ctx, change, token); !errors.Is(err, telegramprocessing.ErrLeaseLost) {
					t.Errorf("%s: UpdateClaimed: %v, want ErrLeaseLost", when, err)
				}
			}
			if err := repo.RenewClaim(ctx, ws, id, token, now.Add(time.Hour)); !errors.Is(err, telegramprocessing.ErrLeaseLost) {
				t.Errorf("%s: RenewClaim: %v, want ErrLeaseLost", when, err)
			}
			if err := repo.ReleaseClaim(ctx, ws, id, token); !errors.Is(err, telegramprocessing.ErrLeaseLost) {
				t.Errorf("%s: ReleaseClaim: %v, want ErrLeaseLost", when, err)
			}
		}
		lost("with another token", "ws-a", record.GetId(), "other")
		lost("with no token", "ws-a", record.GetId(), "")
		lost("in another workspace", "ws-b", record.GetId(), "lease")
		lost("for a missing record", "ws-a", "none", "lease")
		if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "lease"); err != nil {
			t.Fatalf("ReleaseClaim: %v", err)
		}
		lost("after the release", "ws-a", record.GetId(), "lease")
		lost("after the release, with no token", "ws-a", record.GetId(), "")
		if got, err := repo.Get(ctx, "ws-a", record.GetId()); err != nil || !proto.Equal(got, record) {
			t.Errorf("Get = %v, %v, want %v", got, err, record)
		}
		record.Id = "none"
		if _, err := repo.Update(ctx, record); !errors.Is(err, telegramprocessing.ErrNotFound) {
			t.Errorf("Update of a missing record: %v, want ErrNotFound", err)
		}
		for _, id := range [][2]string{{"ws-a", "none"}, {"ws-b", record.GetId()}} {
			if _, err := repo.ClaimDelivery(ctx, id[0], id[1], "x", now, now.Add(time.Minute)); !errors.Is(err, telegramprocessing.ErrNotFound) {
				t.Errorf("ClaimDelivery %q: %v, want ErrNotFound", id, err)
			}
		}
	})

	t.Run("AFinishedRecordKeepsNoLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received(1), "first", now, now.Add(time.Second))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		record.Status = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_SUCCEEDED
		if _, err := repo.UpdateClaimed(ctx, record, "first"); err != nil {
			t.Fatalf("UpdateClaimed: %v", err)
		}
		// The first holder died before it released the lease.
		again, action, err := repo.Claim(ctx, received(1), "second", now.Add(time.Minute), now.Add(time.Hour))
		if err != nil || action != telegramprocessing.ClaimAcknowledge || again.GetAttempts() != 1 {
			t.Fatalf("Claim = %v, %v, %v, want ClaimAcknowledge at one attempt", again, action, err)
		}
		for _, token := range []string{"first", "second"} {
			if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), token); !errors.Is(err, telegramprocessing.ErrLeaseLost) {
				t.Errorf("ReleaseClaim by %s: %v, want ErrLeaseLost", token, err)
			}
		}
		if resend, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "third", now.Add(time.Minute), now.Add(time.Hour)); err != nil || resend.GetAttempts() != 2 {
			t.Errorf("ClaimDelivery = %v, %v, want a second attempt", resend, err)
		}
	})
}
