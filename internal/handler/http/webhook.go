package http

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"

	"butterfly.orx.me/core/log"
	"github.com/gin-gonic/gin"
)

// repositoryWebhookPrefix is what the auth middleware lets through
// unauthenticated. The workspace follows.
const repositoryWebhookPrefix = "/api/webhooks/repository/"

// repositoryMaxWebhookBytes is the most that GitHub sends.
const repositoryMaxWebhookBytes = 25 << 20

// WebhookSyncTrigger verifies webhook signatures and triggers
// sync + publish for a workspace.
type WebhookSyncTrigger interface {
	// VerifyWebhookSignature reads the body only as far as the signature
	// needs it. The error is one of reading.
	VerifyWebhookSignature(ctx context.Context, ws string, body io.Reader, signatureHeader, tokenHeader string) (bool, error)
	TriggerSyncAndPublish(ctx context.Context, ws string) error
}

// WebhookHandler receives repository push events from GitHub or GitLab
// webhooks and triggers synchronization + publication.
type WebhookHandler struct {
	trigger WebhookSyncTrigger

	mu sync.Mutex
	// syncing has the workspaces with a sync under way, and whether another
	// has to follow because of a push that it may not have seen.
	syncing map[string]bool
}

func NewWebhookHandler(trigger WebhookSyncTrigger) *WebhookHandler {
	return &WebhookHandler{trigger: trigger, syncing: map[string]bool{}}
}

func (h *WebhookHandler) Register(r *gin.Engine) {
	r.POST(repositoryWebhookPrefix+":workspace_id", h.Handle)
}

// Handle processes incoming webhook payloads. It takes nothing from the payload,
// which is therefore never held in memory.
func (h *WebhookHandler) Handle(c *gin.Context) {
	ctx, ws := c.Request.Context(), c.Param("workspace_id")
	body := http.MaxBytesReader(c.Writer, c.Request.Body, repositoryMaxWebhookBytes)
	ok, err := h.trigger.VerifyWebhookSignature(ctx, ws, body, c.GetHeader("X-Hub-Signature-256"), c.GetHeader("X-Gitlab-Token"))
	if err == nil && ok {
		// GitLab's token does not cover the body. A sender whose body is not
		// read may lose the connection before it sees the answer.
		_, err = io.Copy(io.Discard, body)
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "payload too large"})
		return
	case err != nil:
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot read body"})
		return
	case !ok:
		c.JSON(http.StatusForbidden, gin.H{"error": "invalid signature"})
		return
	}

	log.FromContext(ctx).Info("webhook received, triggering sync", "workspace_id", ws)
	h.sync(context.WithoutCancel(ctx), ws)
	c.JSON(http.StatusOK, gin.H{"status": "accepted"})
}

// sync syncs the workspace in the background, once at a time: of two at once, the
// one that saw the older commit could finish last.
func (h *WebhookHandler) sync(ctx context.Context, ws string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, running := h.syncing[ws]; running {
		h.syncing[ws] = true
		return
	}
	h.syncing[ws] = false
	go func() {
		for again := true; again; {
			if err := h.trigger.TriggerSyncAndPublish(ctx, ws); err != nil {
				log.FromContext(ctx).Error("webhook-triggered sync failed", "workspace_id", ws, "err", err)
			}
			h.mu.Lock()
			if again = h.syncing[ws]; again {
				h.syncing[ws] = false
			} else {
				delete(h.syncing, ws)
			}
			h.mu.Unlock()
		}
	}()
}
