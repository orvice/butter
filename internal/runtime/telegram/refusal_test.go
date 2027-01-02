package telegram

// Limit tests (ADR-0024): a message that a limit of its workspace keeps from
// running is answered where it was sent, and never runs later by itself.

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"

	invocationmemory "go.orx.me/apps/butter/internal/repo/invocation/memory"
	"go.orx.me/apps/butter/internal/repo/quota"
	quotamemory "go.orx.me/apps/butter/internal/repo/quota/memory"
	telegramprocessingmemory "go.orx.me/apps/butter/internal/repo/telegramprocessing/memory"
	"go.orx.me/apps/butter/internal/runtime/admission"
	"go.orx.me/apps/butter/internal/storagequota"
	"go.orx.me/apps/butter/internal/telegramapi"
	"go.orx.me/apps/butter/internal/telegramqueue"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

const (
	concurrentRuns = agentsv1.QuotaResource_QUOTA_RESOURCE_CONCURRENT_RUNS
	runsPerDay     = agentsv1.QuotaResource_QUOTA_RESOURCE_RUNS_PER_DAY

	succeeded = agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_SUCCEEDED
)

// fullFixture is a worker with the real runner, whose workspace has used up a limit of
// one.
type fullFixture struct {
	*orchestratorFixture
	records *telegramprocessingmemory.Store
	pi      *telegramPiClient
	queue   *fakeWorkerQueue
	worker  *Worker
	limits  *quotamemory.Store
	runs    *invocationmemory.Store
	event   *telegramqueue.Event
}

