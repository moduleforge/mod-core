// Package authz defines the Authorizer interface consumed by all service
// methods in the system, plus RequireAuthenticated, a contract-adjacent
// authentication-only helper that needs no implementation, and RequireAuth,
// the HTTP middleware that applies it as stage 1 (401) of the error-precedence
// rule.
//
// Authorizer is intentionally narrow: one method, called pre-op, on every
// operation including reads. The implementation is consumer-supplied; this
// package defines the contract, plus RequireAuthenticated below.
//
// Type-level checks (admin-gated create, type-scoped list) are a separate
// question from entity-level ones and must not be expressed through Authorize's
// target. They go through AuthorizeType, which uses the optional TypeAuthorizer
// capability when the Authorizer provides it and otherwise fails closed to a
// nil-target Authorize call. Type-level checks within an owner (create or list
// resources of a type owned by a given entity) go through AuthorizeTypeIn,
// which uses the optional OwnerScopedTypeAuthorizer capability and otherwise
// falls back to AuthorizeType.
//
// The acting user's identity is resolved from ctx by the implementation using
// the opctx package (opctx.ProfileID, opctx.Auth). operation and target
// are explicit parameters because they differ per service call and context
// values survive call boundaries poorly when they are method-specific.
//
// A non-nil error aborts the calling service method immediately. Implementations
// should return distinguishable error values so HTTP handlers can map
// "not authenticated" to 401 and "authenticated but not allowed" to 403.
package authz

import (
	"context"
	"reflect"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/opctx"
)

// Authorizer gates every operation in the system. A single Authorizer
// implementation is wired per application at the composition root; peer modules
// receive it via their service constructors.
//
// operation is a stable, lower-case verb string describing the operation:
//
//	"read", "list", "create", "update", "delete"
//
// "search" is not a separate operation — searches authorize as "list" (same
// security question: may this actor discover this resource?). Domain-specific
// verbs (e.g. "impersonate", "login", "grant", "revoke") are permitted where the
// standard set is insufficient.
//
// target is always an entities.id: the internal entity ID of the object being
// acted on (or the parent entity for dependent data, such as a legal entity's
// contacts), or nil when no specific target exists yet (create / list /
// search). The Authorizer operates *before* any retrieval or instantiation of
// the target; it never needs more than the ID. For an entity target, if policy
// needs the target's resource type, the implementation looks it up by ID.
//
// target must never be a types.id. Passing one is a caller bug that an
// implementation cannot detect, because entities.id and types.id are both
// int64 and both sequences start at 1: an entity-semantic implementation will
// match the value against an unrelated entity, which is an authorization
// bypass. Type-level checks go through AuthorizeType, and implementations that
// can answer them implement TypeAuthorizer. A type's own entity
// (types.entity_id) is a legitimate entities.id target for entity-level
// operations on the type entity itself, for example "read" or "grant". It is
// never a stand-in for the type id in a type-level "create" or "list" check.
// (The ecosystem call-shape table in
// docs/mf-standards/architecture/authorization-design.md currently says
// otherwise; mod-authz is required to deliver the corrected table.)
//
// Instance semantics: a conforming implementation also allows
// Authorize(op, &instance) when the actor chain holds a grant, for an operation
// satisfying op, on the entity of the instance's exact fundamental type
// (directly or through target groups), unless the target is itself a type
// entity. GrantTableGenerator's list-side accessible_<slug>_ids_for_actor
// functions apply the same rule, so an implementation that omits it makes list
// and single-row checks disagree for type-grant holders. This makes a type grant
// instance-wide; see docs/architecture/type-level-authorization.md for the
// warning.
//
// The Authorizer resolves the effective actor from ctx via the opctx accessors.
// The effective actor is opctx.ProfileID; under impersonation it is the
// impersonated profile, and the administrator is carried separately in
// AuthContext.ImpersonatorPrincipalID.
//
// Evaluation order. A conforming implementation evaluates, in order:
//
//  1. the wildcard arm (operator actors only);
//  2. entity grants and type-entity grants (grant scope "entity");
//  3. owned-scope grants (grant scope "owned");
//  4. the own arm: the target's owner_id equals profile_own_subject(actor)
//     and the operation's ownership_confers is set.
//
// The "impersonate" operation is never conferred by ownership.
//
// Trust and assurance. A conforming implementation trusts the installed
// AuthContext: liveness and profile availability are checked once per request
// by the host's authentication middleware, not by Authorize. The
// operation-level assurance gate (the operation's minimum
// authentication-context class and maximum authentication age) applies to
// contexts that carry a session or credential. The only exemptions are a
// context carrying the explicit system-actor marker (opctx.IsSystemActor) and
// the anonymous context; a context with neither a session nor a credential
// that does not carry the marker is not exempt, and an implementation fails
// closed for it. A context with a non-zero ImpersonatorPrincipalID always
// carries a session, is never a system actor and is never exempt from the
// gate. The host's authentication middleware derives impersonation from the
// session row, which also supplies SessionID, so this invariant holds by
// construction and neither opctx.WithAuthContext nor Authorize validates it.
//
// Implementation-level gates. Beyond the operation-level gate, a conforming
// implementation may apply further gates in a prelude that runs before the
// arms above, for example refusing (apiresp.ErrForbidden) an actor outside the
// target's owning party whose session or credential does not meet that
// party's authentication policy, even when a wildcard, grant or ownership arm
// would otherwise allow the operation. Such a refusal is not a contract
// violation. The same exemptions apply: system-actor and anonymous contexts
// skip it. An implementation that adds such a gate must apply the same
// predicate on the list side, through the row-filter hook of the generated
// access functions (setup.NewRowFilterGenerator, with the request's
// authentication inputs bound by setup.BindAuthInputs), or list and
// single-row checks disagree.
//
// An assurance refusal is returned as the shared action-required error built
// with apiresp.ActionRequired (for example
// fmt.Errorf("...: %w", ErrStepUpRequired)), so apiresp.WriteError renders it
// as an action wherever it surfaces rather than as a plain 403.
type Authorizer interface {
	Authorize(ctx context.Context, operation string, target *int64) error
}

