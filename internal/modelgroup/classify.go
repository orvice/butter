package modelgroup

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/openai/openai-go/v3"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/openaimodel"
	"google.golang.org/genai"
)

// ClassifyError maps an iterator error to a Reason and failover action.
func ClassifyError(err error) (Reason, FailoverAction) {
	if err == nil {
		return ReasonSuccess, ActionTerminal
	}
	if errors.Is(err, errFirstOutputTimeout) {
		return ReasonTimeout, ActionFailover
	}
	if errors.Is(err, context.Canceled) {
		return ReasonContextCanceled, ActionTerminal
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return ReasonDeadlineExceeded, ActionTerminal
	}
	if errors.Is(err, openaimodel.ErrResponseFailed) {
		if r, a := classifyMessage(err.Error()); a == ActionFailover {
			return r, a
		}
		return ReasonResponseFailed, ActionFailover
	}

	var oerr *openai.Error
	if errors.As(err, &oerr) {
		return classifyHTTP(oerr.StatusCode, oerr.Code, oerr.Type, oerr.Message)
	}

	var gerr genai.APIError
	if errors.As(err, &gerr) {
		return classifyHTTP(gerr.Code, "", gerr.Status, gerr.Message)
	}

	if isTimeout(err) {
		return ReasonTimeout, ActionFailover
	}
	if isConnection(err) {
		return ReasonConnection, ActionFailover
	}
	if r, a := classifyMessage(err.Error()); a != ActionTerminal || r != ReasonUnknown {
		return r, a
	}
	return ReasonUnknown, ActionFailover
}

// ClassifyLLMResponse inspects a yielded response when err is nil but the turn reports failure.
func ClassifyLLMResponse(resp *model.LLMResponse) (Reason, FailoverAction) {
	if resp == nil {
		return ReasonUnknown, ActionFailover
	}
	if resp.ErrorCode == string(genai.BlockedReasonSafety) || resp.FinishReason == genai.FinishReasonSafety {
		return ReasonContentSafety, ActionTerminal
	}
	if resp.ErrorCode != "" || resp.ErrorMessage != "" {
		if r, a := classifyMessage(resp.ErrorCode + " " + resp.ErrorMessage); a == ActionFailover {
			return r, a
		}
		if resp.ErrorCode != "" {
			return ReasonResponseFailed, ActionTerminal
		}
	}
	return ReasonSuccess, ActionTerminal
}

func classifyHTTP(status int, code, typ, message string) (Reason, FailoverAction) {
	joined := strings.ToLower(code + " " + typ + " " + message)
	switch {
	case status == 429:
		return ReasonRateLimited, ActionFailover
	case status == 401, status == 403:
		return ReasonUnauthorized, ActionFailover
	case status == 404:
		return ReasonUnavailableModel, ActionFailover
	case status >= 500 && status <= 599:
		return ReasonServerError, ActionFailover
	case status == 400:
		if rejected400(joined) {
			return ReasonRequestRejected, ActionFailover
		}
		if safety400(joined) {
			return ReasonContentSafety, ActionTerminal
		}
		return ReasonBadRequest, ActionTerminal
	default:
		if status >= 400 && status < 500 {
			if rejected400(joined) {
				return ReasonRequestRejected, ActionFailover
			}
			return ReasonBadRequest, ActionTerminal
		}
	}
	return ReasonUnknown, ActionFailover
}

func classifyMessage(msg string) (Reason, FailoverAction) {
	lower := strings.ToLower(msg)
	if safety400(lower) {
		return ReasonContentSafety, ActionTerminal
	}
	if rejected400(lower) {
		return ReasonRequestRejected, ActionFailover
	}
	if strings.Contains(lower, "rate limit") || strings.Contains(lower, "429") {
		return ReasonRateLimited, ActionFailover
	}
	return ReasonUnknown, ActionTerminal
}

func rejected400(lower string) bool {
	keywords := []string{
		"context", "token", "length", "maximum context",
		"image", "vision", "multimodal", "media",
		"tool", "function", "functions",
	}
	for _, k := range keywords {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

func safety400(lower string) bool {
	keywords := []string{
		"safety", "blocked", "harm", "content policy", "moderation",
	}
	for _, k := range keywords {
		if strings.Contains(lower, k) {
			return true
		}
	}
	return false
}

func isConnection(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	var op *net.OpError
	if errors.As(err, &op) {
		return true
	}
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ECONNRESET)
}

func isTimeout(err error) bool {
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}
