package opctx_test

import (
	"context"
	"testing"
	"time"

	"github.com/moduleforge/core-api/opctx"
)

// TestAuthContext verifies round-trip set/get, the missing-value case and replacement.
func TestAuthContext(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		want := opctx.AuthContext{
			PrincipalID:             1,
			ProfileID:               2,
			ImpersonatorPrincipalID: 3,
			SessionID:               4,
			CredentialID:            5,
			ACR:                     2,
			AuthTime:                time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
			Anonymous:               true,
		}
		got, ok := opctx.Auth(opctx.WithAuthContext(context.Background(), want))
		if !ok {
			t.Fatal("expected ok=true, got false")
		}
		if !got.AuthTime.Equal(want.AuthTime) {
			t.Fatalf("AuthTime: expected %v, got %v", want.AuthTime, got.AuthTime)
		}
		if got != want {
			t.Fatalf("expected %+v, got %+v", want, got)
		}
	})

	t.Run("not set returns zero and false", func(t *testing.T) {
		got, ok := opctx.Auth(context.Background())
		if ok {
			t.Fatal("expected ok=false, got true")
		}
		if got != (opctx.AuthContext{}) {
			t.Fatalf("expected zero AuthContext, got %+v", got)
		}
	})

	t.Run("later AuthContext replaces earlier", func(t *testing.T) {
		ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 1, SessionID: 10})
		ctx = opctx.WithAuthContext(ctx, opctx.AuthContext{ProfileID: 2})
		got, ok := opctx.Auth(ctx)
		if !ok {
			t.Fatal("expected ok=true")
		}
		if got.ProfileID != 2 || got.SessionID != 0 {
			t.Fatalf("expected full replacement, got %+v", got)
		}
	})
}

// TestProfileID verifies the effective-actor accessor with and without an AuthContext.
func TestProfileID(t *testing.T) {
	t.Run("returns profile id", func(t *testing.T) {
		ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{PrincipalID: 1, ProfileID: 42})
		id, ok := opctx.ProfileID(ctx)
		if !ok || id != 42 {
			t.Fatalf("expected 42, true; got %d, %v", id, ok)
		}
	})

	t.Run("no AuthContext returns zero and false", func(t *testing.T) {
		id, ok := opctx.ProfileID(context.Background())
		if ok || id != 0 {
			t.Fatalf("expected 0, false; got %d, %v", id, ok)
		}
	})

	t.Run("impersonation does not change the effective actor", func(t *testing.T) {
		ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 7, ImpersonatorPrincipalID: 9, SessionID: 1})
		if id, _ := opctx.ProfileID(ctx); id != 7 {
			t.Fatalf("expected 7, got %d", id)
		}
	})
}

// TestWithSystemActor verifies the system-actor AuthContext shape.
func TestWithSystemActor(t *testing.T) {
	got, ok := opctx.Auth(opctx.WithSystemActor(context.Background(), 5, 6))
	if !ok {
		t.Fatal("expected ok=true")
	}
	want := opctx.AuthContext{PrincipalID: 5, ProfileID: 6}
	if got != want {
		t.Fatalf("expected %+v, got %+v", want, got)
	}
	if id, ok := opctx.ProfileID(opctx.WithSystemActor(context.Background(), 5, 6)); !ok || id != 6 {
		t.Fatalf("expected ProfileID 6, got %d, %v", id, ok)
	}
}

// TestRequestID verifies round-trip set/get and the missing-value case.
func TestRequestID(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		ctx := opctx.WithRequestID(context.Background(), "req-abc-123")
		id := opctx.RequestID(ctx)
		if id != "req-abc-123" {
			t.Fatalf("expected %q, got %q", "req-abc-123", id)
		}
	})

	t.Run("not set returns empty string", func(t *testing.T) {
		id := opctx.RequestID(context.Background())
		if id != "" {
			t.Fatalf("expected empty string, got %q", id)
		}
	})

	t.Run("empty string round trips", func(t *testing.T) {
		ctx := opctx.WithRequestID(context.Background(), "")
		// An explicitly set empty string is indistinguishable from "not set"
		// by design — RequestID returns "" in both cases.
		id := opctx.RequestID(ctx)
		if id != "" {
			t.Fatalf("expected empty string, got %q", id)
		}
	})
}

// TestKeysDoNotCollide confirms that setting one key does not affect the other.
func TestKeysDoNotCollide(t *testing.T) {
	ctx := opctx.WithAuthContext(context.Background(), opctx.AuthContext{ProfileID: 10})
	ctx = opctx.WithRequestID(ctx, "req-xyz")

	if id, ok := opctx.ProfileID(ctx); !ok || id != 10 {
		t.Errorf("ProfileID: want (10, true), got (%d, %v)", id, ok)
	}
	if reqID := opctx.RequestID(ctx); reqID != "req-xyz" {
		t.Errorf("RequestID: want %q, got %q", "req-xyz", reqID)
	}

	// A request ID alone must not look like an AuthContext.
	if _, ok := opctx.Auth(opctx.WithRequestID(context.Background(), "r")); ok {
		t.Error("Auth should not be set when only a request ID was set")
	}
}
