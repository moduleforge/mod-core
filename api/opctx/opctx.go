// Package opctx provides typed accessors for the operation-context values
// that travel on context.Context through the service layer.
//
// Two kinds of value are defined:
//
//   - AuthContext: the authority subject of the operation. The acting
//     profile (AuthContext.ProfileID) is the effective actor; the principal,
//     session, credential and assurance fields describe how that authority
//     was established. Impersonation is represented by
//     AuthContext.ImpersonatorPrincipalID on the one AuthContext, not by a
//     second actor. The ids are internal and never leave the process.
//   - RequestID: an opaque correlation string set by HTTP middleware, used for
//     logging and distributed tracing.
//
// These values are set by HTTP middleware before any service method is called
// (or by trusted code via WithSystemActor). Service methods read them by
// passing the incoming ctx to the accessor functions. They are not method
// parameters because they are constant for the duration of a request and need
// not be threaded through every call site individually.
//
// Action and target are NOT context values; they are explicit parameters on
// Authorize and Observe because they differ per service call and context values
// survive call boundaries poorly when they are method-specific.
package opctx

import (
	"context"
	"time"
)

// contextKey is a package-private type for context keys. Using an unexported
// struct type prevents collisions with keys from other packages, including
// packages that also use an integer-based key type.
type contextKey struct{ name string }

var (
	authContextKey = contextKey{"authContext"}
	requestIDKey   = contextKey{"requestID"}
)

// AuthContext is the authority subject of an operation. All ids are internal
// (entities.id and similar) and never leave the process.
type AuthContext struct {
	// PrincipalID is the entities.id of the authenticated principal. Under
	// impersonation it is the target profile's holder.
	PrincipalID int64
	// ProfileID is the entities.id of the acting profile: the effective actor.
	ProfileID int64
	// ImpersonatorPrincipalID is 0 unless impersonating; otherwise the
	// administrator's own principal. A non-zero value implies SessionID is
	// also set: an impersonating context always carries a session and is never
	// exempt from the operation-level assurance gate; only trusted system-actor
	// contexts and the anonymous context skip it. The host's authentication
	// middleware derives impersonation from the session row it loads, and the
	// same row supplies SessionID, so the invariant holds by construction:
	// this package does not validate it.
	ImpersonatorPrincipalID int64
	// SessionID is the sessions.id; 0 for non-interactive, system and
	// anonymous contexts. Always non-zero when ImpersonatorPrincipalID is,
	// because the host's authentication middleware reads both from the same
	// session row.
	SessionID int64
	// CredentialID is the credentials.id for non-interactive calls (API key,
	// SSH); 0 otherwise.
	CredentialID int64
	// ACR is the session assurance (NIST AAL 1..3); 0 when none.
	ACR int16
	// AuthTime is when the session was last authenticated; zero when none.
	AuthTime time.Time
	// Anonymous is true only for the anonymous system actor's context.
	Anonymous bool
}

// WithAuthContext returns a new context carrying ac. It replaces any
// previously set AuthContext.
//
// It does not validate ac, and in particular does not check that a non-zero
// ImpersonatorPrincipalID comes with a non-zero SessionID. The host's
// authentication middleware derives the impersonator and the session id from
// the same session row, so a context built from an authenticated request holds
// the invariant by construction; trusted code that builds an AuthContext by
// hand must uphold it itself.
func WithAuthContext(ctx context.Context, ac AuthContext) context.Context {
	return context.WithValue(ctx, authContextKey, ac)
}

// Auth returns the AuthContext from ctx. Returns the zero value, false if not set.
func Auth(ctx context.Context) (AuthContext, bool) {
	ac, ok := ctx.Value(authContextKey).(AuthContext)
	return ac, ok
}

// ProfileID returns the effective actor's profile entity ID from ctx.
// Returns 0, false if ctx carries no AuthContext.
func ProfileID(ctx context.Context) (int64, bool) {
	ac, ok := Auth(ctx)
	if !ok {
		return 0, false
	}
	return ac.ProfileID, true
}

// WithSystemActor returns a new context carrying an AuthContext for a system
// actor with the given principal and profile ids; Anonymous is false and every
// other field is zero. For trusted code only: it asserts authority without
// authentication.
func WithSystemActor(ctx context.Context, principalID, profileID int64) context.Context {
	return WithAuthContext(ctx, AuthContext{PrincipalID: principalID, ProfileID: profileID})
}

// WithRequestID returns a new context carrying the given request correlation ID.
// It replaces any previously set request ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestID returns the request correlation ID from ctx, or "" if not set.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}
