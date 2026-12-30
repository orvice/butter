package application

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/adk/v2/session"

	"go.orx.me/apps/butter/internal/repo/auth"
	sessionmemory "go.orx.me/apps/butter/internal/runtime/session/memory"
	"go.orx.me/apps/butter/internal/workspace"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// recordStore is the title and read-state store over a session store.
type recordStore struct{ *sessionmemory.Store }

func (s recordStore) SetSessionTitle(ctx context.Context, app, user, id, title string) (*agentsv1.SessionInfo, error) {
	r, err := s.Store.SetSessionTitle(ctx, app, user, id, title)
	if err != nil {
		return nil, ErrSessionNotFound
	}
	return &agentsv1.SessionInfo{Title: r.Title, WorkspaceId: r.WorkspaceID}, nil
}

func (s recordStore) SetSessionTitleIfEmpty(ctx context.Context, app, user, id, title string) (*agentsv1.SessionInfo, bool, error) {
	r, written, err := s.Store.SetSessionTitleIfEmpty(ctx, app, user, id, title)
	if err != nil {
		return nil, false, ErrSessionNotFound
	}
	return &agentsv1.SessionInfo{Title: r.Title, WorkspaceId: r.WorkspaceID}, written, nil
}

func (s recordStore) MarkRead(ctx context.Context, app, user, id string, at time.Time) (SessionReadResult, error) {
	r, err := s.Store.MarkRead(ctx, app, user, id, at)
	if err != nil {
		return SessionReadResult{}, ErrSessionNotFound
	}
	return SessionReadResult{SessionID: r.SessionID, WorkspaceID: r.WorkspaceID, LastReadAt: *r.LastReadAt}, nil
}

// oneIDStore keeps one session per ID for all workspaces, as the MongoDB store
// does: the context's workspace does not matter to it.
type oneIDStore struct{ *sessionmemory.Store }

func (s oneIDStore) GetWorkspaceID(_ context.Context, app, user, id string) (string, error) {
	return s.Store.GetWorkspaceID(context.Background(), app, user, id)
}

func (s oneIDStore) Delete(ctx context.Context, req *session.DeleteRequest) error {
	ws, err := s.GetWorkspaceID(ctx, req.AppName, req.UserID, req.SessionID)
	if err != nil {
		return err
	}
	return s.Store.Delete(workspace.Exactly(ctx, ws), req)
}

