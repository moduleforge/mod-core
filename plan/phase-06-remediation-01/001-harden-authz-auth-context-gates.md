# Fail Closed On Zero Profile And Impersonation Assurance Exemption

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings OK6P and 4GCM (both type:security). The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop. Suggested role: developer-go. The task touches api/authz/authz.go, api/authz/middleware.go, api/authz/authz_test.go, api/opctx/opctx.go.

## Requirements

1. RequireAuthenticated returns apiresp.ErrUnauthenticated when the installed AuthContext has ProfileID <= 0, in addition to the existing missing-context and Anonymous cases; its doc comment and authz.RequireAuth's doc comment say so.
2. No exported name or signature in opctx or authz changes (ProfileID, WithSystemActor, RequireAuthenticated keep their signatures).
3. The Authorizer doc comment's Trust and assurance paragraph states that a context with ImpersonatorPrincipalID != 0 always carries a session and is never exempt from the operation-level assurance gate; only trusted system-actor contexts and the anonymous context skip it.
4. The AuthContext field comments in api/opctx/opctx.go (ImpersonatorPrincipalID or SessionID) state the same invariant, so implementers see it at the type.

## Validation

1. A table-driven test in api/authz shows RequireAuthenticated returning ErrUnauthenticated for no context, an Anonymous context, AuthContext{} and a context with ProfileID -1, and nil for a normal, an impersonating and a WithSystemActor context with positive ids.
2. RequireAuth answers 401 for a zero-value AuthContext in an httptest case.
3. go doc ./authz Authorizer (from api/) shows the impersonation sentence.
4. cd api && go test ./... , make build, make test and cd api && make lint pass; any existing test that installed a zero-ProfileID AuthContext as authenticated is updated to a positive id.

## Metadata

architectural_impact: false

## References

- Finding OK6P (type:security) in this plan's `plan/findings.yaml`.
- Finding 4GCM (type:security) in this plan's `plan/findings.yaml`.

## Status

Outcome: succeeded (2026-10-20). All validation passed (go test ./..., go doc Authorizer shows the impersonation sentence, make build, make test, api make lint). Changed: api/authz/authz.go, api/authz/middleware.go, api/opctx/opctx.go, api/authz/authz_test.go, api/authz/middleware_test.go. The existing impersonating test now carries a SessionID; no zero-ProfileID test needed changing.