// TypeAuthorizer is an optional capability of an Authorizer: it answers
// type-level questions ("may the effective actor create/list resources of type
// typeID?") distinctly from entity-level ones. typeID is a types.id, never an
// entities.id. It answers type-scoped authority only:
//
//   - wildcard grants (target_id IS NULL), and
//   - grants whose target is the exact type's entity (types.entity_id for
//     typeID), held directly or through target-group membership, by the actor
//     or any actor group in its chain.
//
// Instance access is answered by Authorize, not by this capability. It never
// consults entity ownership. It never walks to parent or child types:
// a grant on a parent type does not cover its subtypes. It never treats typeID
// as an entities.id. Callers should not invoke it directly; use AuthorizeType.
type TypeAuthorizer interface {
	AuthorizeType(ctx context.Context, operation string, typeID int64) error
}

// AuthorizeType performs a type-level authorization check against az. It is the
// one call every module should use for type-level create/list checks.
//
// It fails closed with apiresp.ErrForbidden when az is nil or typeID is not
// positive, without calling az. If az implements TypeAuthorizer, that result
// is returned unchanged and is final (a deny is never retried through
// Authorize). Otherwise it calls az.Authorize(ctx, operation, nil): a nil
// target is the core contract's "no specific target", which implementations
// answer from wildcard grants only, so decorators, foreign authorizers, and
// stubs that hide or lack AuthorizeType still fail closed. The fallback
// therefore denies type-grant holders: a type grant takes effect only through
// an implementation that provides TypeAuthorizer.
//
// AuthorizeType never passes typeID, or any non-nil target, to Authorize:
// typeID is a types.id and Authorize's target is an entities.id, so doing so
// would match an unrelated entity.
//
// The nil check detects only an untyped-nil Authorizer. A typed-nil pointer
// held in the interface is not detected, and the TypeAuthorizer method call
// may panic on the nil receiver. That fails closed (a panic is never an
// allow), but Authorizers must be constructed non-nil.
func AuthorizeType(ctx context.Context, az Authorizer, operation string, typeID int64) error {
	if az == nil || typeID <= 0 {
		return apiresp.ErrForbidden
	}
	if ta, ok := az.(TypeAuthorizer); ok {
		return ta.AuthorizeType(ctx, operation, typeID)
	}
	return az.Authorize(ctx, operation, nil)
}

