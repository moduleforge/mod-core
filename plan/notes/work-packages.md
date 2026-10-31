# Work Packages

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Input for the phase-decomposition agents: the concrete files, tests and suggested task boundaries
the planning investigation found for each mod-core phase. It is a recommendation, not a task list;
decomposition agents may split or merge packages, but must keep every file and test named here
covered. Contracts are in [the API surface note](./mod-core-api-surface.md); decisions in
[decisions and resolutions](./decisions-and-resolutions.md).

Paths are relative to the mod-core repository root. Integration tests use the throwaway-Postgres
recipe in `AGENTS.md` ("Integration tests (throwaway Postgres)"). Every phase must end with
`make build`, `make test`, `cd api && make lint`, `cd model && make verify`, and the integration
suites green; inside a phase, a task may leave `api/` uncompilable only when its task document
says so and names the task in the same phase that restores it.

## Phase `auth-context-and-authz-contract`

Go-only; no schema change. Ends green.

1. **Record the resolved decisions in the ADR** (docs only; parallel with 2 and 3).
   `docs/architecture/identity-model.md`: rewrite "Points to settle at implementation" as resolved
   decisions (a) to (d); remove `party_authn_policies.invite_only` from the data-model sketch and
   from the "Machine principals, system actors, guests and apps" bullet; rewrite the session-cookie
   sentences in "Sessions, tokens and the active profile" for resolution (c); align the sentences
   the other participants' binding decisions contradict (decisions D21 to D26: person record owned
   by the user, owner-wide personal-party grant committed first, liveness in the authentication
   middleware, `login_handoff`, 14 re-keyed foreign keys, pseudonymous relay subject). The status
   line stays "design only; not yet implemented". Suggested tier: `sonnet-med`.
2. **`opctx` AuthContext** (`api/opctx/opctx.go`, `opctx_test.go`) and every mod-core call site of
   the removed accessors (`api/service/*.go`, `api/httpapi/*.go`, `api/entity/*.go`,
   `api/internal/authztest/authztest.go`, and their tests): mechanical move to `opctx.ProfileID` /
   `WithAuthContext`; `AGENTS.md` `opctx/` row. Suggested tier: `sonnet-med`.
3. **`authz` contract** (`api/authz/authz.go`, `middleware.go`, `authz_test.go`,
   `middleware_test.go`, `api/httpapi/require_auth_mount_test.go`): `OwnerScopedTypeAuthorizer`,
   the fail-closed `AuthorizeTypeIn` helper, the Authorize documentation of the four arms,
   anonymous-aware `RequireAuthenticated`, removal of sudo wording; `AGENTS.md` `authz/` row.
   Depends on 2. Suggested tier: `sonnet-high`.
4. **`apiresp` action-required error** (followup `Uure`, decision D29; registered as task 004 and
   ordered before the authz-contract task): new `api/apiresp/action_error.go` and
   `action_error_test.go` (`ActionRequired`, `*ActionRequiredError` with `Unwrap` to the
   status-bound sentinel); `WriteError` in `writer.go` renders it through `WriteActionRequired`
   before the sentinel mapping; doc comments in `action.go` and `errors.go`; `AGENTS.md`
   `apiresp/` row. Independent of 1 to 3; merges before the authz-contract task closes the phase.
   Suggested tier: `sonnet-med`.

## Phase `identity-schema-and-entity-services`

The schema rewrite and every mod-core consumer of the generated `coredb` API, so the phase ends
green. Package order: 1, then 2, then 3 to 6 (parallel-eligible after 2 except where noted), then
7 and 8.

1. **Baseline schema rewrite** (`model/migrations/0001_baseline.sql`): type seeds; `organizations`;
   `principals`; rewritten `service_accounts`; `system_actors`; `profiles` and its triggers;
   `entities.created_by_profile_id` and its immutability trigger; owner-domain and retargeted
   self-default triggers (delete MF002); `platform_settings`; `profile_policy_confirmations`;
   `apps.invite_only`; SQL functions; access-function stubs; header and search-path rule comments
   (the "deliberately excluded" list changes). The riskiest package: trigger firing order,
   self-reference in the owner check, deferred constraints and the SECURITY DEFINER rules.
   Validates with `cd model && make verify && make lint` only. Suggested tier: `opus-high`.
