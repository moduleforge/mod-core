# Opctx Auth Context

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Replace `opctx`'s actor and sudo accessors with the ADR's single authority subject,
`opctx.AuthContext`, and migrate every mod-core call site to it, leaving mod-core building and
tested. Suggested role: `developer-go`. No standard skill covers it.

This task fixes the context model only. It does not change authorization semantics: the
anonymous-aware 401 gate, `AuthorizeTypeIn` and the `authz` documentation belong to task 003, which
depends on this task. The ADR task (001) runs in parallel.

## Requirements

1. **New `opctx` API** in `api/opctx/opctx.go`, exactly as fixed in section 7.1 of
   [the API surface](../notes/mod-core-api-surface.md) (other projects plan against these names):
   - `type AuthContext struct { PrincipalID, ProfileID, ImpersonatorPrincipalID, SessionID,
     CredentialID int64; ACR int16; AuthTime time.Time; Anonymous bool }` with the field meanings
     documented on each field.
   - `WithAuthContext(ctx, ac AuthContext) context.Context`, `Auth(ctx) (AuthContext, bool)`,
     `ProfileID(ctx) (int64, bool)` (the effective actor; false when no `AuthContext`), and
     `WithSystemActor(ctx, principalID, profileID int64) context.Context` (trusted code only; sets
     an `AuthContext` with those ids, `Anonymous` false, all other fields zero).
   - Remove `WithActor`, `ActorEntityID`, `WithSudoActor`, `SudoActorEntityID` and
     `EffectiveActorEntityID` outright, with no transitional shims (decision D8). The sudo-first
     rule is deleted.
   - `WithRequestID` / `RequestID` are unchanged.
   - Rewrite the package doc comment: the authority subject is the profile; impersonation is
     represented by `ImpersonatorPrincipalID`, not by a second actor; the internal ids never leave
     the process.
2. **Tests** in `api/opctx/opctx_test.go`: replace the actor and sudo tests with tests for
   round-tripping `AuthContext`, `ProfileID` with and without a context, `WithSystemActor`, and
   replacement semantics (a later `WithAuthContext` replaces an earlier one).
3. **Migrate every call site** of the removed accessors in mod-core. At planning time these were
   (verify with the grep in Validation; the list may have drifted):
   - `api/authz/authz.go` and `api/authz/middleware.go` (and their tests): mechanically switch
     `RequireAuthenticated` to `opctx.ProfileID`. Keep current behavior (any `AuthContext` passes);
     task 003 adds the anonymous rule. Do not rewrite the `authz` docs beyond what stops them
     naming removed functions.
   - `api/internal/authztest/authztest.go`: the stand-in authorizers resolve the actor via
     `opctx.ProfileID`.
   - `api/apiresp/ordertest/ordertest.go` and `ordertest_test.go`: replace the `Actor`, `Sudo` and
     `SudoOnly` identities with `AuthContext`-based ones (for example a `Profile(profileID)` identity
     installing an `AuthContext` with that `ProfileID`, and an `Impersonating(...)` identity if a
     test still needs to exercise impersonator fields). Keep `Anonymous` meaning "no
     `AuthContext`". `ordertest` is an exported test-helper package other modules may import, so
     list the removed and added identity names in the structured report.
   - `api/entity/authorize_resolve_test.go`; `api/service/entity.go`, `entity_test.go`,
     `mock_test.go`, `type_level_authz_integration_test.go`; `api/httpapi/apps_order_test.go`,
     `apps_test.go`, `apps_type_level_authz_integration_test.go`, `entities_order_test.go`,
     `entity_update_integration_test.go`, `field_crypto_keys_integration_test.go`,
     `handlers_test.go`, `mock_test.go`, and every user of the removed `ordertest` identities
     (for example `field_crypto_keys_order_test.go` and `require_auth_mount_test.go`, whose
     `TestRequireAuthMounted_SudoOnlyPassesGate` and `apps_test.go`'s
     `TestAppsCreate_SudoActorIsAuthenticated` become "an `AuthContext` passes the gate" tests).
   Test cases that existed only to prove sudo-first resolution are deleted, not ported; a test of
   "sudo-only identity passes the 401 gate" becomes a test that an `AuthContext` passes.
4. **`AGENTS.md`**: rewrite the `opctx/` row to describe `AuthContext`, its accessors and
   `WithSystemActor` (decision D16). Leave the `authz/` and `httpapi/` rows to task 003.
5. Do not edit `api/authz/setup/`, schema, queries or services beyond the call-site migration.

## Validation

- `grep -rn --include='*.go' -E '(opctx\.|func )WithActor\(|ActorEntityID|WithSudoActor|SudoActorEntityID|EffectiveActorEntityID|ordertest\.(Sudo|SudoOnly|Actor)\(' api`
  returns no matches (excluding `worktrees/`). (`WithSystemActor` is intended and is not matched.)
- `grep -n -E 'ActorEntityID|SudoActor' AGENTS.md` matches nothing in the `opctx/` row.
- `make build`, `make test`, and `cd api && make lint` pass.
- The integration suites that touch migrated files pass using the throwaway-Postgres recipe in
  `AGENTS.md` ("Integration tests (throwaway Postgres)"): at least `api/service`
  `type_level_authz_integration_test.go`, and `api/httpapi` `apps_type_level_authz_integration_test.go`,
  `entity_update_integration_test.go`, `field_crypto_keys_integration_test.go`.
- `go doc ./opctx` (from `api/`) lists exactly `AuthContext`, `WithAuthContext`, `Auth`,
  `ProfileID`, `WithSystemActor`, `WithRequestID`, `RequestID`.

## Assumptions

- No other participant has started; changing exported `opctx` and `ordertest` names breaks
  downstream modules by design, and they migrate in their own phases (decision D8, D15).
- `api/` stays compilable at the end of this task; task 003 starts from a green tree.

## References

- [Mod-core API surface](../notes/mod-core-api-surface.md), section 7.1 — the binding `opctx`
  contract.
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D8 (no shims, `Anonymous`
  flag) and D15/D16.
- [Work packages](../notes/work-packages.md), package 2 of this phase.
- `docs/architecture/identity-model.md`, "Sessions, tokens and the active profile" and
  "Impersonation" — the meaning of principal, profile, impersonator and session.

## Checkpoint hints

- After `api/opctx/` compiles with its new tests.
- After `api/authz`, `api/internal/authztest` and `api/apiresp/ordertest` are migrated.
- After `api/service`, `api/entity` and `api/httpapi` are migrated and `make test` passes.

## Status

- Outcome: succeeded (2026-10-20).
- Validation: removed-accessor grep returns nothing; `make build`, `make test`, `cd api && make lint` pass; `go vet -tags=integration ./...` clean; full integration suite passes on a throwaway Postgres (service and httpapi suites included); `go doc ./opctx` lists the contract names (`Auth` appears grouped under `AuthContext`).
- Changed: `api/opctx/`, `api/authz/`, `api/internal/authztest/`, `api/apiresp/ordertest/`, `api/entity/`, `api/service/`, `api/httpapi/`, `AGENTS.md` (`opctx/` row).
- `ordertest` identities: removed `Actor`, `Sudo`, `SudoOnly`; added `Profile(profileID)` and `Impersonating(profileID, impersonatorPrincipalID)`; `Anonymous` unchanged.
- Left for task 003: the `authz/` row of `AGENTS.md` still names `EffectiveActorEntityID`.