// The same user holds one session ID in several workspaces.
func TestARequestMeansTheSessionOfItsWorkspace(t *testing.T) {
	person := func(id, ws string) context.Context {
		return workspace.WithID(auth.WithAuthenticated(context.Background(), &agentsv1.User{Id: id, Role: "member"}, nil), ws)
	}
	admin := func(ws string) context.Context { return workspace.WithID(auth.WithAdmin(context.Background()), ws) }
	newService := func(t *testing.T, workspaces ...string) (*SessionServiceServer, *sessionmemory.Store) {
		t.Helper()
		store := sessionmemory.New()
		svc := NewSessionServiceServer()
		svc.SetSessionService(store)
		svc.SetWorkspaceSessionStore(store)
		svc.SetTitleStore(recordStore{store})
		svc.SetReadStore(recordStore{store})
		for _, ws := range workspaces {
			if _, err := store.Create(workspace.WithID(context.Background(), ws), &session.CreateRequest{AppName: "app", UserID: "u", SessionID: "main", State: map[string]any{"title": "in " + ws}}); err != nil {
				t.Fatal(err)
			}
		}
		return svc, store
	}
	// Each names the session's workspace.
	requests := map[string]func(*SessionServiceServer, context.Context) (string, error){
		"GetSession": func(s *SessionServiceServer, ctx context.Context) (string, error) {
			resp, err := s.GetSession(ctx, connect.NewRequest(&agentsv1.GetSessionRequest{AppName: "app", UserId: "u", SessionId: "main"}))
			if err != nil {
				return "", err
			}
			return resp.Msg.GetSessionDetail().GetSession().GetWorkspaceId(), nil
		},
		"UpdateSessionTitle": func(s *SessionServiceServer, ctx context.Context) (string, error) {
			resp, err := s.UpdateSessionTitle(ctx, connect.NewRequest(&agentsv1.UpdateSessionTitleRequest{AppName: "app", UserId: "u", SessionId: "main", Title: "x"}))
			if err != nil {
				return "", err
			}
			return resp.Msg.GetSession().GetWorkspaceId(), nil
		},
		"GenerateSessionTitle": func(s *SessionServiceServer, ctx context.Context) (string, error) {
			resp, err := s.GenerateSessionTitle(ctx, connect.NewRequest(&agentsv1.GenerateSessionTitleRequest{AppName: "app", UserId: "u", SessionId: "main"}))
			if err != nil {
				return "", err
			}
			return resp.Msg.GetSession().GetWorkspaceId(), nil
		},
		"MarkSessionRead": func(s *SessionServiceServer, ctx context.Context) (string, error) {
			resp, err := s.MarkSessionRead(ctx, connect.NewRequest(&agentsv1.MarkSessionReadRequest{AppName: "app", UserId: "u", SessionId: "main"}))
			if err != nil {
				return "", err
			}
			return resp.Msg.GetSession().GetWorkspaceId(), nil
		},
		"DeleteSession": func(s *SessionServiceServer, ctx context.Context) (string, error) {
			deleted := ""
			s.AddSessionDeleteListener(func(ws, _, _, _ string) { deleted = ws })
			before, _ := s.getSessionSvc().List(ctx, &session.ListRequest{})
			if _, err := s.DeleteSession(ctx, connect.NewRequest(&agentsv1.DeleteSessionRequest{AppName: "app", UserId: "u", SessionId: "main"})); err != nil {
				return "", err
			}
			after, _ := s.getSessionSvc().List(ctx, &session.ListRequest{})
			for _, sess := range after.Sessions {
				if sessionWorkspaceID(sess) == deleted {
					return "still in " + deleted, nil
				}
			}
			if len(after.Sessions) != len(before.Sessions)-1 {
				return "none or too many deleted", nil
			}
			return deleted, nil
		},
	}
	const missing, ambiguous = connect.CodeNotFound, connect.CodeFailedPrecondition
	const reads, changes = "reads", "changes"
	for _, tc := range []struct {
		name string
		in   []string
		ctx  context.Context
		want string
		code connect.Code
		only string // reads or changes, both if empty
	}{
		{"a person in a", []string{"a", "b"}, person("u", "a"), "a", 0, ""},
		{"a person in b", []string{"a", "b"}, person("u", "b"), "b", 0, ""},
		{"a person where they have none", []string{"a", "b"}, person("u", "c"), "", missing, ""},
		{"a person who names no workspace, with one session", []string{"b"}, person("u", ""), "b", 0, ""},
		{"a person who names no workspace, with several", []string{"a", "b"}, person("u", ""), "", ambiguous, ""},
		{"an admin in b", []string{"a", "b"}, admin("b"), "b", 0, ""},
		{"an admin elsewhere, with one session", []string{"b"}, admin("c"), "b", 0, reads},
		{"an admin elsewhere, with one session", []string{"b"}, admin("c"), "", missing, changes},
		{"an admin elsewhere, with several", []string{"a", "b"}, admin("c"), "", ambiguous, reads},
		{"an admin elsewhere, with several", []string{"a", "b"}, admin("c"), "", missing, changes},
		{"an admin in a, with one outside of any", []string{""}, admin("a"), "", 0, reads},
		{"an admin in a, with one outside of any", []string{""}, admin("a"), "", missing, changes},
		{"an admin who names no workspace, with one session", []string{"a"}, admin(""), "a", 0, ""},
		{"an admin who names no workspace, with several", []string{"a", "b"}, admin(""), "", ambiguous, ""},
		{"an admin who names no workspace, with one outside of any", []string{"", "a", "b"}, admin(""), "", 0, ""},
	} {
		for name, request := range requests {
			if tc.only != "" && (tc.only == reads) != (name == "GetSession") {
				continue
			}
			t.Run(tc.name+"/"+name, func(t *testing.T) {
				svc, _ := newService(t, tc.in...)
				got, err := request(svc, tc.ctx)
				if got != tc.want || (tc.code == 0) != (err == nil) || err != nil && connect.CodeOf(err) != tc.code {
					t.Errorf("reached %q, err = %v; want %q, %v", got, err, tc.want, tc.code)
				}
			})
		}
	}

	t.Run("a repeated delete leaves the others", func(t *testing.T) {
		svc, store := newService(t, "a", "b")
		for _, want := range []connect.Code{0, missing} {
			_, err := requests["DeleteSession"](svc, admin("a"))
			if (want == 0) != (err == nil) || err != nil && connect.CodeOf(err) != want {
				t.Errorf("err = %v, want %v", err, want)
			}
			if _, err := store.GetWorkspaceID(workspace.WithID(context.Background(), "b"), "app", "u", "main"); err != nil {
				t.Errorf("the session in b: %v", err)
			}
		}
	})

	t.Run("a store with one session per ID", func(t *testing.T) {
		svc, store := newService(t, "b")
		svc.SetSessionService(oneIDStore{store})
		svc.SetWorkspaceSessionStore(oneIDStore{store})
		if _, err := requests["DeleteSession"](svc, admin("a")); connect.CodeOf(err) != missing {
			t.Errorf("an admin in another workspace: %v", err)
		}
		if got, err := requests["DeleteSession"](svc, admin("b")); got != "b" || err != nil {
			t.Errorf("an admin in its workspace deleted %q, %v", got, err)
		}
	})

	t.Run("somebody else does not learn where it is", func(t *testing.T) {
		for _, in := range [][]string{nil, {"a"}, {"a", "b"}} {
			for name, request := range requests {
				svc, _ := newService(t, in...)
				if _, err := request(svc, person("stranger", "")); err == nil || strings.Contains(err.Error(), "several") {
					t.Errorf("%s with sessions in %v: %v", name, in, err)
				}
			}
			svc, _ := newService(t, in...)
			if err := svc.authorizeByID(person("stranger", ""), "app", "u", "main"); connect.CodeOf(err) != missing {
				t.Errorf("with sessions in %v: %v", in, err)
			}
		}
	})
}