2. **Queries, generated code and SQLSTATE helpers**: `model/queries/*.sql` (new `principals.sql`,
   `profiles.sql`, `system_actors.sql`, `platform_settings.sql`, `profile_policy_confirmations.sql`;
   `corporations.sql` becomes `organizations.sql`; `entities.sql`, `service_accounts.sql`,
   `apps.sql` change), `make gen`; `api/types/owner.go` and `owner_test.go` (MF003, MF004, MF005
   helpers; MF002 helpers deleted); `AGENTS.md` `types/` and `model/` rows and the MF002 convention
   bullet. Leaves `api/service` and `api/httpapi` uncompilable until 3 to 5 land (state this in the
   task). Suggested tier: `sonnet-med`.
3. **Entity types and service core** (`api/entity/entity.go`; `api/service/profile.go` renamed to an
   entity-view file; `entity.go` (remove `GetSelf`); `entity_owner.go` becomes the ownership-aware
   `CreateEntity` helper; `service.go`; `errors.go`; `display_builtins.go`; `rotating_cipher.go`;
   their tests; `api/service/mock_test.go`, `api/httpapi/mock_test.go`, `response.go`,
   `entities.go`). Suggested tier: `sonnet-high`.
4. **Organization service and HTTP** (`api/service/corporation.go` and its tests become
   organization files; `api/httpapi/corporations.go` becomes `organizations.go`; `taxid_test.go`;
   `api/service/tax_id_test.go`; `api/openapi.fragment.yaml` organization schemas). Depends on 3.
   Suggested tier: `sonnet-med`.
5. **Service accounts, natural persons, system actors, apps** (`service_account.go` with
   `CreateServiceAccountInTx`, `natural_person.go`, a new system-actor helper,
   `api/httpapi/service_accounts.go`, `natural_persons.go`, `apps.go` `invite_only`, handler,
   decode and order tests, OpenAPI). Depends on 3. Suggested tier: `sonnet-high`.
6. **Manifest and GUI** (`moduleforge.module.yaml` service names and comments;
   `gui/src/CorporationForm*` becomes `OrganizationForm*`; `ProfileEditor*` becomes
   `AccountEditor*`; `gui/src/index.ts`; `gui/src/lib/api-client.ts` per-tab default and
   `credentials: 'omit'` with tests; `gui/README.md`). Independent of 3 to 5 except for field names.
   Suggested tier: `sonnet-med`.
