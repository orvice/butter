package http

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"go.orx.me/apps/butter/internal/config"
	"go.orx.me/apps/butter/internal/repo/auth"
	"go.orx.me/apps/butter/internal/repo/avatar"
	"go.orx.me/apps/butter/internal/service"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// uploadTestRouter wires UploadHandler with a service that reports Enabled()
// but has no real S3 client, so the auth gate is exercised in isolation —
// the S3 PutObject call (if reached) errors out below the auth check.
func uploadTestRouter(t *testing.T, user *agentsv1.User, workspaceID string) *gin.Engine {
	t.Helper()
	return uploadRouter(service.NewUploadServiceLazy(func() config.StaticConfig {
		return config.StaticConfig{S3Bucket: "test-bucket"}
	}), user, workspaceID)
}

func uploadRouter(svc *service.UploadService, user *agentsv1.User, workspaceID string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		ctx := c.Request.Context()
		if user != nil {
			ctx = auth.WithAuthenticated(ctx, user, &auth.Session{})
		}
		if workspaceID != "" {
			ctx = workspace.WithID(ctx, workspaceID)
		}
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	})
	NewUploadHandler(svc).Register(r)
	return r
}

// owners is a store that notes for whom each avatar counts.
type owners struct {
	avatar.Repository
	noted []avatar.Owner
}

func (o *owners) Store(_ context.Context, owner avatar.Owner, _ avatar.Picture, _ []string) error {
	o.noted = append(o.noted, owner)
	return nil
}

func (o *owners) ListAgents(context.Context, string) ([]*agentsv1.Agent, error) { return nil, nil }

func (o *owners) GetUser(context.Context, string) (*agentsv1.User, error) {
	return nil, auth.ErrUserNotFound
}

// What counts for nobody is never deleted, so only admins may store that.
func TestUploadAvatar_CountsForAnOwner(t *testing.T) {
	member, admin := &agentsv1.User{Id: "u1", Role: "user"}, &agentsv1.User{Id: "a1", Role: "admin"}
	ws, self := avatar.Owner{WorkspaceID: "ws1"}, avatar.Owner{UserID: "u1"}
	for _, tc := range []struct {
		route     string
		user      *agentsv1.User
		workspace string
		want      avatar.Owner
	}{
		{"", member, "ws1", self},
		{"/user/u1", member, "ws1", self},
		{"/user/u1", admin, "", self},
		{"/agent/not-yet-there", member, "ws1", ws},
		{"/agent/not-yet-there", admin, "ws1", ws},
	} {
		store := &owners{}
		svc := service.NewUploadService(config.StaticConfig{S3Bucket: "test-bucket"})
		svc.SetAvatars(store, store, store)
		body, ct := multipartImage(t)
		req := httptest.NewRequest(http.MethodPost, "/api/uploads/avatar"+tc.route, body)
		req.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		uploadRouter(svc, tc.user, tc.workspace).ServeHTTP(w, req)
		if w.Code != http.StatusOK || len(store.noted) != 1 || store.noted[0] != tc.want {
			t.Errorf("%q by %s: %d %s, counted for %+v", tc.route, tc.user.GetId(), w.Code, w.Body, store.noted)
		}
	}
}

func multipartImage(t *testing.T) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	w := multipart.NewWriter(body)
	if err := w.WriteField("content_type", "image/png"); err != nil {
		t.Fatalf("write content type: %v", err)
	}
	part, err := w.CreateFormFile("file", "icon.png")
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write([]byte("\x89PNG\r\n\x1a\n")); err != nil {
		t.Fatalf("write image bytes: %v", err)
	}
	if err := w.Close(); err != nil {
		t.Fatalf("close writer: %v", err)
	}
	return body, w.FormDataContentType()
}

func TestUploadAvatarFor_AgentAllowsNonAdmin(t *testing.T) {
	r := uploadTestRouter(t, &agentsv1.User{Id: "u1", Role: "user"}, "ws1")
	body, ct := multipartImage(t)

	req := httptest.NewRequest(http.MethodPost, "/api/uploads/avatar/agent/my-agent", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code == http.StatusForbidden {
		t.Fatalf("non-admin should be allowed to upload agent icon; got 403 body=%s", w.Body.String())
	}
}

func TestUploadAvatarFor_AgentRequiresWorkspace(t *testing.T) {
	r := uploadTestRouter(t, &agentsv1.User{Id: "u1", Role: "user"}, "")
	body, ct := multipartImage(t)

	req := httptest.NewRequest(http.MethodPost, "/api/uploads/avatar/agent/my-agent", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("agent avatar upload without workspace should 403; got %d body=%s", w.Code, w.Body.String())
	}
}

func TestUploadAvatarFor_UserRequiresSelf(t *testing.T) {
	r := uploadTestRouter(t, &agentsv1.User{Id: "u1", Role: "user"}, "")
	body, ct := multipartImage(t)

	req := httptest.NewRequest(http.MethodPost, "/api/uploads/avatar/user/u2", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("non-admin uploading other user's avatar should 403; got %d body=%s", w.Code, w.Body.String())
	}
}

func TestUploadAvatarFor_OtherKindRequiresAdmin(t *testing.T) {
	r := uploadTestRouter(t, &agentsv1.User{Id: "u1", Role: "user"}, "")
	body, ct := multipartImage(t)

	req := httptest.NewRequest(http.MethodPost, "/api/uploads/avatar/workspace/ws1", body)
	req.Header.Set("Content-Type", ct)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("non-admin uploading workspace avatar should 403; got %d body=%s", w.Code, w.Body.String())
	}
}
