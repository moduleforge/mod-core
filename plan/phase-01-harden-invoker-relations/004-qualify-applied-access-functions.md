# Qualify Applied Access Functions

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task hardens the standalone path that installs the generated `accessible_<slug>_ids_for_actor` functions. `setup.ApplyFuncs` will schema-qualify every canonical reference in the generated DDL before executing it, so a session-local temp table or an earlier-schema object cannot change an access function's result set. The text that `GenerateFuncs` and `GenerateForResource` emit stays **byte-identical**: app-mfmanager's managed-mode rewriter depends on those names appearing bare, and so do downstream text tests. Use the standard `implement-task` flow.

Depends on task 002 ([measure list search-path cost](./002-measure-list-search-path-cost.md)). Read its `## Results` first:

- verdict **Q**: implement requirements 1-6 as written;
- verdict **S**: implement the alternative in requirement 2b instead of 2a; everything else is unchanged;
- if 002 halted, or recorded no verdict, stop and report without changes.

Background, including why the body text must not change, is in [the design note](../notes/invoker-relations-design.md#constraint-1-app-mfmanager-rewrites-the-generators-output-and-fails-closed). The frozen-`GrantTableGenerator`-body constraint from type-scoped-grants is formally relaxed for this plan, but this design does not use the relaxation. Do not edit the body or `sharedCTEPrefix` text.

## Requirements

1. **Canonical names.** Define them in one unexported place in `api/authz/setup`:
   - relations: `entities`, `types`, `grants`, `authz_actor_group_members`, `authz_target_group_members`;
   - function: `type_is_or_descends_from`.

   This is the same set as `app-mfmanager/api/pgownership/accessfuncs.go:82-101`. Add a comment noting the coupling.
2. **a. Qualification inside `ApplyFuncs` (verdict Q).** After `GenerateFuncs` and before `Exec`, inside the same transaction:
   - **Resolve schemas.** Look up the schema of each canonical name that appears bare in the generated text. Use `pg_catalog` (`pg_class` for relations, `pg_proc` for the function) and exclude `information_schema` and every `pg\_%` schema, so `pg_temp_N`, `pg_toast` and `pg_catalog` can never be chosen. Prefer `public` when the name exists there. Otherwise use the single schema that has it. Fail with a clear error naming the candidates when it is ambiguous among non-`public` schemas, or naming the object when it exists nowhere. This mirrors `resolveRelationSchema`/`resolveFunctionSchema` in `app-mfmanager/api/pgownership/`.
   - **Rewrite.** Replace every bare occurrence with the quoted, qualified form (`"<schema>"."<name>"`). Use an unexported tokenizer with the same skip rules as app-mfmanager's `qualifyIdentifiers` (`accessfuncs.go:155-266`): skip single-quoted literals, double-quoted identifiers, `--` and `/* */` comments, and any identifier preceded by `.`. Match names case-insensitively. Do not skip dollar-quoted bodies. Port it with attribution in a comment; do not import app-mfmanager.
   - **Leave unqualified:** the `CREATE OR REPLACE FUNCTION accessible_<slug>_ids_for_actor` header name (where the function lands is unchanged), CTE names, and any name outside the canonical set, such as a composite generator's own relations.
   - **Never fail on missing names.** A name that does not appear in the text, as with `DenyingGenerator`, `PermissiveGenerator` or mod-repos' composite, is simply not resolved. Unlike app-mfmanager, `ApplyFuncs` serves arbitrary generators.
   - **No `SET` clause** on the created functions.

   **b. Alternative (verdict S only).** Instead of rewriting, add to the same transaction, after the DDL, `ALTER FUNCTION accessible_<slug>_ids_for_actor(BIGINT, INT[]) SET search_path = <distinct resolved schemas, public first>, pg_temp` for each slug. Resolve schemas as in 2a.
3. **Leave `GenerateFuncs`, `GenerateForResource`, `PermissiveGenerator` and `DenyingGenerator` unchanged.** Update the doc comments on the `setup` package, on `ApplyFuncs` and on `GrantTableGenerator`:
   - the body text is deliberately unqualified, because app-mfmanager rewrites it and fails closed if a canonical name stops appearing bare;
   - `ApplyFuncs` qualifies on the standalone path;
   - callers that bypass `ApplyFuncs` and execute `GenerateFuncs` output directly must qualify for themselves.
4. **Unit tests** in `api/authz/setup/`:
   - Tokenizer cases: a string literal containing a canonical name; line and block comments; `e.entities`-style dotted references; already-quoted or qualified names (rewriting twice is a no-op); mixed case; the `$$` delimiters; CTE names and the function header name untouched; and a composite-style appended arm whose `namespaces` stays bare while its `entities` is rewritten.
   - A contract test that locks app-mfmanager's coupling. Every canonical name appears at least once **bare** in `GenerateFuncs(NewGrantTableGenerator(), slugs)` output, and no canonical name appears qualified. Name the coupling in the test comment.
   - All existing tests in `setup_test.go` pass **unmodified**.
5. **Integration tests** (`//go:build integration`, in the `api/authz/setup` package, reusing `grant_table_integration_test.go`'s harness and `setupLocalAuthzSchema`):
   - **Installed definition.** After `ApplyFuncs(NewGrantTableGenerator())`, each installed function's `prosrc` names every canonical reference qualified and none bare (reuse the tokenizer as the checker). Its `proconfig` is NULL. Under verdict S, assert the pinned `proconfig` instead.
   - **Shadow resistance.** In a rolled-back transaction on one connection, after the real functions are installed:
     - a temp `grants` table holding a wildcard row for an actor with no real grants leaves that actor's `accessible_natural_person_ids_for_actor` result unchanged;
     - a temp `entities` table forging `owner_id = actor` on another person's entity leaves the result unchanged;
     - a temp `authz_actor_group_members` row placing an actor in a group that really holds a wildcard grant leaves the result unchanged.

     Compare against the result computed before the shadow existed.
   - **Other generators.** `ApplyFuncs` with `DenyingGenerator` and with `PermissiveGenerator` still succeeds and behaves as before.
   - **Resolution preference.** Create a same-named `entities` table in a second, non-`public` schema in a rolled-back transaction, and check that resolution still picks `public` without error. A test of the ambiguous or absent error paths is optional if it is impractical; if so, cover the selection logic with a unit test over a stubbed query result.
   - **Mutation check.** Confirm that the shadow tests fail when the qualification step is bypassed. Record this in the report and restore the code.
6. **Downstream compatibility (read-only; edit no sibling repo).**
   - Grep the sibling repos for assertions on installed access-function source (`prosrc`, `pg_get_functiondef`), for example `app-mftodo/cmd/server/appsetup/access_integration_test.go`. Confirm they check only stub-versus-real markers such as `WHERE FALSE` or `WITH RECURSIVE ActorChain` that qualification preserves.
   - Optionally, run app-mfmanager's `api/pgownership` unit tests against this worktree's `core-api`. Use a scratch `go.work` that lives outside every repository, selected with `GOWORK=<scratch path>`, with a `replace` of `github.com/moduleforge/core-api` pointing at this worktree's `api/`.

   Report findings. If you find a real downstream break, file it with `followups_add` rather than editing the sibling repo.

## Validation

- `git diff` shows no change to the text of `sharedCTEPrefix` or `GenerateForResource`'s body in `api/authz/setup/grant_table.go`; comment-only edits there are allowed. `setup.go`'s `GenerateFuncs` format string is unchanged.
- `cd api && make lint && make test` pass, and `setup_test.go`'s pre-existing tests are unmodified.
- The full integration suite passes on a throwaway container, following AGENTS.md "Integration tests", including every `TestGrantVerification_*` test and the new tests.
- The mutation-check result and the downstream compatibility findings are recorded in the report.
- Changed files, excluding `plan/`, are limited to `api/authz/setup/` (source and tests).

## Metadata

architectural_impact: true

## Assumptions

- Task 002's verdict is Q (expected). Under Q the installed bodies stay inlinable, because literal qualification does not affect inlining.
- In standalone deployments every canonical relation is in `public`, but resolution is computed, not assumed.
- Docker is available. If it is not, a local throwaway Postgres 14+ database is acceptable, and the report must say so. Never use `make dev.start`/`dev.restart`/`dev.stop`/`clean.data` or `users-module-postgres`.

## References

- `api/authz/setup/setup.go`, `api/authz/setup/grant_table.go`, `api/authz/setup/setup_test.go`, `api/authz/setup/grant_table_integration_test.go`
- `app-mfmanager/api/pgownership/accessfuncs.go:64-347`, the reference implementation of resolution and rewriting
- `app-mfmanager/docs/architecture/managed-app-foundation-access.md`, section "The eight bodies are schema-qualified at generation time"
- `mod-repos/api/authz/generator.go:112-200`, a composite generator that appends arms to the delegate's text

## Checkpoint hints

- After the tokenizer and its unit tests
- After schema resolution and the `ApplyFuncs` wiring
- After the integration tests
- After the downstream compatibility checks

## Status

- Outcome: succeeded (2026-10-16). Task 002 verdict Q implemented (requirements 1-6 as written, option 2a).
- Source: `api/authz/setup/qualify.go` (canonical names, resolution, ported tokenizer), `api/authz/setup/setup.go` (`ApplyFuncs` wiring and doc comments), `api/authz/setup/grant_table.go` (doc comment only). Tests: `api/authz/setup/qualify_test.go`, `api/authz/setup/export_test.go` (test-only exports), `api/authz/setup/qualify_integration_test.go`.
- Validation: `make lint && make test` pass; full integration suite (`./...`, throwaway `postgres:16` container, removed afterwards) passes including every `TestGrantVerification_*` and the new tests; `setup_test.go` unmodified; `sharedCTEPrefix`, `GenerateForResource` body and the `GenerateFuncs` format string unchanged.
- Mutation check: with the `qualifyGenerated` result discarded in `ApplyFuncs`, `TestApplyFuncs_InstalledDefinitionIsQualified` and all three `TestApplyFuncs_ShadowResistance` subtests fail; code restored.
- Downstream (read-only): `app-mftodo/.../access_integration_test.go` asserts only `WHERE FALSE` / `ActorChain` markers, which qualification preserves; app-mfmanager `api/pgownership` unit tests pass against this worktree's `core-api` via a scratch `go.work` outside every repo. No real downstream break found.