7. **Schema invariant integration tests** (the DB half of the ADR's invariant split): owner domain
   (accepted: NULL, user, organization, natural person, self-owned legal entity, self-owned user;
   rejected: profile, service account, system actor, app, type entity, actor-group-like stand-in,
   and a service account owned by NULL or by itself); owner and created-by immutability; profile
   uniqueness; party-profile holder must be a user; personal-profile status; status transitions;
   profile owner equals ownership subject; the deferred one-personal-profile check for service
   accounts and system actors; `core_ensure_system_actor` idempotency and concurrent callers;
   `core_claim_operator_party` single winner under concurrency; `is_profile`,
   `profile_ownership_subject`, `profile_own_subject`, `core_is_operator_profile`; set-once
   `platform_settings`; organization `legal_form` CHECK. Rewrites `model/db/entities_owner_test.go`,
   `model/db/entities_write_functions_test.go`, `api/types/natural_person_owner_integration_test.go`
   (becomes an owner-domain test), and extends `api/types/invoker_shadow_integration_test.go` and
   `api/types/type_entities_integration_test.go` for the new functions and seeds. Depends on 2.
   Suggested tier: `sonnet-high`.
8. **Service-layer invariant tests** (the service half that lives in mod-core): ownership-subject
   defaulting for personal, party, service-account and system-actor profiles; an explicit owner
   requires `AuthorizeTypeIn` on that owner; a service-account creator must be a user-held profile;
   a service account gets its personal profile atomically; natural persons are owned by the
   creator's subject; MF003/MF004 map to `ErrInvalidInput` without leaking SQL text; organization
   create and update validation. Integration tests under `api/service` and `api/httpapi`. Depends on
   3 to 5. Suggested tier: `sonnet-high`.

`AGENTS.md`, `README.md` and `model/README.md` rows are updated by the package that changes the
described code (decision D16).

## Phase `access-function-generator`

Needs `profile_own_subject` from the previous phase. Ends green.

1. **Generator arms** (`api/authz/setup/grant_table.go`, `qualify.go` canonical lists, `setup.go`
   docs; `api/internal/authztest/authztest.go` stand-in authorizers and stand-in grant tables gain
   `scope`, `target_type_id`, `include_subtypes` and an `authz_operations` stand-in with
   `ownership_confers`): owned-scope arm with exact and `include_subtypes` matching; scope filter on
   the wildcard and entity arms; per-operation own arm restricted to users' personal profiles.
   Suggested tier: `opus-med`.
2. **Generator and parity tests** (`grant_table_integration_test.go`,
   `grant_table_symmetry_integration_test.go`, `qualify_test.go`, `qualify_integration_test.go`,
   `setup_test.go`, `api/service/type_level_authz_integration_test.go`,
   `api/httpapi/apps_type_level_authz_integration_test.go`): owned-scope exact versus subtype
   matching; an owned-scope grant never confers authority over the owner's own record; the own arm
   never yields `impersonate` and never applies to party profiles, service accounts or system
   actors; parity between generated list functions and the stand-in single-row authorizer
   (including `AuthorizeTypeIn`). Depends on 1. Suggested tier: `sonnet-high`. May be merged into
   1 if the decomposition agent prefers one task.

## Phase `doc-updates`

1. **Update architecture docs** (the procedure's `update-architecture-docs` task, role
   `architect-data`): `docs/architecture/entity-ownership.md` rewritten for the owner domain,
   ownership subject and created-by, ending "service_account ownership is under separate review";
   `type-entities.md` (ownership default, function lists); `type-level-authorization.md` (owned
   scope, `AuthorizeTypeIn`, the own arm, `include_subtypes`, removal of `assume`/sudo wording);
   `display-name-http.md` (renderer list); the ADR's authorization-engine wording for decision D5.
   Suggested tier: `sonnet-high`.
2. **Repository docs review**: `AGENTS.md` (every row and convention touched, including the MF002
   bullet replaced by the owner-domain convention), `README.md` (entity list, wire changes),
   `model/README.md`, `gui/README.md`, `next-steps.md`, `api/openapi.fragment.yaml` descriptions,
   plus the cross-module SQLSTATE allocation convention in `AGENTS.md` (decision D27); the
   `docs/mf-standards` submodule stays untouched (decision D28). Suggested tier: `sonnet-low`.

## Phase `identity-final-coordination`

Runs only after every other participant has completed its last phase.

1. **mod-core drift scan slice**: scan mod-core's README, AGENTS.md, `docs/`,
   `api/openapi.fragment.yaml`, GUI docs and code comments for `user_accounts`, `account_holder`,
   `corporation`, `MF002`, service-account ownership "under review", `app_service_identity` login,
   stateless JWT, `assume`, `sudo`; fix what is clear; file followups for the rest. Suggested tier:
   `sonnet-low`.
2. **Cross-project coordinating scan**: confirm each of the other nine participants completed its
   own drift-scan slice; run the same term scan across all ten repositories' docs to catch drift
   that sits between projects (a module doc describing another module's old contract); file
   followups against the owning project for anything not fixed; set the ADR status line to
   implemented and remove its pointer to superseded docs; confirm every row of
   [the migration note mapping](./migration-note-mapping.md) was delivered. Suggested tier:
   `sonnet-med`.
3. **Close followups `ygkL`, `rHzV` and `Uure`**: verify the resolving work merged (mod-core owner-domain
   trigger, generator own arm and `apiresp` action-required error; mod-authz `ownership_confers` and
   its step-up error built on the shared type; mod-users single-row own arm), then
   `followups_remove` each with `resolved_by` naming the mod-core resolving task document (branch
   only as a fallback), `plan_slug` and a `reason`, then
   `followups_reconcile`; an item left `pending-merge` is confirmed at plan close-out. If the
   executing agent may not mutate `plan/followups.yaml` under the Follow-up resolution protocol, it
   returns the exact calls for the manager instead. Depends on 1 and 2. Suggested tier: `haiku-med`.
