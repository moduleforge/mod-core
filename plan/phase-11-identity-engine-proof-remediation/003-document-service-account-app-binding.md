# Document Service Account App Binding

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

This task resolves mod-core project followups `GPMQ` and `4s1w` (in mod-core's
`plan/followups.yaml`). Service-account creation (`ServiceAccountService.Create` and
`CreateServiceAccountInTx`, `api/service/service_account.go`, `prepareCreate`) binds
`service_accounts.app_id` to any live app named by `app_uuid` after only the type-in-owner create
authorization: there is no authorization against the app itself (`GPMQ`), and the
`service_accounts.app_not_found` 422 lets a caller who may create service accounts learn whether an
app UUID names a live app (`4s1w`).

**The user's decision was "accept".** This task therefore **documents the accepted behaviour and
makes no behavioural code change.** The cheap safe fix the findings name (option 2: stop
distinguishing a missing app from an archived one) is already in place: `prepareCreate` returns the
same `service_accounts.app_not_found` error for an unknown and an archived app, and only after the
create authorization has passed. Confirm that in the code; if it no longer holds, halt and report
rather than changing behaviour.

Suggested role: developer-go (Go doc comments and the OpenAPI description; no logic change). Runs
after task 002.

## Requirements

1. **State the accepted contract** in each place that describes the binding:
   - the doc comments of `CreateServiceAccountInput.AppUUID`, `CreateServiceAccountInTx` and
     `prepareCreate` (`api/service/service_account.go`), and `ServiceAccountService.Create` if it
     describes the input;
   - the `POST /entities/service-accounts` description and its `422` response in
     `api/openapi.fragment.yaml`;
   - `AGENTS.md`'s `service/` row (the `ServiceAccountService.Create` sentence);
   - the architecture docs that describe service accounts and apps (grep `docs/` for `app_id` and
     `service account`; `docs/architecture/identity-model.md` describes apps and service accounts).
2. The stated contract, in substance:
   - `app_id` is descriptive binding metadata. Binding requires only the authority to create the
     service account within its owner; it requires no authority over the app.
   - Consumers must not treat `service_accounts.app_id` as conferring any authority, or as proof
     that the account is the app's backend.
   - An `app_uuid` naming an unknown or an archived app gives the same 422
     (`service_accounts.app_not_found`), returned only after authorization. A caller allowed to
     create service accounts can therefore learn whether an app UUID names a live app; this is
     accepted.
   Write it as current behaviour, with no reference to plans, phases, tasks or finding ids.
3. **Consumer check (read-only).** Grep the sibling plan worktrees
   (`/Users/zane/playground/moduleforge/<module>/worktrees/plan/identity-model-impl`, especially
   app-mfmanager and mod-users) for code that reads `service_accounts.app_id` or
   `ServiceAccount...AppUUID` as an authority input. File each hit as a finding (requirement 6) with
   the sibling repository, file and line. Do not edit siblings.
4. **Downstream.** No exported Go name or signature changes, so no downstream module's build
   (mod-users, mod-authz, mod-audit, mod-billing, mod-tokens, mod-workflows, mod-tasks, mod-repos,
   app-mfmanager) can break. Keep it that way: comments and descriptions only.
5. **Working rules.**
   - Work only in your task worktree. Never run `scripts/link-siblings.sh` (in any repository) and
     never run a bare `make preflight` at a repository root in a plan or task worktree: both repoint
     shared sibling links.
   - Run integration tests only against a throwaway Postgres container you start and remove
     yourself (the `AGENTS.md` recipe, "Integration tests (throwaway Postgres)"). Never use
     `make dev.start` or the shared `users-module-postgres` container.
6. **Findings.** File any out-of-scope issue with `followups_add`, `plan_slug: identity-model-impl`,
   `phase_slug: identity-engine-proof-remediation`, and a `type:` tag. Never edit any
   `followups.yaml` and never remove a followup. In the report, list `GPMQ` and `4s1w` as resolved
   by this task (accepted and documented) so the manager can close them.

## Validation

1. `git diff` (excluding `plan/`) changes only comments in `api/service/service_account.go`,
   descriptions in `api/openapi.fragment.yaml`, `AGENTS.md`, and `docs/`. No Go statement changes:
   `git diff -U0 -- '*.go'` shows only `//` comment lines.
2. The report cites the `prepareCreate` lines showing one error for unknown and archived apps after
   authorization.
3. From the task worktree root: `make build` and `make test` pass; `cd api && make lint` passes.
   The existing service-account integration tests (`api/internal/principalit`, `api/service`) pass
   against a throwaway Postgres, and no container of yours is left running.
4. Any OpenAPI lint or test the repository runs on `api/openapi.fragment.yaml` passes.
5. The report lists the consumer check results (requirement 3). No sibling repository has
   uncommitted changes from this task.

## References

- `GPMQ`, `4s1w`: mod-core project followups (finding text and the evaluator's options; the user
  chose to accept).
- `api/service/service_account.go`: `CreateServiceAccountInput`, `CreateServiceAccountInTx`,
  `prepareCreate`.
- `api/openapi.fragment.yaml`: `POST /entities/service-accounts`.

## Status

Succeeded, 2026-10-30. Comments, OpenAPI descriptions and docs only (`api/service/service_account.go`, `api/openapi.fragment.yaml`, `AGENTS.md`, `docs/architecture/identity-model.md`). `make build`, `make test`, `cd api && make lint` and the principalit and service integration tests (throwaway Postgres, removed) pass. Consumer check: no sibling reads `service_accounts.app_id` as an authority input.
