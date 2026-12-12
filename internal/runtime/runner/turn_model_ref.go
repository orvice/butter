package runner

import "context"

type turnModelRefKey struct{}

// contextWithTurnModelRef carries the per-turn model ref (override or default)
// for ContextGuard callback resolution when a group is selected.
func contextWithTurnModelRef(ctx context.Context, ref string) context.Context {
	if ref == "" {
		return ctx
	}
	return context.WithValue(ctx, turnModelRefKey{}, ref)
}

func turnModelRefFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(turnModelRefKey{}).(string); ok {
		return v
	}
	return ""
}
