package modelgroup

import (
	"fmt"
	"strings"
)

// AttemptSummary is a credential-free record of one failed member try.
type AttemptSummary struct {
	Provider string
	Model    string
	Reason   Reason
}

// ExhaustedError is returned when every member failed before yielding output.
type ExhaustedError struct {
	GroupID   string
	GroupName string
	Attempts  []AttemptSummary
}

func (e *ExhaustedError) Error() string {
	if e == nil {
		return "model group exhausted"
	}
	label := e.GroupName
	if label == "" {
		label = Ref(e.GroupID)
	}
	var parts []string
	for _, a := range e.Attempts {
		parts = append(parts, fmt.Sprintf("%s/%s: %s", a.Provider, a.Model, a.Reason))
	}
	return fmt.Sprintf("group %s exhausted: [%s]", label, strings.Join(parts, ", "))
}
