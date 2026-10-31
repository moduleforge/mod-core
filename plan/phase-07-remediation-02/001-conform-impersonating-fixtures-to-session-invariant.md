# Give Impersonating Test Fixtures A Non-Zero SessionID

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes finding tajV (type:security). The impersonating test fixtures construct an AuthContext that carries an impersonator principal but no session, which conflicts with the opctx invariant that an AuthContext carries a session. The change conforms those fixtures to the invariant by giving them a non-zero SessionID.

The work targets the plan branch `plan/identity-model-impl` and lands through the ordinary per-task loop.

## Requirements

1. `ordertest.Impersonating` installs an AuthContext with a non-zero SessionID, keeping its exported signature unchanged; its doc comment notes the context carries a session per the opctx invariant.
2. The impersonating fixture in `api/authz/middleware_test.go` (TestRequireAuthImpersonating) also sets a non-zero SessionID.

## Validation

1. `ordertest_test.go` asserts that `Impersonating(3, 4)` yields ProfileID 3, ImpersonatorPrincipalID 4 and SessionID != 0.
2. A grep for `ImpersonatorPrincipalID` in `api/` finds no AuthContext literal with a non-zero impersonator and no SessionID.
3. `cd api && go test ./...`, `make build`, `make test` and `cd api && make lint` all pass.

## Metadata

architectural_impact: false

## References

- Finding tajV (type:security) in this plan's `plan/findings.yaml`.

## Status

succeeded, 2026-10-20. Validation all passed (logs in `.flow/validation-logs/`). Changed: `api/apiresp/ordertest/ordertest.go`, `api/apiresp/ordertest/ordertest_test.go`, `api/authz/middleware_test.go`, `api/opctx/opctx_test.go` (also given SessionID so the grep check holds).
