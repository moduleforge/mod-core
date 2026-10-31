# Profile Row Lock Query, Trusted Organization CreateInTx And Policy Confirmation Index

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves three requests mod-users filed against mod-core (all in **mod-users'** project
followups, `/Users/zane/playground/moduleforge/mod-users`):

- `FAK8`: mod-core's `coredb` cannot read a `profiles` row `FOR UPDATE`, so mod-users'
  `lockProfile` (mod-users `api/internal/service/profile_service.go`) runs its own
  `SELECT ... FROM public.profiles WHERE entity_id = $1 FOR UPDATE` and scans into
  `coredb.Profile`, coupling mod-users to mod-core's column list at run time. Add a generated
  `GetProfileByEntityIDForUpdate` query.
- `0b75`: `coreservice.OrganizationService.Create` always authorizes and opens its own
  transaction, so mod-users' bootstrap (`api/internal/service/bootstrap_service.go`,
  `createOrganization`) composes `CreateEntity(WithoutOwner)` with the raw `CreateLegalEntity` and
  `CreateOrganization` queries in its own transaction, skipping mod-core's field normalization,
  `tax_id` encryption and `create organization` observation. Add a trusted
  `OrganizationService.CreateInTx(ctx, tx, in, opts...)`: no authorization, an explicit owner
  option, in-transaction observation; mirror `NaturalPersonService.CreateInTx`.
- `h0m8`: mod-users' `dropPolicyConfirmations` runs
  `DELETE FROM profile_policy_confirmations WHERE party_id = $1`. The table is mod-core's
  (`model/migrations/0001_baseline.sql`), and its only index is the primary key
  `(profile_id, party_id)`, whose leading column is not `party_id`. Add an index on
  `profile_policy_confirmations(party_id)`.

Suggested roles: developer-go with developer-sql. Runs last in this phase, after task 006; it
edits `0001_baseline.sql` after task 002.

## Requirements

1. **`FAK8`: row-lock query.**
   - Add `-- name: GetProfileByEntityIDForUpdate :one` to `model/queries/profiles.sql`, selecting
     the same columns as `GetProfileByEntityID` with `FOR UPDATE`, and regenerate `model/db/` with
     `cd model && make gen` (sqlc). Commit the generated files.
   - Adding a query extends the generated `coredb.Querier` interface. Update every mod-core fake
     that implements it in full. **Downstream impact:** sibling test fakes that implement
     `coredb.Querier` in full, without embedding the interface, stop compiling. In the sibling plan
     worktrees these exist at least in mod-authz (`api/service/mock_test.go`) and mod-repos
     (`api/httpapi/mock_test.go`). Check each one with the scratch-`go.work` method in Validation
     item 5 (`go vet ./...` compiles test files). If the new method would newly break a sibling's
     test build, do not ship that: put the query where it does not extend `coredb.Querier` (for
     example a second sqlc output package for locking reads, configured in `model/sqlc.yaml`) and
     justify the choice in the report. A sibling fake that already fails to compile for unrelated
     reasons (for example a removed query) is not your regression; report it as a finding.
   - Document the query in `AGENTS.md` (the `model/` or `service/` row, wherever queries are
     listed) and in `model/README.md` if it lists queries.
2. **`0b75`: trusted `OrganizationService.CreateInTx`.**
   - Signature in the shape `CreateInTx(ctx context.Context, tx pgx.Tx, in CreateOrganizationInput, opts ...CreateOption)`
     returning what `Create` returns (or what `NaturalPersonService.CreateInTx` returns, plus the
     entity id, if that serves the caller better; justify). The owner comes from the options
     (`WithOwner`, `WithoutOwner`, `WithCreatedBy`); with no owner option the default is the same
     as `CreateEntity`'s.
   - It never calls the Authorizer. Its doc comment says it is for trusted, already-authorized
     callers composing organization creation into a larger transaction, and that the caller must
     call `ObserveAfterCommit` after commit (as `NaturalPersonService.CreateInTx` documents).
   - It applies exactly the same normalization and validation as `Create` (trimmed `legal_name`
     required, `legal_form` validated, blank `jurisdiction` and `registration_number` stored as
     NULL, trimmed non-blank `tax_id` encrypted with the rotating cipher) and calls the in-tx
     observer (`create`, `organization`) with the same audit map. Refactor `Create` so both share
     one in-transaction helper; `Create`'s behaviour, including authorization order and errors,
     must not change.
   - Add it to the `OrganizationServicer` interface only if no implementation outside mod-core
     exists (none was found in the sibling plan worktrees when this task was written; re-check)
     and mod-core's own fakes are updated; otherwise expose it on `*OrganizationService` only.
   - Tests: unit tests for normalization, validation and observer calls (including observer error
     rolling back), and an integration test that creates an organization with `WithoutOwner` and
     with `WithOwner` inside a caller transaction, without any Authorizer call, and checks the
     stored row, the encrypted `tax_id` and that nothing is visible before commit.
   - Update `AGENTS.md`'s `service/` row (the `OrganizationService` sentence).
3. **`h0m8`: index.** Confirm `profile_policy_confirmations` is defined in mod-core's
   `model/migrations/0001_baseline.sql` and that no existing index leads with `party_id`. Then add
   `CREATE INDEX profile_policy_confirmations_party_id_idx ON profile_policy_confirmations(party_id);`
   next to the table, editing the baseline in place (mod-core is pre-release; earlier remediation
   work edited the baseline in place). Add an integration assertion that the index exists
   (`pg_indexes`). While there, check whether `confirmed_by_profile_id` (a foreign key to
   `profiles` with `ON DELETE RESTRICT`) needs an index for the RESTRICT check, and report it as a
   finding rather than adding it.
