package authapi

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
	"go.orx.me/apps/butter/pkg/proto/agents/v1/agentsv1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type fakeAuth struct {
	agentsv1connect.UnimplementedAuthServiceHandler
	login  func(context.Context, *agentsv1.LoginRequest) (*agentsv1.LoginResponse, error)
	me     func(context.Context, string) (*agentsv1.MeResponse, error)
	logout func(context.Context, string) error
}

func (f fakeAuth) Login(ctx context.Context, req *connect.Request[agentsv1.LoginRequest]) (*connect.Response[agentsv1.LoginResponse], error) {
	res, err := f.login(ctx, req.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(res), nil
}

func (f fakeAuth) Me(ctx context.Context, req *connect.Request[agentsv1.MeRequest]) (*connect.Response[agentsv1.MeResponse], error) {
	res, err := f.me(ctx, req.Header().Get(TokenHeader))
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(res), nil
}

func (f fakeAuth) Logout(ctx context.Context, req *connect.Request[agentsv1.LogoutRequest]) (*connect.Response[agentsv1.LogoutResponse], error) {
	if f.logout != nil {
		if err := f.logout(ctx, req.Header().Get(TokenHeader)); err != nil {
			return nil, err
		}
	}
	return connect.NewResponse(&agentsv1.LogoutResponse{}), nil
}

func serve(t *testing.T, h agentsv1connect.AuthServiceHandler) string {
	t.Helper()
	_, handler := agentsv1connect.NewAuthServiceHandler(h)
	mux := http.NewServeMux()
	mux.Handle("/agents.v1.AuthService/", handler)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestLoginSuccess(t *testing.T) {
	expires := time.Now().Add(7 * 24 * time.Hour).UTC().Truncate(time.Second)
	base := serve(t, fakeAuth{
		login: func(_ context.Context, req *agentsv1.LoginRequest) (*agentsv1.LoginResponse, error) {
			if req.GetUsername() != "lion" || req.GetPassword() != "secret" {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid username or password"))
			}
			return &agentsv1.LoginResponse{
				Token:     "tok-1",
				User:      &agentsv1.User{Id: "u1", Username: "lion", DisplayName: "Lion", Role: "user"},
				ExpiresAt: timestamppb.New(expires),
				Workspaces: []*agentsv1.Workspace{
					{Id: "w1", Name: "Default", Slug: "default"},
				},
			}, nil
		},
	})
	c := New(base, nil)
	s, err := c.Login(context.Background(), "lion", "secret")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if s.Token != "tok-1" || s.User.Username != "lion" || s.User.DisplayName != "Lion" {
		t.Fatalf("unexpected session: %+v", s)
	}
	if len(s.Workspaces) != 1 || s.Workspaces[0].ID != "w1" {
		t.Fatalf("unexpected workspaces: %+v", s.Workspaces)
	}
	if !s.ExpiresAt.Equal(expires) {
		t.Fatalf("expires = %v, want %v", s.ExpiresAt, expires)
	}
}

func TestLoginFailures(t *testing.T) {
	cases := []struct {
		name string
		err  error
		kind Kind
		msg  string
	}{
		{
			name: "wrong password",
			err:  connect.NewError(connect.CodeUnauthenticated, errors.New("invalid username or password")),
			kind: KindInvalidCredentials,
			msg:  "用户名或密码错误",
		},
		{
			name: "disabled user",
			err:  connect.NewError(connect.CodePermissionDenied, errors.New("user disabled")),
			kind: KindUserDisabled,
			msg:  "该账号已被禁用，请联系管理员",
		},
		{
			name: "missing field",
			err:  connect.NewError(connect.CodeInvalidArgument, errors.New("username: required")),
			kind: KindInvalidInput,
		},
		{
			name: "no auth store",
			err:  connect.NewError(connect.CodeFailedPrecondition, errors.New("auth store not available")),
			kind: KindStoreUnavailable,
		},
		{
			name: "server bug",
			err:  connect.NewError(connect.CodeInternal, errors.New("boom")),
			kind: KindServer,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := serve(t, fakeAuth{
				login: func(context.Context, *agentsv1.LoginRequest) (*agentsv1.LoginResponse, error) {
					return nil, tc.err
				},
			})
			_, err := New(base, nil).Login(context.Background(), "lion", "x")
			if KindOf(err) != tc.kind {
				t.Fatalf("kind = %v, want %v (err %v)", KindOf(err), tc.kind, err)
			}
			var apiErr *Error
			if !errors.As(err, &apiErr) {
				t.Fatalf("error is not *Error: %T", err)
			}
			if apiErr.Message() == "" {
				t.Fatal("empty user message")
			}
			if tc.msg != "" && apiErr.Message() != tc.msg {
				t.Fatalf("message = %q, want %q", apiErr.Message(), tc.msg)
			}
		})
	}
}

func TestMeExpiredSession(t *testing.T) {
	base := serve(t, fakeAuth{
		login: func(context.Context, *agentsv1.LoginRequest) (*agentsv1.LoginResponse, error) {
			return &agentsv1.LoginResponse{Token: "t"}, nil
		},
		me: func(context.Context, string) (*agentsv1.MeResponse, error) {
			return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("invalid session"))
		},
	})
	_, err := New(base, nil).Me(context.Background(), "stale")
	if !Is(err, KindSessionExpired) {
		t.Fatalf("kind = %v, want session expired", KindOf(err))
	}
	if KindOf(err) == KindInvalidCredentials {
		t.Fatal("an expired session is not a wrong password")
	}
}

