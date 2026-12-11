package modelgroup

// Reason classifies a generation attempt outcome for logs and failover policy.
type Reason string

const (
	ReasonSuccess           Reason = "success"
	ReasonRateLimited       Reason = "rate_limited"
	ReasonServerError       Reason = "server_error"
	ReasonConnection        Reason = "connection"
	ReasonTimeout           Reason = "timeout"
	ReasonUnauthorized      Reason = "unauthorized"
	ReasonUnavailableModel  Reason = "unavailable_model"
	ReasonContentSafety     Reason = "content_safety"
	ReasonBadRequest        Reason = "bad_request"
	ReasonRequestRejected   Reason = "request_rejected" // eligible 400 (tools/images/context)
	ReasonContextCanceled   Reason = "context_canceled"
	ReasonDeadlineExceeded  Reason = "deadline_exceeded"
	ReasonResponseFailed    Reason = "response_failed"
	ReasonUnknown           Reason = "unknown"
)

// FailoverAction tells the router whether to try another member.
type FailoverAction int

const (
	ActionFailover FailoverAction = iota
	ActionTerminal
)