func newFullFixture(t *testing.T, used agentsv1.QuotaResource) *fullFixture {
	t.Helper()
	fx, records := newRecoveryFixture(t)
	full := &fullFixture{
		orchestratorFixture: fx, records: records, pi: &telegramPiClient{}, queue: &fakeWorkerQueue{},
		limits: quotamemory.New(), runs: invocationmemory.New(),
		event: fx.eventForStored(message(realUser, "hello", "")),
	}
	if _, err := full.limits.Change(t.Context(), "", quota.Limits{used: {Max: 1}}, nil); err != nil {
		t.Fatal(err)
	}
	gate := admission.New(full.limits, full.runs, admission.NewMemory(time.Minute))
	switch used {
	case concurrentRuns:
		other, err := gate.Admit(t.Context(), "ws-a", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(other.Release)
	case runsPerDay:
		if err := full.runs.Save(t.Context(), &agentsv1.Invocation{Id: "earlier", WorkspaceId: "ws-a", StartedAt: timestamppb.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	agents := piRunner(t, full.pi, "support")
	agents.SetInvocationRecorder(full.runs)
	agents.SetAdmission(gate)
	fx.orchestrator.runner = agents
	full.worker = NewWorker(full.queue, fx.orchestrator, "worker-a")
	return full
}

// deliver hands the event to the worker as the queue does, and returns how often it
// was acknowledged by now.
func (fx *fullFixture) deliver(t *testing.T) int {
	t.Helper()
	fx.worker.processOne(t.Context(), telegramqueue.Delivery{ID: "1-0", Event: fx.event})
	_, acked := fx.queue.snapshot()
	return len(acked)
}

func (fx *fullFixture) makeRoom(t *testing.T) {
	t.Helper()
	if _, err := fx.limits.Change(t.Context(), "", nil, []agentsv1.QuotaResource{concurrentRuns, runsPerDay}); err != nil {
		t.Fatal(err)
	}
}

func (fx *fullFixture) submitted() int {
	_, submits := fx.pi.snapshot()
	return len(submits)
}

// counted is what counts for the limit of 24 hours.
func (fx *fullFixture) counted(t *testing.T) int64 {
	t.Helper()
	n, err := fx.runs.CountStartedSince(t.Context(), "ws-a", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return n["ws-a"]
}

func TestALimitOnRunsIsAnsweredInTheTopicAndTheMessageNeverRuns(t *testing.T) {
	for used, reason := range map[agentsv1.QuotaResource]string{
		concurrentRuns: "at most 1 agent runs at the same time per workspace, and 1 are in use",
		runsPerDay:     "at most 1 agent runs in 24 hours per workspace, and 1 are in use",
	} {
		t.Run(used.String(), func(t *testing.T) {
			fx := newFullFixture(t, used)
			before := fx.counted(t)
			if acked := fx.deliver(t); acked != 1 {
				t.Fatalf("acknowledged %d times, want the refused event acknowledged", acked)
			}
			sent := fx.bots.Sent()
			if len(sent) != 1 || sent[0].Params.MessageThreadID != "42" || sent[0].Params.ReplyToMessageID != "9" {
				t.Fatalf("sent = %+v, want one reply to the message in its topic", sent)
			}
			if !strings.Contains(sent[0].Params.Text, "Not run") || !strings.Contains(sent[0].Params.Text, reason) {
				t.Errorf("answer = %q, want that nothing ran and %q", sent[0].Params.Text, reason)
			}
			record := onlyRecord(t, fx.records)
			if record.GetStatus() != succeeded || record.GetDeadLettered() || record.GetError() != "" || !strings.Contains(record.GetOutput(), reason) {
				t.Errorf("record = %+v, want it answered with the reason", record)
			}

			fx.makeRoom(t)
			if acked := fx.deliver(t); acked != 2 {
				t.Fatalf("acknowledged %d times, want the redelivery acknowledged, too", acked)
			}
			if n := len(fx.bots.Sent()); n != 1 || fx.submitted() != 0 {
				t.Errorf("after the redelivery %d messages were sent and %d runs started, want 1 and 0", n, fx.submitted())
			}
			if after := fx.counted(t); after != before {
				t.Errorf("%d runs count, want the %d from before", after, before)
			}
		})
	}
}

func TestAnUndeliveredRefusalIsSentLaterWithoutRunning(t *testing.T) {
	fx := newFullFixture(t, runsPerDay)
	fx.bots.OnSend(func(int, telegramapi.SendMessageParams) error {
		return &telegramapi.APIError{Code: 500, Description: "Internal Server Error"}
	})
	if acked := fx.deliver(t); acked != 0 {
		t.Fatal("the event was acknowledged although nobody got an answer")
	}
	failed := onlyRecord(t, fx.records)
	if failed.GetStatus() != agentsv1.TelegramProcessingStatus_TELEGRAM_PROCESSING_STATUS_FAILED || failed.GetDeadLettered() || len(failed.GetSegments()) != 1 {
		t.Fatalf("record = %+v, want the answer kept for a resend", failed)
	}

	fx.bots.OnSend(nil)
	fx.makeRoom(t)
	before := len(fx.bots.Sent())
	if acked := fx.deliver(t); acked != 1 {
		t.Fatalf("acknowledged %d times after the delivery, want 1", acked)
	}
	sent := fx.bots.Sent()[before:]
	if len(sent) != 1 || !strings.Contains(sent[0].Params.Text, "Not run") || fx.submitted() != 0 {
		t.Fatalf("sent = %+v with %d runs, want the refusal and no run", sent, fx.submitted())
	}
	if got := onlyRecord(t, fx.records).GetStatus(); got != succeeded {
		t.Errorf("status = %s, want SUCCEEDED", got)
	}
}

// The limit on storage refuses a photo before the run. Trying again makes no room.
func TestAPhotoWithoutRoomIsAnsweredWithoutRetries(t *testing.T) {
	for name, tc := range map[string]struct {
		said      string // of the size
		downloads int
	}{"its size is known": {`,"file_size":20480`, 0}, "Telegram does not say its size": {"", 1}} {
		t.Run(name, func(t *testing.T) {
			fx, records := newRecoveryFixture(t)
			limits := quotamemory.New()
			if _, err := limits.Change(t.Context(), "", quota.Limits{agentsv1.QuotaResource_QUOTA_RESOURCE_STORAGE_BYTES: {Max: 1 << 10}}, nil); err != nil {
				t.Fatal(err)
			}
			fx.orchestrator.SetImageCheck(storagequota.New(limits))
			client := &fakeFileClient{file: telegramapi.File{FileID: "large", FilePath: "photos/file_1.png"}, data: append(slices.Clone(pngBytes), make([]byte, 20<<10)...)}
			fx.orchestrator.SetFileClientFactory(func(context.Context, string, string) (telegramapi.FileClient, error) { return client, nil })
			event := fx.eventForStored(strings.Replace(photoUpdate("what is this?"), `,"file_size":2048`, tc.said, 1))
			for range 2 { // as the queue does with what is not acknowledged
				if err := fx.orchestrator.Handle(t.Context(), event); err != nil {
					t.Fatalf("Handle = %v, want the event acknowledged", err)
				}
			}
			if client.downloads != tc.downloads || len(fx.agents.calls) != 0 {
				t.Errorf("%d downloads and %d runs, want %d and none", client.downloads, len(fx.agents.calls), tc.downloads)
			}
			sent := fx.bots.Sent()
			if len(sent) != 1 || sent[0].Params.MessageThreadID != "42" {
				t.Fatalf("sent = %+v, want one answer in the topic", sent)
			}
			record := onlyRecord(t, records)
			if out := record.GetOutput(); !strings.HasPrefix(out, "Not run — limit reached: at most 1.0 KiB of storage") || record.GetStatus() != succeeded {
				t.Errorf("record = %+v, want it answered with the reason", record)
			}
			// A text needs no room.
			text := fx.eventForStored(message(realUser, "hello", ""))
			text.UpdateID++
			if err := fx.orchestrator.Handle(t.Context(), text); err != nil || len(fx.agents.calls) != 1 {
				t.Errorf("a text: %v, %d runs", err, len(fx.agents.calls))
			}
		})
	}
}