// A reply without a workspace runs where the session is. Any other turn runs in
// the workspace the request names, whoever has a session of that ID elsewhere.
func TestATurnRunsInTheWorkspaceOfItsRequest(t *testing.T) {
	admin := func(ws string) context.Context { return workspace.WithID(auth.WithAdmin(context.Background()), ws) }
	for _, tc := range []struct {
		name string
		in   []string
		ctx  context.Context
		want []string // nil: refused
	}{
		{"no workspace, one session", []string{"a"}, admin(""), []string{"a"}},
		{"no workspace, several sessions", []string{"a", "b"}, admin(""), nil},
		{"no workspace, no session", nil, admin(""), []string{""}},
		{"another workspace", []string{"a"}, admin("c"), []string{"c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := sessionmemory.New()
			for _, ws := range tc.in {
				if _, err := store.Create(workspace.WithID(context.Background(), ws), &session.CreateRequest{AppName: "app", UserID: "u", SessionID: "main"}); err != nil {
					t.Fatal(err)
				}
			}
			runner := &turnRecordingRunner{invokeTestRunner: invokeTestRunner{idToName: map[string]string{"helper": "helper"}}}
			svc := NewSessionServiceServer()
			svc.SetSessionService(store)
			svc.SetWorkspaceSessionStore(store)
			svc.runnerSvc = runner
			_, err := svc.ReplySession(tc.ctx, connect.NewRequest(&agentsv1.ReplySessionRequest{AgentId: "helper", AppName: "app", UserId: "u", SessionId: "main", Message: "hi"}))
			var ran []string
			for _, info := range runner.got {
				ran = append(ran, info.GetWorkspaceId())
			}
			if !slices.Equal(ran, tc.want) || (err == nil) != (tc.want != nil) {
				t.Errorf("ran in %q, err = %v; want %q", ran, err, tc.want)
			}
		})
	}
}
