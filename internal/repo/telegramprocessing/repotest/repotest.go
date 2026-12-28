// Package repotest is a conformance suite every telegramprocessing.Repository
// implementation must pass.
package repotest

import (
	"errors"
	"testing"
	"time"

	"go.orx.me/apps/butter/internal/repo/telegramprocessing"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// Factory builds a fresh, empty repository per test.
type Factory func(t *testing.T) telegramprocessing.Repository

func received(updateID int64) *agentsv1.TelegramProcessingRecord {
	return &agentsv1.TelegramProcessingRecord{
		WorkspaceId: "ws-a",
		ChannelId:   "channel-a",
		UpdateId:    updateID,
		Status:      agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_RECEIVED,
	}
}

// Run exercises the conformance suite.
func Run(t *testing.T, factory Factory) {
	now := time.Now().UTC().Truncate(time.Millisecond)

	t.Run("OneRecordPerUpdateWithALiveLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		first, action, err := repo.Claim(ctx, received(1), "lease-a", now, now.Add(time.Minute))
		if err != nil || action != telegramprocessing.ClaimRunAgent {
			t.Fatalf("first Claim = %v, %v; want ClaimRunAgent", action, err)
		}
		if first.GetId() == "" || first.GetInvocationId() == "" || first.GetAttempts() != 1 {
			t.Fatalf("first = %+v; want an ID, an invocation ID and one attempt", first)
		}
		if !first.GetExpiresAt().AsTime().Equal(now.Add(telegramprocessing.RetentionPeriod)) {
			t.Fatalf("expires_at = %v, want 30 days on", first.GetExpiresAt().AsTime())
		}
		if _, _, err := repo.Claim(ctx, received(1), "lease-b", now.Add(time.Second), now.Add(time.Minute)); !errors.Is(err, telegramprocessing.ErrInProgress) {
			t.Fatalf("second Claim during a live lease = %v, want ErrInProgress", err)
		}
		again, action, err := repo.Claim(ctx, received(1), "lease-b", now.Add(2*time.Minute), now.Add(3*time.Minute))
		if err != nil || action != telegramprocessing.ClaimRunAgent || again.GetId() != first.GetId() || again.GetAttempts() != 2 {
			t.Fatalf("re-claim = %+v, %v, %v; want the same record, attempt 2", again, action, err)
		}
		if again.GetInvocationId() != first.GetInvocationId() {
			t.Fatal("re-claim changed the invocation ID")
		}
	})

	t.Run("RecoveryIsDerivedFromTheStoredState", func(t *testing.T) {
		for _, tc := range []struct {
			name     string
			status   agentsv1.TelegramProcessingStatus
			output   string
			segments bool
			want     telegramprocessing.ClaimAction
		}{
			{"received retries the agent", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_RECEIVED, "", false, telegramprocessing.ClaimRunAgent},
			{"processing becomes uncertain", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_PROCESSING, "", false, telegramprocessing.ClaimAcknowledge},
			{"ready to deliver resumes delivery", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER, "reply", true, telegramprocessing.ClaimResumeDelivery},
			// Telegram only resumes when the response was also split into
			// segments; output alone leaves nothing to send.
			{"failed with output and segments resumes delivery", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED, "reply", true, telegramprocessing.ClaimResumeDelivery},
			{"failed with output but no segments retries", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED, "reply", false, telegramprocessing.ClaimRunAgent},
			{"failed before the agent retries", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED, "", false, telegramprocessing.ClaimRunAgent},
			{"succeeded is acknowledged", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_SUCCEEDED, "reply", true, telegramprocessing.ClaimAcknowledge},
			{"uncertain is acknowledged", agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED_UNCERTAIN, "", false, telegramprocessing.ClaimAcknowledge},
		} {
			t.Run(tc.name, func(t *testing.T) {
				repo := factory(t)
				ctx := t.Context()
				record, _, err := repo.Claim(ctx, received(7), "lease-a", now, now.Add(time.Minute))
				if err != nil {
					t.Fatalf("Claim: %v", err)
				}
				record.Status = tc.status
				record.Output = tc.output
				if tc.segments {
					record.Segments = []*agentsv1.TelegramDeliverySegment{{Text: tc.output, Status: "pending"}}
				}
				if _, err := repo.UpdateClaimed(ctx, record, "lease-a"); err != nil {
					t.Fatalf("UpdateClaimed: %v", err)
				}
				if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "lease-a"); err != nil {
					t.Fatalf("ReleaseClaim: %v", err)
				}
				got, action, err := repo.Claim(ctx, received(7), "lease-b", now.Add(time.Second), now.Add(time.Minute))
				if err != nil || action != tc.want {
					t.Fatalf("re-claim = %v, %v; want %v", action, err, tc.want)
				}
				if tc.status == agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_PROCESSING {
					if got.GetStatus() != agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED_UNCERTAIN || !got.GetDeadLettered() {
						t.Fatalf("interrupted record = %+v; want FAILED_UNCERTAIN, dead-lettered", got)
					}
					stored, _ := repo.Get(ctx, "ws-a", got.GetId())
					if stored.GetStatus() != agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED_UNCERTAIN {
						t.Fatal("the interrupted mark was not persisted")
					}
				}
			})
		}
	})

	t.Run("UpdatesAreFencedOnTheLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received(3), "lease-a", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		record.Status = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_PROCESSING
		if _, err := repo.UpdateClaimed(ctx, record, "stale"); !errors.Is(err, telegramprocessing.ErrLeaseLost) {
			t.Fatalf("stale UpdateClaimed = %v, want ErrLeaseLost", err)
		}
		if err := repo.RenewClaim(ctx, "ws-a", record.GetId(), "stale", now.Add(time.Hour)); !errors.Is(err, telegramprocessing.ErrLeaseLost) {
			t.Fatalf("stale RenewClaim = %v, want ErrLeaseLost", err)
		}
		if err := repo.RenewClaim(ctx, "ws-a", record.GetId(), "lease-a", now.Add(time.Hour)); err != nil {
			t.Fatalf("RenewClaim: %v", err)
		}
		if _, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "lease-b", now.Add(2*time.Minute), now.Add(3*time.Minute)); !errors.Is(err, telegramprocessing.ErrInProgress) {
			t.Fatalf("ClaimDelivery during a renewed lease = %v, want ErrInProgress", err)
		}
		if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "lease-a"); err != nil {
			t.Fatalf("ReleaseClaim: %v", err)
		}
		if _, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "lease-b", now.Add(4*time.Minute), now.Add(5*time.Minute)); err != nil {
			t.Fatalf("ClaimDelivery after release: %v", err)
		}
	})

	t.Run("OperatorDeliveryAndQueueClaimsShareOneLease", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received(4), "lease-agent", now, now.Add(time.Minute))
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		record.Output = "complete output"
		record.Status = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER
		record.Segments = []*agentsv1.TelegramDeliverySegment{{Text: "complete output", Status: "pending"}}
		if _, err := repo.UpdateClaimed(ctx, record, "lease-agent"); err != nil {
			t.Fatalf("persist output: %v", err)
		}
		if err := repo.ReleaseClaim(ctx, "ws-a", record.GetId(), "lease-agent"); err != nil {
			t.Fatalf("release agent claim: %v", err)
		}
		if _, err := repo.ClaimDelivery(ctx, "ws-a", record.GetId(), "lease-operator", now.Add(time.Second), now.Add(time.Minute)); err != nil {
			t.Fatalf("operator claim: %v", err)
		}
		if _, _, err := repo.Claim(ctx, received(4), "lease-queue", now.Add(2*time.Second), now.Add(time.Minute)); !errors.Is(err, telegramprocessing.ErrInProgress) {
			t.Fatalf("queue claim while an operator holds it = %v, want ErrInProgress", err)
		}
	})

	t.Run("UpdateWithoutALeaseStillNeedsTheRecord", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		record, _, err := repo.Claim(ctx, received(5), "", now, now)
		if err != nil {
			t.Fatalf("Claim: %v", err)
		}
		record.Status = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER
		stored, err := repo.Update(ctx, record)
		if err != nil {
			t.Fatalf("Update: %v", err)
		}
		if stored.GetStatus() != agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_READY_TO_DELIVER {
			t.Fatalf("status = %v, want READY_TO_DELIVER", stored.GetStatus())
		}
		missing := received(6)
		missing.Id = "missing"
		if _, err := repo.Update(ctx, missing); !errors.Is(err, telegramprocessing.ErrNotFound) {
			t.Fatalf("Update of a missing record = %v, want ErrNotFound", err)
		}
	})

	t.Run("ListIsWorkspaceScopedNewestFirstAndFiltered", func(t *testing.T) {
		repo := factory(t)
		ctx := t.Context()
		for i, updateID := range []int64{1, 2, 3} {
			record := received(updateID)
			if updateID == 3 {
				record.ChannelId = "channel-b"
			}
			if _, _, err := repo.Claim(ctx, record, "", now.Add(time.Duration(i)*time.Second), now); err != nil {
				t.Fatalf("Claim(%d): %v", updateID, err)
			}
		}
		other := received(9)
		other.WorkspaceId = "ws-b"
		if _, _, err := repo.Claim(ctx, other, "", now, now); err != nil {
			t.Fatalf("Claim(ws-b): %v", err)
		}
		all, err := repo.List(ctx, telegramprocessing.Filter{WorkspaceID: "ws-a"})
		if err != nil || len(all) != 3 || all[0].GetUpdateId() != 3 {
			t.Fatalf("List = %d records, %v; want 3 newest first", len(all), err)
		}
		byChannel, _ := repo.List(ctx, telegramprocessing.Filter{WorkspaceID: "ws-a", ChannelID: "channel-a"})
		if len(byChannel) != 2 {
			t.Fatalf("List by channel = %d, want 2", len(byChannel))
		}
		limited, _ := repo.List(ctx, telegramprocessing.Filter{WorkspaceID: "ws-a", Limit: 1})
		if len(limited) != 1 {
			t.Fatalf("List with limit = %d, want 1", len(limited))
		}
		byStatus, _ := repo.List(ctx, telegramprocessing.Filter{WorkspaceID: "ws-a", Status: agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_SUCCEEDED})
		if len(byStatus) != 0 {
			t.Fatalf("List by status = %d, want 0", len(byStatus))
		}
		if _, err := repo.Get(ctx, "ws-b", all[0].GetId()); !errors.Is(err, telegramprocessing.ErrNotFound) {
			t.Fatalf("cross-workspace Get = %v, want ErrNotFound", err)
		}
	})
}
