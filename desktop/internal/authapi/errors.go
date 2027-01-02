package authapi

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"

	"connectrpc.com/connect"
)

// Kind is what went wrong, in the terms the interface acts on.
type Kind uint8

const (
	// KindUnknown is a failure the client does not classify.
	KindUnknown Kind = iota
	// KindInvalidCredentials is a rejected username or password.
	KindInvalidCredentials
	// KindUserDisabled is an account the server disabled.
	KindUserDisabled
	// KindSessionExpired is a token the server no longer accepts.
	KindSessionExpired
	// KindInvalidInput is a request the server refused as incomplete.
	KindInvalidInput
	// KindStoreUnavailable is a server without a usable auth store.
	KindStoreUnavailable
	// KindForbidden is a signed-in account without access to the resource.
	KindForbidden
	// KindNetwork is a server that could not be reached.
	KindNetwork
	// KindServer is a server-side failure.
	KindServer
	// KindCanceled is a request the caller abandoned.
	KindCanceled
	// KindTimeout is a request that got no answer in time.
	KindTimeout
	// KindCertificate is a server whose TLS certificate is not trusted.
	KindCertificate
	// KindCertificateDate is a server whose TLS certificate has expired or
	// is not valid yet, by the clock of this machine.
	KindCertificateDate
	// KindRedirected is a server that points to another address.
	KindRedirected
	// KindNotButter is an answer that is not from Butter's API.
	KindNotButter
	// KindNotFound is something the server does not have, or not for this
	// account.
	KindNotFound
	// KindUnavailable is a server that cannot answer now, but may soon.
	KindUnavailable
)

// Error is a classified failure of one call.
type Error struct {
	Kind Kind
	Op   string
	Err  error
}

func (e *Error) Error() string {
	if e.Op == "" {
		return e.Err.Error()
	}
	return fmt.Sprintf("%s: %v", e.Op, e.Err)
}

func (e *Error) Unwrap() error { return e.Err }

// Message is the text to show the user: no server internals, no token.
func (e *Error) Message() string {
	switch e.Kind {
	case KindInvalidCredentials:
		return "用户名或密码错误"
	case KindUserDisabled:
		return "该账号已被禁用，请联系管理员"
	case KindSessionExpired:
		return "登录已过期，请重新登录"
	case KindInvalidInput:
		return "请填写服务器地址、用户名和密码"
	case KindStoreUnavailable:
		return "服务端认证存储不可用，请稍后再试"
	case KindForbidden:
		return "该账号无权访问这个资源"
	case KindNetwork:
		return "无法连接服务器，请检查地址与网络"
	case KindServer:
		return "服务器返回错误，请稍后再试"
	case KindCanceled:
		return "已取消"
	case KindTimeout:
		return "服务器没有及时响应，请检查网络后重试"
	case KindCertificate:
		return "服务器的证书不受信任，没有建立连接"
	case KindCertificateDate:
		return "服务器的证书已过期或尚未生效。请先检查这台 Mac 的日期和时间，再联系服务器的管理员。"
	case KindRedirected:
		return "服务器跳转到了另一个地址，请直接填写最终的地址"
	case KindNotButter:
		return "无法识别服务器的响应，请检查这个地址是不是 Butter 服务器"
	case KindNotFound:
		return "服务器上没有找到这个内容，它可能已被删除"
	case KindUnavailable:
		return "服务器暂时不可用，请稍后重试"
	default:
		return "操作失败，请重试"
	}
}

// KindOf returns the kind of err, or KindUnknown.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindUnknown
}

// Is reports whether err was classified as kind.
func Is(err error, kind Kind) bool { return KindOf(err) == kind }

type authMode uint8

const (
	// callLogin has no token yet: CodeUnauthenticated is a rejected
	// password and CodePermissionDenied a disabled account.
	callLogin authMode = iota
	// callSession carries a token: CodeUnauthenticated is a session the
	// server no longer accepts, a disabled account's included.
	callSession
)

// Classify returns err, the failure of a signed-in ConnectRPC call, as an
// *Error.
func Classify(op string, err error) error { return classify(op, err, callSession) }

// StatusError returns the failure that the status of a plain HTTP answer
// stands for. The AG-UI routes answer like this, without ConnectRPC.
func StatusError(op string, status int) error {
	kind := KindNotButter
	switch {
	case status == http.StatusUnauthorized:
		kind = KindSessionExpired
	case status == http.StatusForbidden:
		kind = KindForbidden
	case status == http.StatusNotFound:
		kind = KindNotFound
	case status == http.StatusBadGateway, status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout, status == http.StatusTooManyRequests:
		kind = KindUnavailable
	case status >= 500:
		kind = KindServer
	case status >= 400:
		kind = KindUnknown
	}
	return &Error{Kind: kind, Op: op, Err: fmt.Errorf("HTTP status %d", status)}
}

func classify(op string, err error, mode authMode) error {
	if err == nil {
		return nil
	}
	return &Error{Kind: kindOf(err, mode), Op: op, Err: err}
}

func kindOf(err error, mode authMode) Kind {
	// What went wrong on the way comes first: connect gives such errors a
	// code of its own choice.
	var certErr *tls.CertificateVerificationError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.Is(err, errRedirected):
		return KindRedirected
	case errors.As(err, &invalid) && invalid.Reason == x509.Expired:
		return KindCertificateDate // also one that is not valid yet
	case errors.As(err, &certErr):
		return KindCertificate
	case errors.Is(err, context.Canceled):
		return KindCanceled
	case errors.Is(err, context.DeadlineExceeded), connect.CodeOf(err) == connect.CodeDeadlineExceeded:
		return KindTimeout
	case isTransport(err):
		return KindNetwork
	}

	// The middleware in front of the services answers a bad session with a
	// plain 401, so this one counts without being a Connect error.
	code := connect.CodeOf(err)
	if mode == callSession && code == connect.CodeUnauthenticated {
		return KindSessionExpired
	}
	if !connect.IsWireError(err) {
		// Not an answer of Butter's services: a proxy in front of it, or
		// another website.
		switch code {
		case connect.CodeUnknown, connect.CodeUnimplemented, connect.CodeInternal:
			return KindNotButter
		case connect.CodeUnavailable:
			return KindUnavailable
		default:
			return KindServer
		}
	}

	switch code {
	case connect.CodeUnauthenticated:
		return KindInvalidCredentials
	case connect.CodePermissionDenied:
		if mode == callLogin {
			return KindUserDisabled
		}
		return KindForbidden
	case connect.CodeInvalidArgument:
		return KindInvalidInput
	case connect.CodeFailedPrecondition:
		return KindStoreUnavailable
	case connect.CodeCanceled:
		return KindCanceled
	case connect.CodeUnknown:
		return KindUnknown
	case connect.CodeNotFound:
		return KindNotFound
	case connect.CodeUnavailable:
		return KindUnavailable
	default:
		return KindServer
	}
}

func isTransport(err error) bool {
	// Everything http.Client.Do returns is a *url.Error; an answer that
	// arrived never is, but it can break off.
	var urlErr *url.Error
	var netErr net.Error
	return errors.As(err, &urlErr) || errors.As(err, &netErr) || errors.Is(err, io.ErrUnexpectedEOF)
}
