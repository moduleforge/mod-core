# Exclude the Owner's Own Record From the Owned-Scope Arm

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task fixes findings KUfk and oigF (findings in this plan's plan/findings.yaml). The work targets the plan branch plan/identity-model-impl and lands through the ordinary per-task loop. Suggested role: developer-go with developer-sql.

## Requirements

1. The generated owned-scope arm never yields the owner's own row: add `AND e.id <> e.owner_id` (or equivalent) to the owned-scope SELECT in GenerateForResource (api/authz/setup/grant_table.go).
2. The stand-in single-row authorizer's owned-scope check (api/internal/authztest/authztest.go, the grants g ON g.scope = 'owned' AND g.target_id = e.owner_id join and any other owned-scope path) applies the same exclusion, so list and single-row checks agree.
3. An integration test seeds a self-owned user owner U with an owned entity, grants an actor an owned-scope grant on U (untyped, and typed with include_subtypes), and asserts U is absent from the list function result while the owned entity is present; the parity suite covers the same case against the stand-in.
4. The generator doc comment states the exclusion explicitly (an owned-scope grant never reaches the owner's own row, including self-owned users) and documents that p_op_ids must be exactly one request's satisfied-by closure, the own arm relying on mod-authz's operation-implication invariant (D6).
5. Golden/text tests on the generated body (api/authz/setup/setup_test.go) are updated for the new predicate.

## Validation

1. The new self-owned-owner integration test fails before the change and passes after.
2. make build, make test, cd api && make lint, cd model && make verify, and the integration suites (throwaway-Postgres recipe in AGENTS.md) are green.
3. TestListFunctionParity_EntitySemantic passes including the self-owned owner case.

## References

- KUfk — finding in this plan's plan/findings.yaml (owned-scope arm reaches a self-owned owner's own record).
- oigF — finding in this plan's plan/findings.yaml (own arm relies on the mod-authz operation-implication invariant; document it).

## Status

Outcome: succeeded (2026-10-21). Added `AND e.id <> e.owner_id` to the owned-scope arm in `api/authz/setup/grant_table.go` and to the stand-in `Authorize` owned-scope check in `api/internal/authztest/authztest.go`; generator doc comment now states the exclusion and the p_op_ids closure / D6 invariant. Golden text updated in `api/authz/setup/setup_test.go`. New `TestOwnedScope_SelfOwnedOwnerExcluded` and parity actors (plus a `user` access function and `user` parity slug) cover the self-owned owner case; the new tests failed before the change and pass after. make build, make test, api make lint, model make verify and the full integration suite are green.
