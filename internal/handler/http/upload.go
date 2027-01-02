package http

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/avatar"
	"go.orx.me/apps/butter/internal/service"
	"go.orx.me/apps/butter/internal/workspace"
)

// UploadHandler exposes HTTP endpoints for uploading user/agent avatars and
// other static assets to the configured S3-backed object store.
//
// All endpoints live under /api/uploads so they sit behind the same
// authentication middleware as the rest of the API.
type UploadHandler struct {
	svc *service.UploadService
}

// NewUploadHandler wires the HTTP layer to the upload service. If svc is nil
// (no S3 configured), the handler still registers routes but returns 503.
func NewUploadHandler(svc *service.UploadService) *UploadHandler {
	return &UploadHandler{svc: svc}
}

// Register mounts the upload endpoints on the given engine.
func (h *UploadHandler) Register(r *gin.Engine) {
	g := r.Group("/api/uploads")
	g.POST("/avatar", h.UploadAvatar)
	g.POST("/avatar/:owner_kind/:owner_id", h.UploadAvatarFor)
	g.POST("/static", h.UploadStatic)
}

// UploadAvatar uploads an avatar for the currently authenticated user.
// Expects multipart/form-data with a file field named "file".
func (h *UploadHandler) UploadAvatar(c *gin.Context) {
	if !h.enabled(c) {
		return
	}
	user, ok := auth.UserFromContext(c.Request.Context())
	if !ok {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
		return
	}
	h.handleAvatar(c, avatar.Owner{UserID: user.GetId()}, "user", user.GetId())
}

// UploadAvatarFor uploads an avatar for an arbitrary owner.
//
// Authorization order matters: callers authenticated via the root API token
// (ops/automation) have `auth.IsAdmin` true but no `UserFromContext`. They
// must still be able to set avatars for any owner, so admin is checked
// first.
//
// For session users the rules mirror the corresponding entity's write
// authorization:
//   - owner_kind=user → self only (admins fall under the IsAdmin branch)
//   - owner_kind=agent → any authenticated workspace member, matching
//     AgentService.CreateAgent/UpdateAgent which only require a workspace
//     context (no admin gate). Without this, regular members can create
//     an agent but get 403 when uploading its icon. The agent need not
//     exist: clients upload the icon before they create it. What bounds the
//     icons is that few that no agent of the workspace shows are kept.
//   - anything else (workspace, etc.) requires admin
func (h *UploadHandler) UploadAvatarFor(c *gin.Context) {
	if !h.enabled(c) {
		return
	}
	ownerKind := c.Param("owner_kind")
	ownerID := c.Param("owner_id")
	if ownerKind == "" || ownerID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "owner_kind and owner_id are required"})
		return
	}
	ctx := c.Request.Context()
	if !auth.IsAdmin(ctx) {
		user, ok := auth.UserFromContext(ctx)
		if !ok {
			c.JSON(http.StatusUnauthorized, gin.H{"error": "authentication required"})
			return
		}
		switch ownerKind {
		case "user":
			if user.GetId() != ownerID {
				c.JSON(http.StatusForbidden, gin.H{"error": "admin role required"})
				return
			}
		case "agent":
			if _, ok := workspace.FromContext(ctx); !ok {
				c.JSON(http.StatusForbidden, gin.H{"error": "workspace required"})
				return
			}
		default:
			c.JSON(http.StatusForbidden, gin.H{"error": "admin role required"})
			return
		}
	}
	h.handleAvatar(c, avatarOwner(ctx, ownerKind, ownerID), ownerKind, ownerID)
}

// avatarOwner returns for whom an avatar counts. There is nobody for the other kinds,
// and for the icon of an agent without a workspace. Only admins can upload those.
func avatarOwner(ctx context.Context, ownerKind, ownerID string) avatar.Owner {
	switch ownerKind {
	case "user":
		return avatar.Owner{UserID: ownerID}
	case "agent":
		workspaceID, _ := workspace.FromContext(ctx)
		return avatar.Owner{WorkspaceID: workspaceID}
	}
	return avatar.Owner{}
}

// UploadStatic uploads an arbitrary static asset. Admin only.
func (h *UploadHandler) UploadStatic(c *gin.Context) {
	if !h.enabled(c) {
		return
	}
	if !auth.IsAdmin(c.Request.Context()) {
		c.JSON(http.StatusForbidden, gin.H{"error": "admin role required"})
		return
	}
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file field is required"})
		return
	}
	name := strings.TrimSpace(c.PostForm("name"))
	if name == "" {
		name = file.Filename
	}
	if name == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "name is required"})
		return
	}
	contentType := c.PostForm("content_type")
	if contentType == "" {
		contentType = file.Header.Get("Content-Type")
	}
	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot open uploaded file"})
		return
	}
	defer f.Close()

	res, err := h.svc.UploadStatic(c.Request.Context(), name, contentType, f)
	if err != nil {
		writeUploadError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *UploadHandler) handleAvatar(c *gin.Context, owner avatar.Owner, ownerKind, ownerID string) {
	file, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file field is required"})
		return
	}
	contentType := file.Header.Get("Content-Type")
	if ct := c.PostForm("content_type"); ct != "" {
		contentType = ct
	}
	f, err := file.Open()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "cannot open uploaded file"})
		return
	}
	defer f.Close()

	res, err := h.svc.UploadAvatar(c.Request.Context(), owner, ownerKind, ownerID, contentType, f)
	if err != nil {
		writeUploadError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func (h *UploadHandler) enabled(c *gin.Context) bool {
	if h.svc == nil || !h.svc.Enabled() {
		c.JSON(http.StatusServiceUnavailable, gin.H{
			"error": "static storage is not configured; set store.s3 and static.s3_bucket in config",
		})
		return false
	}
	return true
}

func writeUploadError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrUploadDisabled):
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrUploadTooLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": err.Error()})
	case errors.Is(err, service.ErrUnsupportedContentType):
		c.JSON(http.StatusUnsupportedMediaType, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}
