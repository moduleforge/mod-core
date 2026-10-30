# Harden Core Is Operator Profile

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves mod-core project followups `Q6ZQ`, `wZYK` and `O75M` (in mod-core's
`plan/followups.yaml`). `core_is_operator_profile(p_profile_id)` in
`model/migrations/0001_baseline.sql` answers "is this profile operator-trusted?" for mod-authz's
wildcard and type-entity grant triggers, mod-users' operator-admin check and mod-users' authorizer.
Today it ignores the profile's status and its holder's `principals.disabled_at` (`Q6ZQ`, `wZYK`):
an ended or suspended operator-party profile, or a disabled operator service account, still counts.
It also returns true for the anonymous system actor's profile (`O75M`); mod-authz excludes
anonymous itself, but every consumer should get the same answer from mod-core.

The function should judge profile status and holder availability itself (defence in depth), and
exclude the anonymous system actor.

Suggested roles: developer-sql with developer-go (tests). Runs after task 001 and before task 007,
which also edits `0001_baseline.sql`.

## Requirements

1. **Availability.** `core_is_operator_profile` returns false when:
   - the profile's `status` is `ended` or `suspended`, or
   - the holder's `principals.disabled_at` is not NULL.

   Keep `invited` and `active` profiles qualifying, so bootstrap and pre-provisioning flows that
   grant to an operator profile before it is accepted keep working. Before settling this, read
   the consumers listed in requirement 5 and confirm none relies on a suspended, ended or
   disabled operator profile qualifying. If one does, or if `invited` should not qualify, halt and
   report rather than guessing. (This is option 1 of the evaluator's questions in `Q6ZQ` and
   `wZYK`, with `suspended` added because a suspended profile must not keep operator authority.
   If you find a reason to leave `suspended` qualifying, report it as a finding and do not apply
   that part.)
2. **Anonymous.** The anonymous system actor's profile (holder in `system_actors` with
   `slug = 'anonymous'`) never qualifies. Other system actors' profiles keep qualifying, subject
   to requirement 1.
3. **Edit the baseline in place.** mod-core is pre-release and its history is collapsed into
   `0001_baseline.sql`; earlier remediation work edited the baseline in place, so do the same. Keep
   the function `LANGUAGE sql STABLE`, `SET search_path = public, pg_temp`, every relation and
   function `public.`-qualified, and the same signature and grants. Rewrite the function's comment
   to list the exclusions.
4. **Tests.** Extend the integration coverage of the function (the existing suites are in
   `api/types/schema_functions_integration_test.go`) with one case per exclusion:
   an ended operator-party profile, a suspended one, an invited one (still true), a disabled
   operator-owned service account, a disabled system actor, the anonymous system actor, and the
   unchanged positive cases (active operator-party profile, active system actor, active
   operator-owned service account, and system actors only when no operator party is set). Each new
   negative case must fail before the change and pass after.
5. **Downstream consumers and docs.**
   - Consumers (read-only): mod-authz `model/migrations/0504_authz_target_group_members.sql`
     (`authz_is_operator_actor`, whose comment says the function "counts every system actor's
     profile") and `0505_grants.sql`; mod-users `api/internal/authz/authz.go`,
     `api/internal/service/bootstrap_service.go` (`IsOperatorAdmin`) and
     `api/internal/handlers/operator_admin.go`; all in the sibling plan worktrees under
     `/Users/zane/playground/moduleforge/<module>/worktrees/plan/identity-model-impl`. Confirm the
     change makes none of them misbehave (for example, a mod-authz grant trigger that re-checks
     operator status on UPDATE of an existing grant for a now-ended profile). Do not edit them.
     File each comment that becomes stale, and each behaviour you judge risky, as a finding
     (requirement 7).
   - Update mod-core's descriptions of the function: `AGENTS.md` (the `model/migrations/` row),
     `model/README.md` and `docs/architecture/type-entities.md` where they describe it, and any
     other `docs/` hit for `core_is_operator_profile`.
   - The change is SQL-only; no Go API changes. It must not break any downstream build.
6. **Working rules.**
   - Work only in your task worktree. Never run `scripts/link-siblings.sh` (in any repository) and
     never run a bare `make preflight` at a repository root in a plan or task worktree: both repoint
     shared sibling links. The sub-project `make build` targets' own tool checks are fine.
   - Run integration tests and `cd model && make lint` only against throwaway Postgres containers
     (the `AGENTS.md` recipe, "Integration tests (throwaway Postgres)"; `make lint` starts its own
     ephemeral container). Never use `make dev.start` or the shared `users-module-postgres`
     container. Remove your container even when tests fail.
7. **Findings.** File any out-of-scope issue (including sibling-owned ones, naming the sibling
   repository and file in the text) with `followups_add`, `plan_slug: identity-model-impl`,
   `phase_slug: identity-engine-proof-remediation`, and a `type:` tag. Never edit any
   `followups.yaml` and never remove a followup. In the report, list `Q6ZQ`, `wZYK` and `O75M` as
   resolved by this task so the manager can close them.

## Validation

1. The new negative integration cases fail before the change and pass after it; the positive cases
   pass both before and after.
2. From the task worktree root: `make build` and `make test` pass; `cd api && make lint` passes;
   `cd model && make verify` and `cd model && make lint` pass.
3. The full integration suite passes against a throwaway Postgres (the `AGENTS.md` recipe), and no
   container of yours is left running.
4. `rg -n "core_is_operator_profile" AGENTS.md model/README.md docs/` shows descriptions that name
   the status, disabled-holder and anonymous exclusions.
5. `git diff --stat` (excluding `plan/`) touches only `model/migrations/0001_baseline.sql`,
   integration test files under `api/`, `AGENTS.md`, `model/README.md` and `docs/`.
6. The report has a consumer table (sibling, file, effect of the change, finding id if one was
   filed). No sibling repository has uncommitted changes from this task.

## References

- `Q6ZQ`, `wZYK`, `O75M`: mod-core project followups (finding text and the evaluator's options).
- `model/migrations/0001_baseline.sql`: `core_is_operator_profile`, `profiles.status`,
  `principals.disabled_at`, `system_actors`.
- [The mod-core API surface](../notes/mod-core-api-surface.md): the function's row in the SQL
  functions table, and decision D23 in
  [decisions and resolutions](../notes/decisions-and-resolutions.md) (liveness runs in the host's
  authentication middleware; this change is defence in depth, not a replacement).

## Status

Outcome: succeeded (2026-10-30). Resolves `Q6ZQ`, `wZYK`, `O75M`.

- `core_is_operator_profile` (`model/migrations/0001_baseline.sql`, edited in place) now requires profile status `invited` or `active`, no disabled holder principal, and a holder that is not the `anonymous` system actor. Signature, `LANGUAGE sql STABLE`, `search_path` and grants unchanged.
- Tests in `api/types/schema_functions_integration_test.go`: the negative cases failed before the change and pass after; positive cases passed both ways. Full integration suite passed against a throwaway Postgres (removed afterwards).
- Docs updated: `AGENTS.md`, `model/README.md`, `docs/architecture/type-entities.md`.
- Findings filed: `nlxr` (stale mod-authz comments), `U1kB` (mod-authz group-member trigger re-checks held grants).