4. **Downstream.** `core-model` and `core-api` are consumed by mod-users, mod-authz, mod-audit,
   mod-billing, mod-tokens, mod-workflows, mod-tasks, mod-repos, app-mfmanager (and outside this
   plan mod-tags, mod-contacts, mod-notifications). This task must not break their builds:
   additions only, no exported name or signature changes, and requirement 1's fake check.
   Switching mod-users' `lockProfile` and bootstrap to the new APIs is mod-users' work, out of
   scope here; describe in the report what mod-users must change to adopt them.
5. **Working rules.**
   - Work only in your task worktree. Never run `scripts/link-siblings.sh` (in any repository) and
     never run a bare `make preflight` at a repository root in a plan or task worktree: both repoint
     shared sibling links. The sub-project `make build` targets' own tool checks are fine.
   - Run integration tests and `cd model && make lint` only against throwaway Postgres containers
     (the `AGENTS.md` recipe, "Integration tests (throwaway Postgres)"). Never use `make dev.start`
     or the shared `users-module-postgres` container. Remove your container even when tests fail.
   - Never edit mod-users or any other sibling.
6. **Findings.** File any out-of-scope issue (including sibling-owned ones, naming the sibling
   repository and file in the text) with `followups_add`, `plan_slug: identity-model-impl`,
   `phase_slug: identity-engine-proof-remediation`, and a `type:` tag. Never edit any
   `followups.yaml` and never remove a followup. In the report, state that the mod-core parts of
   `FAK8`, `0b75` and `h0m8` are resolved; they live in mod-users' store, so the manager decides
   whether they stay open for mod-users' adoption.

## Validation

1. `cd model && make gen` produces no further diff after your commit (generated code is current),
   and `cd model && make verify` and `cd model && make lint` pass.
2. The new unit and integration tests pass; the `CreateInTx` integration test fails if the
   in-transaction observer call or the `tax_id` encryption is removed.
3. From the task worktree root: `make build` and `make test` pass; `cd api && make lint` passes.
4. The full integration suite passes against a throwaway Postgres (the `AGENTS.md` recipe), and no
   container of yours is left running.
5. **mod-users still builds against the changed mod-core**, without editing mod-users. Record
   `git -C /Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl status --porcelain`
   before and after; it must be unchanged.
   - Against this task's change (before merge): write a scratch `go.work` in your scratch directory
     (never inside a sibling) with a `go` directive no lower than mod-users' `api/go.mod`,
     `use /Users/zane/playground/moduleforge/mod-users/worktrees/plan/identity-model-impl/api`, and
     the unversioned replaces `replace github.com/moduleforge/core-api => <your task worktree>/api`
     and `replace github.com/moduleforge/core-model => <your task worktree>/model`. In mod-users'
     `api/` directory run `GOWORK=<scratch>/go.work go build ./...`,
     `GOWORK=<scratch>/go.work go vet ./...` and `GOWORK=<scratch>/go.work go vet -tags=integration ./...`.
     All must pass, or fail identically on an unchanged checkout (record that baseline first).
     Repeat with a `use` of mod-authz's and mod-repos' `api/` modules (requirement 1's fake check).
   - Against the plan state: in the mod-users plan worktree run
     `MODULEFORGE_SIBLINGS_DIR=/Users/zane/playground/.flow/siblings/mod-users make build.api`. It
     must pass (it builds against mod-core's plan worktree; the phase gate repeats it after merge).
6. `git diff --stat` (excluding `plan/`) touches only `model/queries/`, `model/db/`,
   `model/migrations/0001_baseline.sql`, `model/sqlc.yaml` (only if requirement 1 needs it),
   `api/service/`, mod-core test fakes, integration tests, `AGENTS.md`, `model/README.md` and
   `docs/`. No sibling repository has uncommitted changes from this task.

## References

- `FAK8`, `0b75`, `h0m8`: mod-users project followups (`project_root`
  `/Users/zane/playground/moduleforge/mod-users`).
- `model/queries/profiles.sql` (`GetProfileByEntityID`), `model/sqlc.yaml`.
- `api/service/organization.go` (`Create`), `api/service/natural_person.go` (`CreateInTx`, the
  model to mirror), `api/service/entity.go` or wherever `CreateOption`, `WithOwner`,
  `WithoutOwner` and `WithCreatedBy` are defined.
- `model/migrations/0001_baseline.sql`: `profile_policy_confirmations`.
- mod-users (read-only): `api/internal/service/profile_service.go` (`lockProfile`),
  `api/internal/service/bootstrap_service.go` (`createOrganization`),
  `api/internal/service/party_policy.go` (`dropPolicyConfirmations`).

## Status

Succeeded, 2026-10-30. The profile row lock query is generated into a separate `model/dblock/` package (from `model/lockqueries/profiles.sql`, configured in `model/sqlc.yaml`) because adding it to `coredb.Querier` would break mod-authz's full fake (`api/service/mock_test.go`). `OrganizationService.CreateInTx` (and `OrganizationServicer.CreateInTx`) added in `api/service/organization.go`, sharing one in-tx helper with `Create`. Index `profile_policy_confirmations_party_id_idx` added to `model/migrations/0001_baseline.sql`. Validation: model gen/verify/lint, root build/test, api lint, full integration suite, and mod-users/mod-authz builds against this change all pass; mod-repos fails identically on an unchanged checkout. Finding filed for `confirmed_by_profile_id` index.
