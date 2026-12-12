package telegram

import (
	"fmt"
	"slices"
	"strings"

	"go.orx.me/apps/butter/internal/modelgroup"
	agentsv1 "go.orx.me/apps/butter/pkg/proto/agents/v1"
)

// modelChoiceLabel returns the user-visible label for a selectable model ref.
func modelChoiceLabel(ref string, groups []*agentsv1.ModelGroup) string {
	if groupID, ok := modelgroup.ParseRef(ref); ok {
		for _, g := range groups {
			if g != nil && g.GetGroupId() == groupID {
				if name := strings.TrimSpace(g.GetName()); name != "" {
					return name
				}
				break
			}
		}
	}
	return ref
}

// matchModelSelection resolves a /model argument to a stored selectable ref.
// Users may pass an alias, a group:<id> ref, or a group display name.
func matchModelSelection(arg string, selectable []string, groups []*agentsv1.ModelGroup) (ref string, ok bool) {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return "", false
	}
	if slices.Contains(selectable, arg) {
		return arg, true
	}
	lower := strings.ToLower(arg)
	for _, candidate := range selectable {
		if groupID, isGroup := modelgroup.ParseRef(candidate); isGroup {
			for _, g := range groups {
				if g == nil || g.GetGroupId() != groupID {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(g.GetName()), arg) ||
					strings.ToLower(strings.TrimSpace(g.GetName())) == lower {
					return candidate, true
				}
			}
		}
	}
	return "", false
}

func listModelChoices(selectable []string, groups []*agentsv1.ModelGroup, current, fallback string) string {
	labels := make([]string, len(selectable))
	for i, ref := range selectable {
		labels[i] = modelChoiceLabel(ref, groups)
	}
	currentLabel := current
	if current != "" {
		currentLabel = modelChoiceLabel(current, groups)
	}
	fallbackLabel := fallback
	if fallback != "" {
		fallbackLabel = modelChoiceLabel(fallback, groups)
	}
	return listChoices("model", labels, currentLabel, fallbackLabel)
}

func formatModelStatusLine(model string, groups []*agentsv1.ModelGroup) string {
	if model == "" {
		return "model: (agent default)"
	}
	return fmt.Sprintf("model: %s", modelChoiceLabel(model, groups))
}
