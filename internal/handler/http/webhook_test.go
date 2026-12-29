package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
)

// repositoryFake reads a delivery that is signed "ok" and takes a second for a
// sync.
type repositoryFake struct {
	running, most, syncs atomic.Int32
	err                  error
}

func (f *repositoryFake) VerifyWebhookSignature(_ context.Context, _ string, body io.Reader, signature, _ string) (bool, error) {
	if signature == "" {
		return false, nil
	}
	_, err := io.Copy(io.Discard, body)
	return signature == "ok", err
}

func (f *repositoryFake) TriggerSyncAndPublish(context.Context, string) error {
	f.most.Store(max(f.most.Load(), f.running.Add(1)))
	defer f.running.Add(-1)
	time.Sleep(time.Second)
	f.syncs.Add(1)
	return f.err
}

func deliverPush(h *WebhookHandler, workspace, signature string, body io.Reader) int {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST(repositoryWebhookPrefix+":workspace_id", h.Handle)
	req := httptest.NewRequest(http.MethodPost, repositoryWebhookPrefix+workspace, body)
	req.Header.Set("X-Hub-Signature-256", signature)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w.Code
}

type endless struct{ read int64 }

func (e *endless) Read(p []byte) (int, error) { e.read += int64(len(p)); return len(p), nil }

func TestRepositoryWebhookReadsNoMoreThanAGitHostSends(t *testing.T) {
	h, body := NewWebhookHandler(&repositoryFake{}), &endless{}
	if got := deliverPush(h, "ws", "", body); got != http.StatusForbidden || body.read > 0 {
		t.Errorf("without a signature: %d after %d bytes", got, body.read)
	}
	if got := deliverPush(h, "ws", "ok", body); got != http.StatusRequestEntityTooLarge || body.read > repositoryMaxWebhookBytes+1<<20 {
		t.Errorf("without an end: %d after %d bytes", got, body.read)
	}
	if got := deliverPush(h, "ws", "ok", io.LimitReader(&endless{}, repositoryMaxWebhookBytes)); got != http.StatusOK {
		t.Errorf("as large as allowed: %d", got)
	}
}

// Two syncs of one workspace at a time could leave the older commit in use.
func TestRepositoryWebhookSyncsAWorkspaceOnceAtATime(t *testing.T) {
	for name, err := range map[string]error{"that work": nil, "that fail": errors.New("no")} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				f := &repositoryFake{err: err}
				h := NewWebhookHandler(f)
				push := func(workspace string) {
					if got := deliverPush(h, workspace, "ok", strings.NewReader("{}")); got != http.StatusOK {
						t.Errorf("got %d", got)
					}
				}
				push("ws")
				synctest.Wait()
				for range 5 { // while the first sync runs, which may not see them
					push("ws")
				}
				time.Sleep(5 * time.Second)
				if f.syncs.Load() != 2 || f.most.Load() != 1 {
					t.Errorf("6 pushes led to %d syncs, up to %d at a time", f.syncs.Load(), f.most.Load())
				}
				push("ws")
				push("other")
				time.Sleep(5 * time.Second)
				if f.syncs.Load() != 4 || f.most.Load() != 2 {
					t.Errorf("a push for each of two workspaces led to %d syncs, up to %d at a time", f.syncs.Load()-2, f.most.Load())
				}
			})
		})
	}
}