func TestMeSendsBearerToken(t *testing.T) {
	var got string
	base := serve(t, fakeAuth{
		login: func(context.Context, *agentsv1.LoginRequest) (*agentsv1.LoginResponse, error) {
			return &agentsv1.LoginResponse{}, nil
		},
		me: func(_ context.Context, h string) (*agentsv1.MeResponse, error) {
			got = h
			return &agentsv1.MeResponse{User: &agentsv1.User{Id: "u1", Username: "lion"}}, nil
		},
	})
	u, err := New(base, nil).Me(context.Background(), "abc")
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if got != "Bearer abc" {
		t.Fatalf("Authorization = %q", got)
	}
	if u.Username != "lion" {
		t.Fatalf("user = %+v", u)
	}
}

func TestNetworkFailure(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL
	srv.Close()
	_, err := New(base, nil).Me(context.Background(), "abc")
	if !Is(err, KindNetwork) {
		t.Fatalf("kind = %v, want network (err %v)", KindOf(err), err)
	}
}

func TestLogoutToleratesExpiredToken(t *testing.T) {
	base := serve(t, fakeAuth{
		login: func(context.Context, *agentsv1.LoginRequest) (*agentsv1.LoginResponse, error) {
			return &agentsv1.LoginResponse{}, nil
		},
		logout: func(context.Context, string) error {
			return connect.NewError(connect.CodeUnauthenticated, errors.New("invalid session"))
		},
	})
	if err := New(base, nil).Logout(context.Background(), "gone"); err != nil {
		t.Fatalf("Logout: %v", err)
	}
}

func TestRedirectsAreNotFollowed(t *testing.T) {
	for _, status := range []int{301, 302, 303, 307, 308} {
		var reached atomic.Int32
		target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached.Add(1) }))
		defer target.Close()
		// The same host name on another port: net/http would keep the
		// Authorization header.
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, target.URL+r.URL.Path, status)
		}))
		defer first.Close()

		c := New(first.URL, nil)
		_, loginErr := c.Login(context.Background(), "lion", "secret")
		_, meErr := c.Me(context.Background(), "tok")
		_, listErr := c.Workspaces(context.Background(), "tok")
		logoutErr := c.Logout(context.Background(), "tok")
		for call, err := range map[string]error{"login": loginErr, "me": meErr, "workspaces": listErr, "logout": logoutErr} {
			if !Is(err, KindRedirected) {
				t.Errorf("%d %s: kind = %v (err %v), want redirected", status, call, KindOf(err), err)
			}
		}
		if n := reached.Load(); n != 0 {
			t.Errorf("%d: %d requests reached the other address", status, n)
		}
	}
}

func TestFailuresOnTheWay(t *testing.T) {
	answer := func(status int, contentType, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", contentType)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(body))
		}
	}
	for _, tc := range []struct {
		name      string
		handler   http.HandlerFunc
		login, me Kind
	}{
		{"another website", answer(200, "text/html", "<html>"), KindNotButter, KindNotButter},
		{"no such page", answer(404, "text/html", "<html>"), KindNotButter, KindNotButter},
		{"empty JSON", answer(200, "application/json", "{}"), KindNotButter, KindNotButter},
		{"a proxy refuses", answer(403, "text/html", "<html>"), KindServer, KindServer},
		{"a proxy has no backend", answer(502, "text/html", "<html>"), KindUnavailable, KindUnavailable},
		{"a proxy wants its own sign-in", answer(401, "text/html", "<html>"), KindServer, KindSessionExpired},
		// What Butter's AuthMiddleware sends.
		{"plain 401", answer(401, "application/json", `{"error":"unauthorized"}`), KindInvalidCredentials, KindSessionExpired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			c := New(srv.URL, nil)
			if _, err := c.Login(context.Background(), "lion", "secret"); KindOf(err) != tc.login {
				t.Errorf("login: kind = %v (err %v), want %v", KindOf(err), err, tc.login)
			}
			if _, err := c.Me(context.Background(), "tok"); KindOf(err) != tc.me {
				t.Errorf("me: kind = %v (err %v), want %v", KindOf(err), err, tc.me)
			}
		})
	}
}

func TestTimeoutIsNotACancellation(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := New(srv.URL, nil).Me(ctx, "tok"); !Is(err, KindTimeout) {
		t.Errorf("deadline of the context: kind = %v (err %v)", KindOf(err), err)
	}

	hc := NewHTTPClient()
	hc.Timeout = 50 * time.Millisecond
	if _, err := New(srv.URL, hc).Me(context.Background(), "tok"); !Is(err, KindTimeout) {
		t.Errorf("timeout of the client: kind = %v (err %v)", KindOf(err), err)
	}

	ctx, cancel = context.WithCancel(context.Background())
	cancel()
	if _, err := New(srv.URL, nil).Me(ctx, "tok"); !Is(err, KindCanceled) {
		t.Errorf("canceled: kind = %v (err %v)", KindOf(err), err)
	}
}

func TestUntrustedCertificate(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.NotFoundHandler())
	srv.Config.ErrorLog = log.New(io.Discard, "", 0) // the failed handshake
	srv.StartTLS()
	defer srv.Close()
	if _, err := New(srv.URL, nil).Login(context.Background(), "lion", "secret"); !Is(err, KindCertificate) {
		t.Fatalf("kind = %v (err %v), want certificate", KindOf(err), err)
	}
}

func TestMessagesDoNotRepeatTheError(t *testing.T) {
	for k := KindUnknown; k <= KindNotButter; k++ {
		msg := (&Error{Kind: k, Op: "op", Err: errors.New("secret detail")}).Message()
		if msg == "" || strings.Contains(msg, "secret detail") {
			t.Errorf("kind %v: message %q", k, msg)
		}
	}
}
