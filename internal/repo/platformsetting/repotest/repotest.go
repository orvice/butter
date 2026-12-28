// Package repotest is a conformance suite for the stores of platform settings:
// telegramsetting, linearsetting and planesetting.
package repotest

import (
	"context"
	"testing"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Settings is one of the settings messages.
type Settings interface {
	comparable
	proto.Message
	GetUpdatedAt() *timestamppb.Timestamp
}

// Repository is what the three interfaces have in common.
type Repository[M Settings] interface {
	EnsureIndexes(ctx context.Context) error
	Get(ctx context.Context) (M, error)
	Put(ctx context.Context, settings M) (M, error)
}

// Run executes the conformance suite. It starts with an empty store and puts
// first and second, which have no updated_at.
func Run[M Settings](t *testing.T, repo Repository[M], first, second M) {
	t.Helper()
	ctx := t.Context()
	var zero M
	if err := repo.EnsureIndexes(ctx); err != nil {
		t.Fatalf("EnsureIndexes: %v", err)
	}
	if got, err := repo.Get(ctx); err != nil || got == zero || proto.Size(got) != 0 {
		t.Fatalf("Get before Put = %v, %v, want empty settings", got, err)
	}
	for _, settings := range []M{first, second} {
		in := proto.Clone(settings)
		stored, err := repo.Put(ctx, settings)
		if err != nil {
			t.Fatalf("Put: %v", err)
		}
		if !proto.Equal(settings, in) {
			t.Errorf("Put changed its argument to %v", settings)
		}
		if stored.GetUpdatedAt() == nil {
			t.Error("Put did not stamp updated_at")
		}
		if got, err := repo.Get(ctx); err != nil || !proto.Equal(got, stored) {
			t.Errorf("Get = %v, %v, want %v", got, err, stored)
		}
		plain := proto.Clone(stored)
		m := plain.ProtoReflect()
		m.Clear(m.Descriptor().Fields().ByName("updated_at"))
		if !proto.Equal(plain, settings) {
			t.Errorf("Put stored %v, want %v", plain, settings)
		}
	}
}
