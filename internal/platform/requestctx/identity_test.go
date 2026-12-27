package requestctx

import (
	"context"
	"testing"

	"github.com/google/uuid"
)

func TestIdentityContext(t *testing.T) {
	t.Run("missing identity", func(t *testing.T) {
		if _, ok := IdentityFromContext(context.Background()); ok {
			t.Fatal("expected no identity in empty context")
		}
	})

	t.Run("registered identity", func(t *testing.T) {
		id := uuid.New()
		ctx := WithIdentity(context.Background(), Identity{
			UserID: id,
			Type:   UserTypeRegistered,
		})

		got, ok := IdentityFromContext(ctx)
		if !ok {
			t.Fatal("expected identity in context")
		}
		if got.UserID != id || got.Type != UserTypeRegistered || got.IsAnonymous() {
			t.Fatalf("unexpected identity: %+v", got)
		}
	})

	t.Run("anonymous identity", func(t *testing.T) {
		got := Identity{UserID: uuid.New(), Type: UserTypeAnonymous}
		if !got.IsAnonymous() {
			t.Fatal("expected anonymous identity")
		}

		ctx := WithIdentity(context.Background(), got)
		roundTrip, ok := IdentityFromContext(ctx)
		if !ok || !roundTrip.IsAnonymous() {
			t.Fatalf("unexpected round-trip identity: %+v ok=%v", roundTrip, ok)
		}
	})
}