// OwnerScopedTypeAuthorizer is an optional capability of an Authorizer: it
// answers "may the effective actor perform operation on resources of type
// typeID owned by ownerID?" (creation and listing within an owner). typeID is a
// types.id and ownerID is an entities.id, never the reverse. Callers should not
// invoke it directly; use AuthorizeTypeIn.
//
// A conforming implementation allows the call when any of these holds for the
// effective actor (opctx.ProfileID) and its actor chain:
//
//   - a wildcard grant (operator actors only);
//   - a type-entity grant on the exact type (types.entity_id for typeID);
//   - an owned-scope grant with target_id = ownerID whose target_type_id is
//     NULL, equals typeID, or, when include_subtypes is set, is an ancestor of
//     typeID;
//   - the own arm: ownerID = profile_own_subject(actor) and the operation's
//     ownership_confers is set ("impersonate" is never conferred by
//     ownership).
//
// These four arms are evaluated subject to the same implementation-level
// prelude gates as Authorize (see Authorizer, "Implementation-level gates"):
// an implementation may refuse before the arms, so a wildcard or grant holder
// can still be refused.
type OwnerScopedTypeAuthorizer interface {
	AuthorizeTypeIn(ctx context.Context, operation string, typeID int64, ownerID int64) error
}

// AuthorizeTypeIn answers "may the actor perform operation on resources of type
// typeID owned by ownerID?" (creation and listing within an owner). It is the
// one call every module should use for owner-scoped type-level checks.
//
// ownerID == nil delegates to AuthorizeType. Otherwise it fails closed with
// apiresp.ErrForbidden, without calling az, when az is nil (including a
// typed-nil pointer, map, slice, func or chan held in the interface), typeID
// <= 0, or *ownerID <= 0. If az implements OwnerScopedTypeAuthorizer, it is
// called with *ownerID and its result is returned unchanged and is final. An az
// without the capability falls back to AuthorizeType: it never falls back to
// Authorize with a non-nil target, because typeID is a types.id and ownerID is
// not the target of an entity-level check, so doing so would match an unrelated
// entity. The fallback therefore denies owned-scope and own-arm holders: those
// take effect only through an implementation that provides
// OwnerScopedTypeAuthorizer.
func AuthorizeTypeIn(ctx context.Context, az Authorizer, operation string, typeID int64, ownerID *int64) error {
	if ownerID == nil {
		return AuthorizeType(ctx, az, operation, typeID)
	}
	if isNilAuthorizer(az) || typeID <= 0 || *ownerID <= 0 {
		return apiresp.ErrForbidden
	}
	if oa, ok := az.(OwnerScopedTypeAuthorizer); ok {
		return oa.AuthorizeTypeIn(ctx, operation, typeID, *ownerID)
	}
	return AuthorizeType(ctx, az, operation, typeID)
}

// isNilAuthorizer reports whether az is an untyped nil or an interface holding
// a nil pointer, map, slice, func or chan.
func isNilAuthorizer(az Authorizer) bool {
	if az == nil {
		return true
	}
	switch v := reflect.ValueOf(az); v.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Func, reflect.Chan:
		return v.IsNil()
	}
	return false
}

// OpResolver resolves an operation slug to the set of operation IDs that
// satisfy it (the reverse-implies / satisfied-by closure). Peer modules that
// issue list queries against access functions use this to compute the op_ids
// slice without importing the full authz-api module.
//
// The returned slice is owned by the resolver; callers MUST NOT mutate it.
// Returns nil and an error for unknown slugs.
//
// OperationRegistry in authz-api implements this interface. Inject it at the
// composition root (users-module main.go) and pass it down to every service
// constructor that issues list queries.
type OpResolver interface {
	SatisfiedBy(slug string) ([]int32, error)
}

// RequireAuthenticated is an authentication-only check — it answers "is there
// a non-anonymous effective actor on this context?", not "may this actor
// perform this operation?"; the latter question stays with Authorizer.Authorize.
// It returns apiresp.ErrUnauthenticated — which HTTP handlers map to 401 — when
// ctx carries no opctx.AuthContext, the AuthContext has Anonymous set, or its
// ProfileID is not positive (a zero-value or malformed AuthContext fails
// closed), and nil otherwise. Impersonating and system-actor contexts with a
// positive ProfileID pass.
//
// Behavior change: the anonymous actor no longer passes this 401 gate. An
// anonymous AuthContext is installed so that unauthenticated callers still have
// an effective actor for authorization; it does not make the caller
// authenticated. It is a free function rather than an Authorizer method so
// callers need no Authorizer instance and no existing implementation needs to
// change.
func RequireAuthenticated(ctx context.Context) error {
	ac, ok := opctx.Auth(ctx)
	if !ok || ac.Anonymous || ac.ProfileID <= 0 {
		return apiresp.ErrUnauthenticated
	}
	return nil
}
