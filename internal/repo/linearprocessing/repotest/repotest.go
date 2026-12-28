// Package repotest is a conformance suite every linearprocessing.Repository
// implementation must pass.
package repotest

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"go.orx.me/apps/butter/internal/repo/linearprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory builds a fresh, empty repository per test.
type Factory func(t *testing.T) linearprocessing.Repository

func received(deliveryID string) *agentsv1.LinearProcessingRecord {
	return &agentsv1.LinearProcessingRecord{
		WorkspaceId: "ws-a", AppId: "app-1", DeliveryId: deliveryID, AgentSessionId: "s-1",
		Status: agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_RECEIVED,
	}
}

// Run exercises the conformance suite.
func Run(t *testing.T, factory Factory) {
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("OneRecordPerDeliveryWithALiveLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		first, action, err := repo.Claim(ctx, received("d-1"), "lease-a", now, now.Add(time.Minute))
		if err != nil || action != linearprocessing.ClaimRunAgent {
			t.Fatalf("first Claim = %v, %v; want ClaimRunAgent", action, err)
		}
		if first.GetId() == "" || first.GetInvocationId() == "" || first.GetAttempts() != 1 {
			t.Fatalf("first = %+v; want an ID, an invocation ID and one attempt", first)
		}
		if !first.GetExpiresAt().AsTime().Equal(now.Add(linearprocessing.RetentionPeriod)) {
			t.Fatalf("expires_at = %v, want 30 days on", first.GetExpiresAt().AsTime())
		}
		if _, _, err := repo.Claim(ctx, received("d-1"), "lease-b", now, now.Add(time.Minute)); !errors.Is(err, linearprocessing.ErrInProgress) {
			t.Fatalf("second Claim during a live lease = %v, want ErrInProgress", err)
		}
		// Once the lease expires a redelivery re-claims the same record.
		again, action, err := repo.Claim(ctx, received("d-1"), "lease-b", now.Add(2*time.Minute), now.Add(3*time.Minute))
		if err != nil || action != linearprocessing.ClaimRunAgent || again.GetId() != first.GetId() || again.GetAttempts() != 2 {
			t.Fatalf("re-claim = %+v, %v, %v; want the same record, attempt 2", again, action, err)
		}
		if again.GetInvocationId() != first.GetInvocationId() {
			t.Fatal("re-claim changed the invocation ID")
		}
	})

	t.Run("RecoveryIsDerivedFromTheStoredState", func(t *testing.T) {
		for _, tc := range []struct {
			name   string
			status agentsv1.LinearProcessingStatus
			output string
			want   linearprocessing.ClaimAction
		}{
			{"processing is reported as interrupted", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_PROCESSING, "", linearprocessing.ClaimReportInterrupted},
			{"ready to deliver resumes delivery", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_READY_TO_DELIVER, "reply", linearprocessing.ClaimResumeDelivery},
			{"failed with output resumes delivery", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED, "reply", linearprocessing.ClaimResumeDelivery},
			{"failed before the agent retries", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED, "", linearprocessing.ClaimRunAgent},
			{"succeeded is acknowledged", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_SUCCEEDED, "reply", linearprocessing.ClaimAcknowledge},
			{"uncertain is acknowledged", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED_UNCERTAIN, "", linearprocessing.ClaimAcknowledge},
			{"cancelled is acknowledged", agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_CANCELLED, "", linearprocessing.ClaimAcknowledge},
		} {
			t.Run(tc.name, func(t *testing.T) {
				repo := factory(t)
				ctx := t.Context()
				record, _, err := repo.Claim(ctx, received("d-1"), "lease-a", now, now.Add(time.Minute))
				if err != nil {
					t.Fatalf("Claim: %v", err)
				}
				record.Status = tc.status
				record.Output = tc.output
				if _, err := repo.UpdateClaimed(ctx, record, "lease-a"); err != nil {
					t.Fatalf("UpdateClaimed: %v", err)
				}
				if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "lease-a"); err != nil {
					t.Fatalf("ReleaseClaim: %v", err)
				}
				got, action, err := repo.Claim(ctx, received("d-1"), "lease-b", now.Add(time.Second), now.Add(time.Minute))
				if err != nil || action != tc.want {
					t.Fatalf("re-claim = %v, %v; want %v", action, err, tc.want)
				}
				if tc.want == linearprocessing.ClaimReportInterrupted {
					if got.GetStatus() != agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED_UNCERTAIN || !got.GetDeadLettered() {
						t.Fatalf("interrupted record = %+v; want FAILED_UNCERTAIN, dead-lettered", got)
					}
					stored, _ := repo.Get(ctx, "ws-a", got.GetId())
					if stored.GetStatus() != agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_FAILED_UNCERTAIN {
						t.Fatal("the interrupted mark was not persisted")
					}
				}
			})
		}
	})

	t.Run("UpdatesAreFencedOnTheLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received("d-1"), "lease-a", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		record.Status = agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_PROCESSING
		if _, err := repo.UpdateClaimed(ctx, record, "stale"); !errors.Is(err, linearprocessing.ErrLeaseLost) {
			t.Fatalf("stale UpdateClaimed = %v, want ErrLeaseLost", err)
		}
		if err := repo.RenewClaim(ctx, "ws-a", record.GetId(), "stale", now.Add(time.Hour)); !errors.Is(err, linearprocessing.ErrLeaseLost) {
			t.Fatalf("stale RenewClaim = %v, want ErrLeaseLost", err)
		}
		if err := repo.RenewClaim(ctx, "ws-a", record.GetId(), "lease-a", now.Add(time.Hour)); err != nil {
			t.Fatalf("RenewClaim: %v", err)
		}
		if _, err := repo.ClaimForResend(ctx, "ws-a", record.GetId(), "lease-b", now.Add(2*time.Minute), now.Add(3*time.Minute)); !errors.Is(err, linearprocessing.ErrInProgress) {
			t.Fatalf("ClaimForResend during a renewed lease = %v, want ErrInProgress", err)
		}
		if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "lease-a"); err != nil {
			t.Fatalf("ReleaseClaim: %v", err)
		}
		if _, err := repo.ClaimForResend(ctx, "ws-a", record.GetId(), "lease-b", now, now.Add(time.Minute)); err != nil {
			t.Fatalf("ClaimForResend after release: %v", err)
		}
	})

	t.Run("ListIsWorkspaceScopedNewestFirstAndFiltered", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		for i, id := range []string{"d-1", "d-2", "d-3"} {
			record := received(id)
			if id == "d-3" {
				record.AppId = "app-2"
			}
			if _, _, err := repo.Claim(ctx, record, "", now.Add(time.Duration(i)*time.Second), now); err != nil {
				t.Fatalf("Claim(%s): %v", id, err)
			}
		}
		other := received("d-x")
		other.WorkspaceId = "ws-b"
		if _, _, err := repo.Claim(ctx, other, "", now, now); err != nil {
			t.Fatalf("Claim(ws-b): %v", err)
		}
		all, err := repo.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a"})
		if err != nil || len(all) != 3 || all[0].GetDeliveryId() != "d-3" {
			t.Fatalf("List = %d records, %v; want 3 newest first", len(all), err)
		}
		byApp, _ := repo.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a", AppID: "app-1"})
		if len(byApp) != 2 {
			t.Fatalf("List by app = %d, want 2", len(byApp))
		}
		limited, _ := repo.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a", Limit: 1})
		if len(limited) != 1 {
			t.Fatalf("List with limit = %d, want 1", len(limited))
		}
		bySession, _ := repo.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a", AgentSessionID: "s-1"})
		if len(bySession) != 3 {
			t.Fatalf("List by session = %d, want 3", len(bySession))
		}
		if none, _ := repo.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a", AgentSessionID: "s-other"}); len(none) != 0 {
			t.Fatalf("List by another session = %d, want 0", len(none))
		}
		byStatus, _ := repo.List(ctx, linearprocessing.Filter{WorkspaceID: "ws-a", Status: agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_SUCCEEDED})
		if len(byStatus) != 0 {
			t.Fatalf("List by status = %d, want 0", len(byStatus))
		}
		if _, err := repo.Get(ctx, "ws-b", all[0].GetId()); !errors.Is(err, linearprocessing.ErrNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrNotFound", err)
		}
	})

	t.Run("OneOfManyClaimsWins", func(t *testing.T) {
		repo := factory(t)
		for round := range 8 {
			delivery := received(fmt.Sprint("d-", 10+round))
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
				} else if !errors.Is(err, linearprocessing.ErrInProgress) {
					t.Errorf("Claim: %v, want ErrInProgress", err)
				}
			}
			record, _, err := repo.Claim(t.Context(), delivery, "late", now, now)
			if !errors.Is(err, linearprocessing.ErrInProgress) || record.GetAttempts() != 1 {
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
		in := received("d-1")
		in.Id, in.InvocationId, in.Error, in.Output = "id", "inv", "失败 \x00", "输出"
		created, _, err := repo.Claim(t.Context(), in, "lease", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		want := proto.Clone(in).(*agentsv1.LinearProcessingRecord)
		want.Attempts, want.CreatedAt, want.UpdatedAt = 1, timestamppb.New(now), timestamppb.New(now)
		want.ExpiresAt = timestamppb.New(now.Add(linearprocessing.RetentionPeriod))
		if !proto.Equal(created, want) {
			t.Errorf("Claim = %v, want %v", created, want)
		}
		if got, err := repo.Get(t.Context(), "ws-a", "id"); err != nil || !proto.Equal(got, want) {
			t.Errorf("Get = %v, %v, want %v", got, err, want)
		}
		for name, update := range map[string]func(*agentsv1.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error){
			"UpdateClaimed": func(r *agentsv1.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error) {
				return repo.UpdateClaimed(t.Context(), r, "lease")
			},
			"Update": func(r *agentsv1.LinearProcessingRecord) (*agentsv1.LinearProcessingRecord, error) {
				return repo.Update(t.Context(), r)
			},
		} {
			want.Status, want.Output = agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_SUCCEEDED, name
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
		if rows, err := repo.List(t.Context(), linearprocessing.Filter{WorkspaceID: "ws-a", Status: want.GetStatus()}); err != nil || len(rows) != 1 {
			t.Errorf("List by the new status = %v, %v", rows, err)
		}
	})

	t.Run("WithoutTheLeaseNothingChanges", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received("d-1"), "lease", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		lost := func(when, ws, id, token string) {
			t.Helper()
			change := proto.Clone(record).(*agentsv1.LinearProcessingRecord)
			change.Id, change.Output = id, "changed"
			if ws == "ws-a" { // the record names its workspace itself
				if _, err := repo.UpdateClaimed(ctx, change, token); !errors.Is(err, linearprocessing.ErrLeaseLost) {
					t.Errorf("%s: UpdateClaimed: %v, want ErrLeaseLost", when, err)
				}
			}
			if err := repo.RenewClaim(ctx, ws, id, token, now.Add(time.Hour)); !errors.Is(err, linearprocessing.ErrLeaseLost) {
				t.Errorf("%s: RenewClaim: %v, want ErrLeaseLost", when, err)
			}
			if err := repo.ReleaseClaim(ctx, ws, id, token); !errors.Is(err, linearprocessing.ErrLeaseLost) {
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
		if _, err := repo.Update(ctx, record); !errors.Is(err, linearprocessing.ErrNotFound) {
			t.Errorf("Update of a missing record: %v, want ErrNotFound", err)
		}
		for _, id := range [][2]string{{"ws-a", "none"}, {"ws-b", record.GetId()}} {
			if _, err := repo.ClaimForResend(ctx, id[0], id[1], "x", now, now.Add(time.Minute)); !errors.Is(err, linearprocessing.ErrNotFound) {
				t.Errorf("ClaimForResend %q: %v, want ErrNotFound", id, err)
			}
		}
	})

	t.Run("AFinishedRecordKeepsNoLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received("d-1"), "first", now, now.Add(time.Second))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		record.Status = agentsv1.LinearProcessingStatus_LINEAR_PROCESSING_STATUS_SUCCEEDED
		if _, err := repo.UpdateClaimed(ctx, record, "first"); err != nil {
			t.Fatalf("UpdateClaimed: %v", err)
		}
		// The first holder died before it released the lease.
		again, action, err := repo.Claim(ctx, received("d-1"), "second", now.Add(time.Minute), now.Add(time.Hour))
		if err != nil || action != linearprocessing.ClaimAcknowledge || again.GetAttempts() != 1 {
			t.Fatalf("Claim = %v, %v, %v, want ClaimAcknowledge at one attempt", again, action, err)
		}
		for _, token := range []string{"first", "second"} {
			if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), token); !errors.Is(err, linearprocessing.ErrLeaseLost) {
				t.Errorf("ReleaseClaim by %s: %v, want ErrLeaseLost", token, err)
			}
		}
		if resend, err := repo.ClaimForResend(ctx, "ws-a", record.GetId(), "third", now.Add(time.Minute), now.Add(time.Hour)); err != nil || resend.GetAttempts() != 2 {
			t.Errorf("ClaimForResend = %v, %v, want a second attempt", resend, err)
		}
	})
}
