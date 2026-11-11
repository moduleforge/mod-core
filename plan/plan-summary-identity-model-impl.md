# Plan Summary: identity-model-impl

## What was planned and why

This is mod-core's share of the federated plan `identity-model-impl`, which implements the accepted
identity ADR (`docs/architecture/identity-model.md`) across ten projects. mod-core is the lead
project and the dependency root: it owns the entity type tree, the ownership rules, the operation
context and the authorization contract the other nine participants build on (mod-users, mod-authz,
mod-audit, mod-tokens, mod-billing, mod-workflows, mod-tasks, mod-repos, app-mfmanager).

### What must change in mod-core

1. **Entity type tree and baseline schema** (`model/migrations/0001_baseline.sql`, edited in
   place, no new migration files): abstract `principal` with `user` (type only), `service_account`
   and `system_actor` (moved into mod-core, with `core_ensure_system_actor`); the `profile` type and
   table, the only authority subject; `organization` with a `legal_form` CHECK replacing
   `corporation`; natural persons as ordinary parties that are no longer self-owned;
   `entities.created_by_profile_id`; the generalized owner-domain trigger replacing MF002 and
   subsuming the planned service-account rule and mod-users' `entities_no_system_actor_owner`;
   `platform_settings` with a race-free operator-party claim; `profile_policy_confirmations`;
   `apps.invite_only`.
2. **Core Go API**: `opctx.AuthContext` replacing the actor and sudo accessors;
   `authz.AuthorizeTypeIn`; SQLSTATE helpers in `api/types`; entity types; an ownership-aware
   `service.CreateEntity`; organization, natural-person, service-account and system-actor services;
   HTTP routes, OpenAPI, module manifest and GUI; and a shared `apiresp` action-required error
   (`apiresp.ActionRequired`) that `WriteError` renders as the action envelope, so step-up
   refusals reach clients as actions from any module (followup `Uure`, folded in at the owner's
   review).
3. **Access-function generator**: owned-scope grants with `include_subtypes`, and the
   per-operation own arm restricted to users' personal profiles (mod-core's share of followup
   `rHzV`).
4. **Documentation**: `entity-ownership.md`, `AGENTS.md`, the other architecture and repository
   docs, and the ADR's "Points to settle" section rewritten to the resolved decisions (with
   party-level `invite_only` removed).
5. **Closure**: mod-core's slice of the documentation drift scan, a cross-project coordinating
   scan, and the removal of followups `ygkL`, `rHzV` and `Uure` with `resolved_by` after merge.

### What must not change

- The type-entity model, the sentinel `type` root, the `types` append-only rules, the managed-mode
  `public` precondition and the search-path pinning rule (extended to the new functions, not
  relaxed).
- The `accessible_<slug>_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])` signature.
- The HTTP error order (401, 400, 403, 404/409), masked lookups, and "internal ids never leave the
  process".
- Field encryption and key rotation behavior.

### Hard constraints

- No production release: edit the baseline directly; no incremental migrations, no backward
  compatibility, no data migration. Refactor size is not a constraint.
- Every mod-core phase ends with `make build`, `make test`, `cd api && make lint`,
  `cd model && make verify`, and the integration suites green.
- `created_by_profile_id` is never an authority input; `owner_id` stays immutable.

### Success criteria

- Every DB invariant the ADR assigns to mod-core holds whatever the writer, proven by integration
  tests; every mod-core service-layer rule is proven by service tests.
- The contract in [the mod-core API surface](./notes/mod-core-api-surface.md) is implemented with
  the names it fixes, so the other participants' plans hold.
- mod-core's docs describe the new model; the ADR's open points read as decisions.
- Every row of [the migration note mapping](./notes/migration-note-mapping.md) is delivered by its
  owning project, and `ygkL`, `rHzV` and `Uure` are closed.

### Planning notes

- [The mod-core API surface](./notes/mod-core-api-surface.md): the binding contract for later
  participants (tables, triggers, functions, SQLSTATE codes, queries, Go packages, HTTP, GUI).
- [Decisions and resolutions](./notes/decisions-and-resolutions.md): the adopted resolutions of the
  ADR's points to settle, decisions D1 to D20 with reasons, decisions D21 to D28 adopted from the
  other participants' planning passes, decision D29 from the owner's review, components confirmed to belong to other projects, and
  coordination risks.
- [Migration note mapping](./notes/migration-note-mapping.md): each ADR impact note mapped to its
  owner and mod-core phase.
- [Work packages](./notes/work-packages.md): files, tests, suggested task boundaries and tiers for
  the phase-decomposition agents.
- [Execution order](./notes/execution-order.md): the one master cross-project execution order for
  all ten plans, with every hard merge deadline, the parallel-eligible groups, the sibling-link
  repointing requirement, and the contradictions found between the plans with their proposed
  resolutions.

| # | Phase | Summary | Depends on |
|---|---|---|---|
| 1 | [Auth Context and Authorization Contract](./phases/auth-context-and-authz-contract.md) | `opctx.AuthContext`, `authz.AuthorizeTypeIn`, anonymous-aware 401 gate; the shared `apiresp` action-required error; the ADR's points to settle rewritten as decisions. Go-only. | none |
| 2 | [Identity Schema and Entity Services](./phases/identity-schema-and-entity-services.md) | Baseline schema rewrite, queries, SQLSTATE helpers, entity types, services, HTTP, OpenAPI, manifest, GUI, and the DB- and service-level invariant tests. | 1 |
| 3 | [Access Function Generator](./phases/access-function-generator.md) | Owned-scope and per-operation own arms in the generated list functions, with parity tests against stand-in grant tables. | 1, 2 |
| 4 | [Documentation Updates](./phases/doc-updates.md) | Architecture docs (`entity-ownership.md` and others) and repository docs brought current. | 1 to 3 |
| 5 | [Identity Final Coordination](./phases/identity-final-coordination.md) | mod-core drift-scan slice, cross-project coordinating scan, ADR marked implemented, `ygkL`, `rHzV` and `Uure` closed. | 4, and every other participant's final phase |
| 11 | [mod-core remediation: identity engine proof](./phases/identity-engine-proof-remediation.md) | Fixes for the mod-core gaps mod-users' identity-engine proof found: impersonation session invariant, operator-profile availability, service-account app binding docs, doc wording, a module-supplied row filter for the generated access functions, an explicit system-actor marker and contract text, a profile row-lock query, a trusted organization `CreateInTx` and a policy-confirmation index. | 1 to 4, mod-users' phase 8 findings |

Phases 6 to 10 are finding-evaluation remediation rounds added at gates.

Within phase 1, the ADR task (001) is parallel with the code tasks. The `apiresp` action-required
error task (004) is independent of the others and is ordered before the phase-closing authz-contract
task (003), which depends on tasks 002 and 004. Within phase 2, the schema task comes
first and the queries task second; the service, organization, service-account and GUI work can then
run in parallel; the invariant test suites close the phase. Phase 3 is sequential. Phase 4's two
tasks are parallel. Phase 5's scans precede the followup closure. The
[work packages](./notes/work-packages.md) note gives the suggested task boundaries.

Phase 11 runs **before** phase 5's pending tasks 002 and 003, which must stay last (after every
participant finishes). Phase 11 is an ordinary phase numbered above 5, so the default selection
(lowest-numbered phase with a pending task) would pick phase 5 first: run phase 11 by naming it
explicitly. Phase 11's seven tasks are sequential, in task order: tasks 001 and 006 share
`api/opctx/opctx.go` and `api/authz/authz.go`, task 006 builds on task 005's hook, and tasks 002 and
007 both edit `model/migrations/0001_baseline.sql`.

## What shipped

### Phase 01 — Auth Context and Authorization Contract

1. **Record ADR Resolved Decisions** (`001-record-adr-resolved-decisions.md`, tier `sonnet-med`) — Rewrote the ADR's open points as resolved decisions (a) to (d) and aligned the cookie, invite_only, liveness, challenge-kind, foreign-key and relay-subject wording to D21 to D26. Documentation-only, one ADR file.
   Commit `a183626`, merged at `f82ada9a3957a966d276761f91e888e7b4620fa2`.

2. **Opctx Auth Context** (`002-opctx-auth-context.md`, tier `sonnet-med`) — Replaced the opctx actor and sudo accessors with AuthContext, Auth, ProfileID and WithSystemActor, per section 7.1 of the API surface. Migrated all mod-core call sites, ordertest identities and tests. Rewrote the AGENTS.md opctx/ row. Build, test, lint and the full integration suite pass.
   Commit `f6fd20f`, merged at `ff15bee3b283d18b13d84ebb3d003b34ae3c354a`.

3. **Apiresp Action Required Error** (`004-apiresp-action-required-error.md`, tier `sonnet-med`) — Added ActionRequiredError and ActionRequired in api/apiresp/action_error.go. WriteError now delegates it to WriteActionRequired before classify, and Unwrap maps 409 to ErrConflict, 403 to ErrForbidden and anything else to nil. Also added the doc comments, a table-driven test file and the AGENTS.md apiresp row (including Conflict, ActionCode and WriteActionRequired).
   Commit `3484994`, merged at `8eda17ea93a8fffdd63667c49b0159dbff7bcf7f`.

4. **Authz Contract** (`003-authz-contract.md`, tier `sonnet-high`) — Added AuthorizeTypeIn and OwnerScopedTypeAuthorizer with a typed-nil-safe fail-closed helper, documented the Authorize arms and assurance contract, made RequireAuthenticated and RequireAuth reject the anonymous actor, swept the sudo wording, rewrote the AGENTS.md rows, and added ordertest.AnonymousActor. All gates and integration suites are green.
   Commit `6487fe2`, merged at `da3d805dd02ac48bf1f4c088fc0c731108402925`.

### Phase 02 — Identity Schema and Entity Services

1. **Rewrite Baseline Schema** (`001-rewrite-baseline-schema.md`, tier `opus-high`) — Rewrote 0001_baseline.sql in place to the identity model: type tree, tables, MF003/MF004/MF005 guards, new SQL functions, access stubs, anonymous seed. Owner-domain trigger renamed entities_owner_within_domain (flagged). App seed moved below ALTER TABLE entities. Migration applies; smoke checks pass; findings CTiR (security) and QC3E (bug) filed by agent.
   Commit `ddb4d6a`, merged at `5b3e5c9`.

2. **Regenerate Queries and SQLSTATE Helpers** (`002-regenerate-queries-and-sqlstate-helpers.md`, tier `sonnet-med`) — Regenerated model/queries and model/db for the identity model: principals, system_actors, profiles, platform_settings, profile_policy_confirmations, organizations added; corporations removed; entities three-arg CreateEntity; service_accounts keyed by entity_id. SQLSTATE helpers MF003/MF004/MF005 added and MF002 helpers removed. Stub Queriers updated. Validation passes except a grep that remains only in task 003/007 owned test files.
   Commit `854c24f`, merged at `1f1a1fd`.

3. **Entity Types and Service Core** (`003-entity-types-and-service-core.md`, tier `sonnet-high`) — Added api/entity types, service.EntityView, service.CreateEntity helper family, organization renames and TODO markers for organization-service-and-http and principal-services-and-apps. Whole api module compiles; unit tests pass; integration suites compile but were not run. Expected behavioral failures in integration tests are owned by tasks 004, 005, 008 and 007.
   Commit `b6a1697`, merged at `0228014`.

4. **Organization Service and HTTP** (`004-organization-service-and-http.md`, tier `sonnet-med`) — Organization rename completed across service, HTTP and OpenAPI with legal_form required on create, registration_number, tax_id (TIN), owner-aware creation. Unit validation green; integration cases blocked by shared authztest fixture owned by task 008.
   Commit `3d46c49`, merged at `6400ef8`.

5. **Principal Services and Apps** (`005-principal-services-and-apps.md`, tier `sonnet-high`) — Service-account and natural-person creation ownership-aware; CreateServiceAccountInTx, SystemActorProfileID, apps.invite_only wired through service and HTTP with OpenAPI and docs. Unit tests and new principalit integration suite pass; pre-existing integration suites in service, httpapi, types and authz/setup still fail on the schema rewrite.
   Commit `dfb5e21`, merged at `2c3238e`.

6. **Manifest and GUI** (`006-manifest-and-gui.md`, tier `sonnet-med`) — Renamed the GUI components (OrganizationForm, AccountEditor) with the new fields, moved api-client token storage to per-tab sessionStorage with credentials omit, and updated the gui README. Routine work following established patterns; gui validation green.
   Commit `bd78723`, merged at `c06877f`.

7. **Schema Invariant Integration Tests** (`007-schema-invariant-integration-tests.md`, tier `sonnet-high`) — Added integration coverage for owner domain, immutability, profiles, deferred machine-profile check, ensure/claim functions, platform settings, organization legal_form and file-level test rewrites; all pass against throwaway Postgres; 20 mutation breaks each caught.
   Commit `3d6e6c3`, merged at `a20b956`.

8. **Adapt Authorization Tests to New Schema** (`008-adapt-authorization-tests-to-new-schema.md`, tier `sonnet-med`) — Adapted authorization generator and type-level tests to the new schema; natural persons self-owned, service accounts seeded with owner and personal profile, user-held profiles as Create-path actors, corporation fixtures renamed. Full integration suite green with no skips.
   Commit `f94a653`, merged at `617c0bf`.

9. **Service-Layer Invariant Tests** (`009-service-layer-invariant-tests.md`, tier `sonnet-high`) — Added identity invariant integration tests in api/service and api/httpapi covering ownership defaulting, explicit owner authorization, service-account creator rules and atomicity, natural-person ownership, error mapping and organization validation. Full integration suite passes; no service defects found.
   Commit `e8f17f9`, merged at `35dd538`.

### Phase 03 — Access Function Generator

1. **Extend Authz Stand-Ins** (`001-extend-authz-stand-ins.md`, tier `sonnet-high`) — Extended authztest stand-ins: grant scope/target_type_id/include_subtypes, authz_operations table with impersonate, four Authorize arms, AuthorizeTypeIn, seed helpers; callers updated; integration tests added.
   Commit `c233377`, merged at `1cdb481f586fa17299574dca0da7a32f4fe5482e`.

2. **Generator Scope-Aware Arms** (`002-generator-scope-aware-arms.md`, tier `opus-med`) — GrantTableGenerator now emits four scope-aware arms (wildcard and entity-grant limited to scope entity, owned-scope with exact-type and include_subtypes, own arm via profile_own_subject plus ownership_confers); canonical lists updated with authz_operations and profile_own_subject; integration fixtures aligned to authztest.SetupSchema.
   Commit `feb6002`, merged at `754403561a6db8baab2be89fed689a1e1ffd5183`.

3. **Owned-Scope and Own-Arm Tests** (`003-owned-scope-and-own-arm-tests.md`, tier `sonnet-high`) — Added owned-scope exact/subtype/scope-filter tests, own-arm personal-profile tests, impersonate-never-conferred test, list vs EntitySemantic.Authorize parity and AuthorizeTypeIn creation parity; fixed the EntitySemantic.Authorize stand-in to model the type-entity arm. All gates and full integration suite green.
   Commit `2edbca8`, merged at `18b40bc0fc0854333d1ffb4d35c32b646706660d`.

### Phase 04 — Documentation Updates

1. **Update Architecture Docs** (`001-update-architecture-docs.md`, tier `sonnet-high`) — Architecture docs updated: entity-ownership, type-entities, type-level-authorization, display-name-http, ADR D5 wording. observer-registration unchanged. Validation greps and link checks passed; ADR data-model sketch divergences deferred to final coordination phase.
   Commit `67305b8`, merged at `112ef044909b98cf894447d33ebcb40b550a8021`.

2. **Review Repository Docs** (`002-review-repository-docs.md`, tier `sonnet-low`) — Repository docs reviewed: AGENTS.md (owner-domain, SQLSTATE allocation, authz/setup and gui rows), README.md entity list, next-steps.md OrganizationForm rename, api/openapi.fragment.yaml sudo wording removed. model/README.md and gui/README.md unchanged.
   Commit `9572791`, merged at `d6f49758b55aee745e60c88fdce17b8c219ec4e3`.

### Phase 05 — Identity Final Coordination

1. **Mod-Core Documentation Drift Scan** (`001-mod-core-drift-scan.md`, tier `sonnet-low`) — _No digest recorded for **Mod-Core Documentation Drift Scan** — its outcome is in `plan/phase-05-identity-final-coordination/001-mod-core-drift-scan.md`._
   Commit `abd1e37`, merged at `256d123bcb3a5d83f96b767dbb411ee166fbd806`.

2. **Cross-Project Coordinating Scan and ADR Status** (`002-cross-project-coordinating-scan.md`, tier `sonnet-med`) — Cross-project coordinating scan complete; all nine participants done; ADR status set to Implemented 2026-11-09; FK note reconciled (mod-tokens six re-keyed plus one new device_credentials key; mod-billing eight folded into 0900_schema.sql); lock-reason note checked (no ADR enumeration); app-mfmanager claims not contradicted; O75M fix verified. Proposed cross-project followups (not filed): app-mfmanager stale protected roots; mod-core docs/mf-standards pin bump after UFNq and HIaZ.
   Commit `5fb26cceb2620c5442280c5e50572abb6eedb30c`, merged at `efee37c2d2a3e6860863c614af279489799e090a`.

3. **Close Superseded Followups ygkL and rHzV** (`003-close-superseded-followups.md`, tier `haiku-med`) — Verified resolution of ygkL (ddb4d6a), rHzV (feb6002), Uure (3484994) as ancestors of mod-core main ccd4359; O75M fix e3271710 verified, no removal requested. Manager removal proposals (not executed by the agent): followups_remove ygkL, rHzV, Uure with resolved_by per task doc, then followups_reconcile; O75M removal deferred to manager. Requirement-5 dispositions for the manager: ldm9 and h416 proposed removal (ldm9 identity to be confirmed); C6w8 pending check; 3T6R, vLTf, ogPn proposed patches.
   Commit `481c3987b4154103b3a78252816211f9b834220c`, merged at `cd604c355ef9eed244dd413cb4d5907c54ebac0a`.

### Phase 06 — Remediation Round 1

1. **Fail Closed On Zero Profile And Impersonation Assurance Exemption** (`001-harden-authz-auth-context-gates.md`, tier `sonnet-med`) — Made the authentication gate fail closed on a non-positive ProfileID and documented the impersonation-assurance invariant. Added a table test and a RequireAuth zero-value 401 test.
   Commit `f7a57cb`, merged at `8455439dbd1f4d3fb9514e67c5882070e4d6ebc7`.

### Phase 07 — Remediation Round 2

1. **Give Impersonating Test Fixtures A Non-Zero SessionID** (`001-conform-impersonating-fixtures-to-session-invariant.md`, tier `sonnet-low`) — Impersonating fixtures now carry SessionID 1 (ordertest.Impersonating, TestRequireAuthImpersonating, and an opctx test literal). The Impersonating doc comment notes the opctx invariant, and the test asserts a non-zero SessionID.
   Commit `ad2a1c3`, merged at `4e9c874e6668631e3eae6b64a7922cfdddb319fe`.

### Phase 08 — Remediation Round 3

1. **Guard Machine Personal Profile Deletion And Freeze Ended Profiles** (`001-guard-profile-deletion-and-ended-freeze.md`, tier `sonnet-med`) — Added a deferred AFTER DELETE constraint trigger on profiles that re-checks the machine-principal profile invariant, and froze ended_at/end_reason once a profile is ended. Both covered by new integration tests; model lint, verify, and full integration suite (against live Postgres) pass.
   Commit `2041d892d818a643ddf4a34da4d033160781d721`, merged at `8f30f728798553493d91b03ec0bbc31447b94f72`.

2. **Purge Legacy LocalStorage Auth Token In GUI API Client** (`002-purge-legacy-localstorage-token.md`, tier `haiku-med`) — Finding g1hZ: the default api-client auth handler now removes any legacy localStorage auth_token on each default token lookup and on 401, without reading it. Two tests added; all gui tests, typecheck and build are green.
   Commit `c1438c23d7aa0c688ace5a4038e8a96187944aef`, merged at `f89b1eac26bd33895cb4af1fd98647896b152f3c`.

3. **Describe All Entity View Kinds And Fields In OpenAPI** (`003-openapi-entity-view-kinds.md`, tier `sonnet-low`) — Extended api/openapi.fragment.yaml so GET /entities/{uuid} documents the system_actor and profile kinds and every optional per-kind property that response.go emits. Lint and tests pass.
   Commit `3cca6e7474a59342f9e98d46437612f0d2818755`, merged at `274a87d002b03b9b1380e092874e94136024fa89`.

4. **Propagate Entities Owner Within Domain Trigger Name** (`004-propagate-owner-within-domain-trigger-name.md`, tier `haiku-med`) — Renamed the domain owner trigger to entities_owner_within_domain across AGENTS.md, the API surface note, and the OwnerDomainSQLState doc comment, with the ordering reason recorded. Lint passes. The stale-name grep still matches two historical task-doc lines, which were left as history.
   Commit `91c7cfb06c5fb022cbc7b4f8f1fcba6e82ad67d4`, merged at `996b06edf089b1a851b83caf4d017ac5abab2c10`.

5. **Reject TRUNCATE On Platform Settings** (`005-platform-settings-truncate-guard.md`, tier `sonnet-low`) — Added a BEFORE TRUNCATE statement trigger that reuses platform_settings_guard to raise MF005, plus a regression subtest. Lint, verify and the integration suite are green.
   Commit `58971f26c3e9c3080710f53b1b5f0de03bff3140`, merged at `b64f665ba2c7a1e6d2bec17df5aeb16af9ff3abc`.

6. **Normalize Organization Empty Fields And Tax ID Echo** (`006-organization-empty-field-normalization.md`, tier `sonnet-low`) — Update now stores NULL for blank jurisdiction and registration_number, and the organization create response reports a trimmed tax_id only when non-blank. Unit and HTTP tests cover both. Integration tests were not run because no database was available.
   Commit `8f49ca47ce3e907525a85b9122eb6d483670b58b`, merged at `b9babc6881b2d0fbae56db02e091354f4f1fa517`.

7. **Revoke Public Execute On Ensure System Actor** (`007-revoke-public-execute-on-ensure-system-actor.md`, tier `sonnet-high`) — Revoked PUBLIC EXECUTE on core_ensure_system_actor in the baseline, rewrote the comments to name the grant holders, added a privilege integration test, and updated the notes and architecture docs. All validation is green; no downstream references were found.
   Commit `44cfe33984a14dee69f514a3010e1bc200ca96bd`, merged at `0f346fc99bfb577766948b3dd6d06837fff310ac`.

### Phase 09 — Remediation Round 4

1. **Make Legacy Token Purge Best-Effort And Run Once** (`001-harden-legacy-token-purge.md`, tier `sonnet-med`) — Legacy purge is now best-effort (try/catch, null-safe) and runs at most once per page load on the default getToken path. onUnauthenticated clears sessionStorage first, then purges, then redirects, and the 401 path still purges every time. Added tests for a throwing localStorage getter, a null localStorage, and removeItem being called once.
   Commit `4cfa80b`, merged at `a4a227c`.

2. **Correct Entity View disabled_at And deprecated_at In OpenAPI** (`002-openapi-entity-view-disabled-at.md`, tier `haiku-med`) — Profile schema in api/openapi.fragment.yaml now has a type-only deprecated_at description and a new disabled_at property for service_account. Both pass the narrowed cross-check. Lint and tests pass.
   Commit `5befc2b`, merged at `eb923edd`.

3. **Normalize Organization Create Blank Fields And Harden Clear Test** (`003-organization-create-blank-normalization.md`, tier `sonnet-low`) — Create now normalizes jurisdiction and registration_number the same way Update does. The clear test has a one-organization guard, and a new create-side test covers blank and padded input. Unit tests and lint pass, and the integration suites that phase 8 skipped ran against a throwaway Postgres with no skips and passed.
   Commit `8afdc9f`, merged at `1119acc8`.

### Phase 10 — Remediation Round 5

1. **Exclude the Owner's Own Record From the Owned-Scope Arm** (`001-exclude-owner-row-from-owned-scope-arm.md`, tier `sonnet-med`) — _No digest recorded for **Exclude the Owner's Own Record From the Owned-Scope Arm** — its outcome is in `plan/phase-10-remediation-05/001-exclude-owner-row-from-owned-scope-arm.md`._
   Commit `58e5622`, merged at `5470088d72e2ca46379b6789c96b3638b658b264`.

### Phase 11 — mod-core remediation: identity engine proof

1. **Enforce The Impersonation Session Invariant** (`001-enforce-impersonation-session-invariant.md`, tier `sonnet-high`) — Upstream audit found mod-users' authenticator the only production producer. It reads impersonator and session id from the same session_liveness row, so the invariant holds by construction. Documented in opctx field comments, WithAuthContext, the Authorizer doc, AGENTS.md and the type-level-authorization doc, with no behavioural change.
   Commit `3e7d211`, merged at `72afe959ea3a2d4911182b126b0c465593d58f8e`.

2. **Harden Core Is Operator Profile** (`002-harden-core-is-operator-profile.md`, tier `sonnet-high`) — Hardened core_is_operator_profile in the baseline to exclude ended and suspended profiles, disabled holders and the anonymous system actor, with one integration case per exclusion verified to fail before and pass after. Docs updated. Two mod-authz findings filed: stale comments, and a fail-closed behaviour change in the group-member trigger.
   Commit `e327171`, merged at `5becb37846294ed82386370005faf6b0b37317e0`.

3. **Document Service Account App Binding** (`003-document-service-account-app-binding.md`, tier `sonnet-low`) — Documented the accepted app-binding contract (descriptive metadata, no authority over the app, no authority conferred, uniform post-authorization 422, accepted disclosure) in comments, OpenAPI and docs. No behavioural change, and the code already matched the accepted behaviour.
   Commit `b2b3953`, merged at `e28258504bd2b716aa15350d9f53d59fa382d05b`.

4. **Fix SQLSTATE Allocation And Invariants Table Wording** (`004-fix-sqlstate-and-invariants-doc-wording.md`, tier `haiku-med`) — Reworded the profile-owner invariant row in docs/architecture/entity-ownership.md to name the INSERT branch of profiles_check_invariants and the post-insert immutability guarantee. AGENTS.md needed no edit: the bullet already reads as allocation (commit abd1e37).
   Commit `b3152b0`, merged at `21d94a28fdbbd14bac03e1cedc60c3586152c012`.

5. **Module-Supplied Row Filter Hook For Generated Access Functions** (`005-list-side-row-filter-hook.md`, tier `opus-high`) — Added a module-agnostic list-side row-filter hook to mod-core: setup.NewRowFilterGenerator wraps any access-function generator so every row from every arm passes a module-supplied predicate (actor, entity id, owner id, session id, credential id) returning BOOLEAN, NULL treated as false. Request authentication reaches the predicate through setup.BindAuthInputs (transaction-local settings), so the accessible_<slug>_ids_for_actor signature and call sites are unchanged. Without the hook the generated text is byte-identical to before (golden test recorded before any change). Single-row stand-in gained a matching RowFilter gate; new exported test-support package paritytest.Compare drives a hooked parity test. Mutation checks confirm the tests fail without the filter. mod-users builds unchanged; mod-users must still adopt the hook.
   Commit `c674a30`, merged at `d73d16415d68a105608908631d0c5cc1dc537e85`.

6. **System Actor Marker And Authorizer Contract Text** (`006-system-actor-marker-and-authz-contract.md`, tier `sonnet-high`) — Added AuthContext.SystemActor and opctx.IsSystemActor, set only by WithSystemActor and failing closed on impersonating, anonymous or non-positive-profile contexts. Rewrote the Authorizer and OwnerScopedTypeAuthorizer contract text and updated AGENTS.md and architecture docs. Row-filter binding extended: predicate now takes a sixth argument p_system_actor BOOLEAN (NULL when unbound), since the five-argument form could not distinguish a trusted system context from a missing binding. Validation passed, including integration suite and mod-users build and vet.
   Commit `85a3df7`, merged at `b430cb61154f58138611773ecdbf68568b6621a1`.

7. **Profile Row Lock Query, Trusted Organization CreateInTx And Policy Confirmation Index** (`007-profile-lock-org-create-in-tx-policy-index.md`, tier `sonnet-med`) — Added OrganizationService.CreateInTx, a trusted non-authorizing variant sharing one in-tx helper with Create. Added the party_id index to the baseline. The row-lock query is generated into a separate dblock package, not coredb.Querier, because adding it to the interface broke mod-authz's full fake. mod-users and mod-authz build and vet cleanly against the change.
   Commit `69ccb37`, merged at `114dbb6dccd54ed813353ac7aa3963a5dd5fbd41`.

### Phase 12 — Remediation Round 6

1. **Qualify the ADR's Operator-Actor List for Wildcard and Type-Entity Grants** (`001-qualify-adr-operator-actor-list.md`, tier `sonnet-low`) — _No digest recorded for **Qualify the ADR's Operator-Actor List for Wildcard and Type-Entity Grants** — its outcome is in `plan/phase-12-remediation-06/001-qualify-adr-operator-actor-list.md`._
   Commit `50f7652`, merged at `bed0b93bed99f256b978f5bc7da461564bd87f84`.

## Key decisions

_No `## Why this shape` section is recorded in `plan/overview.md`, so this plan's cross-task rationale was never written down. Per-task outcomes are under "What shipped" above._

## Findings

- **`3RbA`** — **docs/architecture/identity-model-er.mmd and .** — dismissed — 2026-10-20 — reason: Already fixed (the feared divergence does not exist). Stamped ambiguity by default; it is a conditional documentation-drift check. docs/architecture/identity-model-er.mmd is a 17-line relationship-only diagram with no attribute lists; its only policy line is "PARTY ||--o| PARTY_AUTHN_POLICY : publishes" (line 8), and grep for invite_only finds no match in identity-model-er.mmd or identity-model-er.svg (count 0). The ADR itself carries only apps.invite_only (docs/architecture/identity-model.md lines 183, 591, 828). The diagram therefore does not show party_authn_policies.invite_only and needs no update.

- **`pzd4`** — **The ADR data-model prose does not describe lo** — dismissed — 2026-10-20 — reason: Already fixed. Stamped ambiguity by default; it is a documentation-completeness note. The ADR describes login_handoff beyond the kind name: docs/architecture/identity-model.md lines 389-390 state that the OIDC login return hands the tab a one-time code exchanged for that tab's tokens (a login_handoff challenge) and that no token is ever placed in the redirect, and the auth_challenges sketch (lines 199-200) gives the row shape shared by every kind (code_hash, expires_at, consumed_at). That is exactly what phase 1 task 001 requirement 4 (decision D24) asked for; the row-level detail beyond that is mod-users' implementation, not ADR content.

- **`S25w`** — **Requirement 7: file a followup for docs-mf-st** — promoted — ref: `S25w` — 2026-10-20

- **`AU36`** — **GetSelf documents and previously guaranteed…** — dismissed — 2026-10-20 — reason: Already planned: phase-02/003 (task 003-entity-types-and-service-core) requirement 3 says "api/service/entity.go: remove EntityService.GetSelf and its tests", and its validation greps api for GetSelf and expects no match, so the anonymous-context path the finding describes (GetSelf at api/service/entity.go lines 85-100, confirmed: it checks only the ok flag of opctx.ProfileID, which is true for an Anonymous AuthContext) is deleted outright by that task.

- **`6JT3`** — **The 401-gate table row says RequireAuth is '…** — dismissed — 2026-10-20 — reason: Already planned: phase-04/001 (task 001-update-architecture-docs) requirement 2 lists docs/architecture/type-level-authorization.md with "Remove all assume and sudo wording", and its validation greps that file for sudo and assume expecting no match. The drift is confirmed at type-level-authorization.md lines 110-113 (assume) and 189, 200 (Sudo-aware, sudo-unaware); the task's rewrite of RequireAuth and the anonymous-401 context covers it. Corrected type from bug to documentation (doc drift, no code defect).

- **`sIHe`** — **Forward links from README.md target docs/mf-…** — dismissed — 2026-10-20 — reason: Not actionable: the links are correct; only this worktree lacks the initialized submodule. .gitmodules declares docs/mf-standards, and in the main checkout (/Users/zane/playground/moduleforge/mod-core/docs/mf-standards) every target README.md links exists: architecture/http-error-precedence.md, building-applications.md (with the "First-time setup" heading at line 175) and manifest-spec.md. No edit to README.md can or should change this; the finding's own recommendation is "no edit if intentionally absent".

- **`io4z`** — **Changed in this phase. Forward links target…** — dismissed — 2026-10-20 — reason: Not actionable, for the same reason as sIHe in a different file: the AGENTS.md links point into the docs/mf-standards submodule, which is uninitialized only in this worktree; the targets (for example architecture/http-error-precedence.md and manifest-spec.md) exist in the main checkout's initialized submodule.

- **`Jmft`** — **Forward links ../mf-standards/manifest-spec.…** — dismissed — 2026-10-20 — reason: Not actionable: docs/architecture/display-name-http.md links into the docs/mf-standards submodule, which is uninitialized only in this worktree; in the main checkout the submodule is initialized and its documents are present, so the links are correct as written.

- **`q52D`** — **Forward link ../mf-standards/manifest-spec.m…** — dismissed — 2026-10-20 — reason: Not actionable: docs/architecture/observer-registration.md line 13 links to ../mf-standards/manifest-spec.md, which exists in the main checkout's initialized docs/mf-standards submodule; the target is missing only because this worktree did not initialize the submodule.

- **`tnG5`** — **Forward link ../docs/mf-standards/architectu…** — dismissed — 2026-10-20 — reason: Not actionable: model/README.md line 12 links to ../docs/mf-standards/architecture/db-considerations.md, which exists in the main checkout's initialized docs/mf-standards submodule; the link is correct and only this worktree lacks the submodule checkout.

- **`bOu5`** — **Forward links ../../docs/mf-standards/manife…** — dismissed — 2026-10-20 — reason: Not actionable: gui/tokens/STYLE-PACKAGE-CONTRACT.md lines 293, 561-562 link to docs/mf-standards/manifest-spec.md#gui and docs/mf-standards/architecture.md; both files exist in the main checkout's initialized submodule (manifest-spec.md has the "gui" heading at line 121), so the links are correct and only this worktree lacks the submodule checkout.

- **`OK6P`** — **RequireAuthenticated treats any installed Au…** — fixed — ref: `phase-06-remediation-01/001-harden-authz-auth-context-gates.md` — 2026-10-20

- **`4GCM`** — **The contract states Authorize applies the as…** — fixed — ref: `phase-06-remediation-01/001-harden-authz-auth-context-gates.md` — 2026-10-20

- **`bRvr`** — **The invariant (ImpersonatorPrincipalID != 0…** — promoted — ref: `bRvr` — 2026-10-20

- **`tajV`** — **The Impersonating test-identity helper build…** — fixed — ref: `phase-07-remediation-02/001-conform-impersonating-fixtures-to-session-invariant.md` — 2026-10-20

- **`dsCh`** — **Other projects (mod-users) still seed system_** — dismissed — 2026-10-21 — reason: Not actionable in mod-core. The overlap is transitional and expected: mod-core
  runs first by design, and removing mod-users' system_actor type seed, system_actors
  table, anonymous seed and entities_no_system_actor_owner is mod-users' own plan
  work. It is assigned in plan/notes/mod-core-api-surface.md:420 and in
  migration-note-mapping.md row 18 ("mod-users (delete its guard)"). No mod-core
  change could resolve it. Delivery is verified by
  phase-05-identity-final-coordination/002-cross-project-coordinating-scan
  (requirement 6, migration-note-mapping delivery check).

- **`Xs68`** — **Go tests hardcoding type ids will break until** — dismissed — 2026-10-21 — reason: Already fixed. Tasks 002 and 003 landed, and the 009 status records make build,
  make test and the full integration suite (go test -tags=integration ./...) green.
  A grep for literal type ids in *_test.go now finds only hand-built mock rows
  (for example api/service/entity_owner_test.go:55, api/display/registry_test.go:201),
  which do not depend on database seed ids. 007 resolves type ids by slug in the
  integration suites.

- **`0rfq`** — **Decide how the grep validation is satisfied:** — dismissed — 2026-10-21 — reason: Already fixed. api/types/natural_person_owner_integration_test.go no longer
  exists, and grep -rn "IsNaturalPersonOwnerError|CreateEntityWithOwner" api model
  --include=*.go returns nothing at HEAD f3ec33c. Task 007 rewrote
  model/db/entities_owner_test.go and model/db/entities_write_functions_test.go.

- **`Ikpd`** — **Packages api/service, api/httpapi, api/intern** — dismissed — 2026-10-21 — reason: Already fixed. Task 003's status records go build ./... and go vet with and without
  -tags integration passing. Task 009's status records make build, make test and the
  full integration suite passing, including api/service, api/httpapi and
  api/authz/setup.

- **`fZCM`** — **Integration suites (-tags integration) compil** — dismissed — 2026-10-21 — reason: Stale. The integration suites have since run green against a throwaway Postgres 16:
  007 ran ./types/... (with -count=3) and model/db/..., 008 ran ./authz/...
  ./internal/... ./service/... ./httpapi/..., and 009 ran the full
  go test -tags=integration -p 1 -count=1 ./... (status sections of 007, 008, 009).

- **`Uprd`** — **Organization integration cases need adapt-aut** — dismissed — 2026-10-21 — reason: Already fixed. Task 008 merged (617c0bf) and api/internal/authztest/authztest.go no
  longer mentions corporation (grep empty). Task 009 then ran the full integration
  suite green, including the organization cases
  TestIdentityInvariantsHTTP_Organization_ValidationCodes and
  _TaxIDEncryptedAtRestLabeledTIN.

- **`pLUI`** — **api/types integration tests fail on core_crea** — dismissed — 2026-10-21 — reason: Already fixed. Task 007 updated the api/types integration tests for the
  three-argument core_create_entity and slug-resolved type ids
  (type_entities_integration_test.go and others). Its status records
  ./types/... passing (60 top-level tests, -count=3), and 009's full suite is green.

- **`dRS6`** — **Confirm which task owns the pre-existing //go** — dismissed — 2026-10-21 — reason: Stale; the question has been answered by what happened. 007 took api/types, 008
  took api/authz/setup and the service and httpapi type-level suites (plus
  entity_update_integration_test.go), and 009 took the rest, running the full
  integration suite green across api/service, api/httpapi, api/types and
  api/authz/setup.

- **`6GxJ`** — **Merge note: this task and organization-servic** — dismissed — 2026-10-21 — reason: Stale. This was a merge-coordination note. Both tasks merged:
  api/httpapi/router.go:69-75 carries both the organization routes and the
  service-account routes, and the phase builds and tests green (009 status).

- **`7YW9`** — **api/httpapi/entity_update_integration_test.go** — dismissed — 2026-10-21 — reason: Not actionable; this is a scope note, not a defect. Commit f94a653 changed only the
  fixture in api/httpapi/entity_update_integration_test.go: the allowed actor is now
  a real user-held profile seeded with authztest.SeedUserProfile, because create
  routes resolve the owner from the acting profile. No assertion was weakened. That
  matches 008 requirement 4's intent, and the suite is green (008 and 009 status).

- **`6ISa`** — **The comment still says 'organization / authz…** — dismissed — 2026-10-21 — reason: Already planned: phase-03-access-function-generator/002-generator-scope-aware-arms.
  Its requirement 5 says to "replace the stale 'corporation / authz-group have no
  self-access' invariant text" in the GrantTableGenerator doc comment when it
  rewrites the own arm. The stale text is confirmed at api/authz/setup/grant_table.go:84-87.

- **`Lmmt`** — **The doc still states natural persons are alw…** — dismissed — 2026-10-21 — reason: Already planned: phase-04-doc-updates/001-update-architecture-docs requirement 2
  rewrites docs/architecture/entity-ownership.md for the new model, and explicitly
  removes MF002, entities_owner_self_natural_person and CreateEntityWithOwner. That
  is exactly the drift this finding reports.

- **`0xlP`** — **resolveSystemActorView calls ListSystemActor…** — promoted — ref: `0xlP` — 2026-10-21

- **`mzdR`** — **resolveSystemActorView loads every system ac…** — dismissed — 2026-10-21 — reason: Duplicate of 0xlP: the same list-and-scan in resolveSystemActorView
  (api/service/entity_view.go:183-194), with the same recommendation
  (GetSystemActorByEntityID). 0xlP is promoted, not dismissed.

- **`fulG`** — **typeDescendsFrom walks parent_id with one Ge…** — promoted — ref: `fulG` — 2026-10-21

- **`Qh8g`** — **service_accounts.app_id is a foreign key (ON…** — promoted — ref: `Qh8g` — 2026-10-21

- **`XuSE`** — **ResolveEntityView issues sequential small qu…** — dismissed — 2026-10-21 — reason: Not actionable: the finding's own condition ("if list endpoints use
  ResolveEntityView") does not hold. Its only callers are single-entity GETs:
  EntityService.ResolveView (api/service/entity.go:94) and the GetByEntityUUID
  methods in natural_person.go:290, organization.go:225 and service_account.go:383.
  The remaining fixed per-call fan-out of 2-3 queries leaves nothing to fix.

- **`JCVH`** — **README links to uninitialized docs submodule** — dismissed — 2026-10-21 — reason: Not a defect; an environment artifact. In the plan worktree, docs/mf-standards is
  an uninitialized submodule (git submodule status shows "-236e429..."). The main
  checkout's submodule is at that same pinned commit, 236e429bf1bdb7ecaadbfe1215f1d2aa1adc76fd,
  and every distinct mf-standards link target in the project's Markdown resolves there:
  architecture.md, architecture/db-considerations.md,
  architecture/http-error-precedence.md, building-applications.md (including the
  #first-time-setup heading at line 175), building-modules.md and manifest-spec.md.

- **`4s1w`** — **Behaviour: service-account creator can learn** — promoted — ref: `4s1w` — 2026-10-21

- **`wZYK`** — **core_is_operator_profile does not judge profi** — promoted — ref: `wZYK` — 2026-10-21

- **`Q6ZQ`** — **core_is_operator_profile does not consider p…** — promoted — ref: `Q6ZQ` — 2026-10-21

- **`GPMQ`** — **CreateServiceAccount binds service_accounts.…** — promoted — ref: `GPMQ` — 2026-10-21

- **`QC3E`** — **Profile DELETE escapes machine-profile check** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 001. model/migrations/0001_baseline.sql:1409-1445
  adds the deferred constraint trigger profiles_machine_holder_personal_profile (function
  profiles_check_machine_holder_on_delete, EXECUTE revoked from PUBLIC) that re-applies
  invariant 7 on profiles DELETE. TestMachinePrincipalProfileDeletion
  (api/types/profile_invariants_integration_test.go:411) covers it.

- **`j6Jn`** — **Rename owner-domain trigger in API surface** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 004. plan/notes/mod-core-api-surface.md:155 (section 3
  trigger table) names entities_owner_within_domain, and line 163 states the name-order firing
  reason. The API surface note is the binding contract the other participants plan against, so
  the rename now reaches them through it. A grep for entities_owner_domain outside findings and
  task history finds only the historical rationale in phase-02 task 001.

- **`FLv3`** — **platform_settings guard misses TRUNCATE** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 005. model/migrations/0001_baseline.sql:1593 adds a
  TG_OP = 'TRUNCATE' branch to platform_settings_guard, and line 1613 attaches it BEFORE TRUNCATE
  ON platform_settings. The subtest "TRUNCATE is rejected"
  (api/types/schema_functions_integration_test.go:538) covers it.

- **`kmsX`** — **Doc comment on OwnerDomainSQLState names the…** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 004. api/types/owner.go:12 and AGENTS.md:137 and :239
  now name entities_owner_within_domain. No entities_owner_domain reference remains in code or
  durable docs.

- **`G6pN`** — **The Profile/entity view schema's kind enum i…** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 003. api/openapi.fragment.yaml:916 enum is
  [natural_person, organization, service_account, system_actor, profile, type]. The Profile schema
  now carries app_uuid, legal_form, registration_number, slug, name, holder_uuid, party_uuid,
  status and source (about lines 1059-1090), and the ServiceAccount schema carries app_uuid and
  disabled_at (about lines 996-1004). The task introduced a residual error in the entity view's
  deprecated_at/disabled_at description, filed separately as pYf0.

- **`8QwY`** — **UpdateProfileStatus sets ended_at = now() an…** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 001. profiles_check_invariants now freezes ended_at
  and end_reason once a profile is ended (model/migrations/0001_baseline.sql:1311-1316, raising
  MF004), so a repeat UpdateProfileStatus to 'ended' cannot overwrite them. The ended-freeze
  subtest of TestProfileEndedAt covers it.

- **`9BWP`** — **UpdateByEntityUUID writes pgtype.Text{Valid:…** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 006. In api/service/organization.go:295-299,
  UpdateByEntityUUID now routes jurisdiction and registration_number through textOrNull (lines
  362-366), which trims and stores NULL for blank input. A related remaining inconsistency, the
  Create path, is filed separately as 3dAZ.

- **`FRPy`** — **The create response echoes req.TaxID untrimm…** — dismissed — 2026-10-21 — reason: Already fixed by phase-08-remediation-03 task 006. api/httpapi/organizations.go now reads
  "if taxID := strings.TrimSpace(req.TaxID); taxID != """ and echoes the trimmed taxID. This
  matches the service, which stores strings.TrimSpace(in.TaxID) only when it is non-blank
  (api/service/organization.go:159-160). api/httpapi/taxid_test.go covers it.

- **`xgZR`** — **Invariant 7 (a machine principal has exactly…** — promoted — ref: `xgZR` — 2026-10-21

- **`g1hZ`** — **Token storage moves from localStorage to ses…** — promoted — ref: `g1hZ` — 2026-10-21

- **`fCnw`** — **CreateInTx (and service.WithOwner/WithoutOwn…** — promoted — ref: `fCnw` — 2026-10-21

- **`2y5r`** — **The generated own arm still compares e.owner…** — promoted — ref: `2y5r` — 2026-10-21

- **`CTiR`** — **Any role can mint operator profiles** — dismissed — ref: `phase-08-remediation-03/007-revoke-public-execute-on-ensure-system-actor.md` — 2026-10-21 — reason: Fixed by phase 8 task 007: REVOKE EXECUTE on core_ensure_system_actor(TEXT, TEXT) FROM PUBLIC (manager option 1); verified by TestEnsureSystemActorExecutePrivilege and the phase 8 full security lens.

- **`RSc6`** — **core_ensure_system_actor is SECURITY DEFINER…** — dismissed — ref: `phase-08-remediation-03/007-revoke-public-execute-on-ensure-system-actor.md` — 2026-10-21 — reason: Duplicate of CTiR; fixed by phase 8 task 007 (REVOKE EXECUTE on core_ensure_system_actor FROM PUBLIC), verified by the phase 8 full security lens.

- **`pYf0`** — **The entity view schema now says deprecated_a…** — dismissed — 2026-10-21 — reason: Already fixed (phase 9 task 002, merged on plan/identity-model-impl HEAD 2b44c4c).
  api/openapi.fragment.yaml:1053-1056 Profile deprecated_at is now "Present only when
  kind is `type` and the type is deprecated." and lines 1057-1060 add disabled_at
  (string, date-time, "Present only when kind is `service_account` and the account is
  disabled."), matching api/httpapi/response.go:50 (disabled_at) and :75 (deprecated_at).
  The five other Profile key gaps are separate project followup kRoH, out of this finding's scope.

- **`3dAZ`** — **Task 006 requirement 1 says Update should st…** — dismissed — 2026-10-21 — reason: Already fixed (phase 9 task 003): api/service/organization.go:172-173 Create now stores
  Jurisdiction and RegistrationNumber via textOrNull, the same helper Update uses at
  :295-299 (defined :362-363). Create-side coverage added in
  api/service/update_blank_test.go:265 TestOrganizationService_Create_NormalizesBlankAndPaddedFields.

- **`RAKi`** — **The new clear test iterates q.organizations…** — dismissed — 2026-10-21 — reason: Already fixed (phase 9 task 003): the clear test now asserts len(q.organizations) != 1
  -> t.Fatalf at api/service/update_blank_test.go:254-255, so it cannot pass vacuously.
  The task status records the organization integration suites ran against a throwaway
  Postgres (go test -tags=integration ./service/... ./httpapi/..., exit 0, zero SKIP lines).

- **`koge`** — **defaultAuthHandler.getToken calls localStora…** — dismissed — 2026-10-21 — reason: Already fixed (phase 9 task 001): gui/src/lib/api-client.ts:92 adds module-level
  legacyTokenPurged flag; getToken (:108-115) purges only when the flag is unset, so the
  localStorage removeItem runs at most once per page load; the 401 path still purges (:119).

- **`2Aa8`** — **Decide how check 1 should be resolved before** — dismissed — 2026-10-21 — reason: Stale: the decision it asks for has been made. The manager chose option (b): task 002's
  validation 1 is narrowed to deprecated_at and disabled_at (recorded in
  plan/phase-09-remediation-04/002-openapi-entity-view-disabled-at.md Validation 1), the
  five Profile gaps and the flat-versus-nested shape are tracked as project followup kRoH,
  and task 002 was re-validated and marked succeeded.

- **`8qGa`** — **Status subsection is recorded in the task doc** — dismissed — 2026-10-21 — reason: Stale: it reports task 002's interim "validation failed" status caused by the pre-narrowing
  check 1. After the manager's scope decision, task 002's Status now reads "succeeded
  (2026-10-21, re-validated after scope narrowing)" and its fix is on plan branch HEAD
  (api/openapi.fragment.yaml:1053-1060). Nothing remains to act on.

- **`XFM6`** — **purgeLegacyLocalToken() calls window.localSt…** — dismissed — ref: `phase-09-remediation-04/001-harden-legacy-token-purge.md` — 2026-10-21 — reason: Fixed by phase 9 task 001 (merge a4a227c): the legacy token purge is best-effort and sessionStorage is cleared before it runs; phase 9 correctness and full security lenses found nothing.

- **`sD70`** — **Coupling to coordinate: app-mfmanager/api/pgo** — dismissed — 2026-10-21 — reason: Reclassified from the default ambiguity stamp: it is a latent cross-repo breakage, not an open question. Not actionable in mod-core: the required change is in app-mfmanager's api/pgownership/accessfuncs.go, mod-core's side is complete (api/authz/setup/qualify.go:29-41 lists authz_operations and profile_own_subject and its COUPLING comment names the lockstep change), and the companion change is already tracked by app-mfmanager's identity-model-impl plan, phase-80-mfmanager-identity-adoption task 007-update-managed-mode-privileges.md lines 24-25 (canonical relations gain authz_operations; the canonical function becomes the list {type_is_or_descends_from, profile_own_subject}). Same issue as yuGJ (also dismissed on this ground).

- **`ueLj`** — **The symmetry suite reference query no longer** — dismissed — 2026-10-21 — reason: Reclassified from the default ambiguity stamp. Not actionable in mod-core: the action it names is on mod-users' port, and that is already planned in mod-users' identity-model-impl plan, phase-08-users-authorization-engine task 001-rewrite-authorization-engine.md lines 37-49 (entity-scope filter on the grant arm, owned-scope arm, and the own arm through profile_own_subject plus ownership_confers, "the same predicate as mod-core's generated accessible_* functions"). mod-core's reference query already documents its two adaptations (api/authz/setup/grant_table_symmetry_integration_test.go:38-52). The file-header wording "ported verbatim" (lines 9-10, 20-22) is slightly loose but the constant's own comment states the adaptations; see flagged_for_manager.

- **`e5KM`** — **Validation check 4 (created_by_profile_id) ha** — dismissed — 2026-10-21 — reason: Reclassified from the default ambiguity stamp (a validation-wording note on a plan task doc). Stale: phase 3 is complete and its gate has run, so task 002's validation line (plan/phase-03-access-function-generator/002-generator-scope-aware-arms.md:83) will not be re-run. The invariant itself holds: the only non-comment hits are banned-substring assertions that enforce it (api/authz/setup/setup_test.go:78 and :118), and grant_table.go mentions created_by_profile_id only in a comment (line 108).

- **`yuGJ`** — **KNOWN, cross-repo: GenerateFuncs output now…** — dismissed — 2026-10-21 — reason: Not actionable in mod-core: the finding's own recommendation is "no change needed in this diff". mod-core's side is done and documented (api/authz/setup/qualify.go:29-41 COUPLING comment); the companion change is tracked in app-mfmanager's identity-model-impl plan, phase-80-mfmanager-identity-adoption task 007-update-managed-mode-privileges.md lines 24-25. The release-ordering concern is covered by the master execution order (app-mfmanager 80 runs after mod-core 1 to 3 merge).

- **`pzEg`** — **type_is_or_descends_from is a STABLE SQL fun…** — promoted — ref: `pzEg` — 2026-10-21

- **`EGoT`** — **Arms are combined with UNION (dedup) rather…** — promoted — ref: `EGoT` — 2026-10-21

- **`o2o2`** — **Broken mf-standards architecture.md link** — promoted — ref: `o2o2` — 2026-10-21

- **`KUfk`** — **The owned-scope arm joins grants g ON g.targ…** — fixed — ref: `phase-10-remediation-05/001-exclude-owner-row-from-owned-scope-arm.md` — 2026-10-21

- **`oigF`** — **The own arm tests EXISTS (any operation in p…** — fixed — ref: `phase-10-remediation-05/001-exclude-owner-row-from-owned-scope-arm.md` — 2026-10-21

- **`9A80`** — **The SQLSTATE allocation bullet says 'The cod…** — promoted — ref: `9A80` — 2026-10-22

- **`wL0j`** — **The invariants table says the profile-owner…** — promoted — ref: `wL0j` — 2026-10-22

- **`5N3e`** — **apps.go cites mod-users apps_user_accounts: a** — promoted — ref: `5N3e` — 2026-10-30

- **`9lLX`** — **display_test uses retired user_account slug:** — promoted — ref: `9lLX` — 2026-10-30

- **`aVUk`** — **Close followup bRvr as resolved by this task** — dismissed — 2026-10-30 — reason: Not actionable as a finding: process note, manager handles closing. It asks the manager to
  close followup bRvr as resolved by phase 11 task 003 (service-account app binding documented);
  no code or doc change remains. The closure request is carried in flagged_for_manager.

- **`H55V`** — **No findings filed and no sibling edits needed** — dismissed — 2026-10-30 — reason: Not actionable: a task agent's status note ("No findings filed and no sibling edits needed")
  that describes no issue and requests no change.

- **`nlxr`** — **mod-authz operator-fn comments stale** — promoted — ref: `nlxr` — 2026-10-30

- **`lYPb`** — **Close Q6ZQ, wZYK and O75M (resolved by this t** — dismissed — 2026-10-30 — reason: Not actionable as a finding: process note, manager handles closing. It asks the manager to
  close Q6ZQ, wZYK and O75M as resolved by phase 11 task 002; no change remains in mod-core.
  Carried in flagged_for_manager (O75M interacts with phase 5 task 5-003).

- **`fM43`** — **Triage findings nlxr (needs-sibling: mod-auth** — dismissed — 2026-10-30 — reason: Duplicate of nlxr (and of U1kB): it only asks for triage of those two findings, which this
  report dispositions (nlxr promoted, U1kB escalated). It adds no further content.

- **`J2V3`** — **Hook note: a Bash call containing git checkou** — dismissed — 2026-10-30 — reason: Not actionable: a hook note recording that guard G-6 blocked a git checkout and the agent used
  git restore instead, with no impact. Nothing to change.

- **`H0QP`** — **Close followups 9A80 and wL0j. 9A80 is resolv** — dismissed — 2026-10-30 — reason: Not actionable as a finding: process note, manager handles closing. It asks the manager to
  close 9A80 (resolved by commit abd1e37, AGENTS.md line 245) and wL0j (resolved by commit
  b3152b0, docs/architecture/entity-ownership.md line 27). Carried in flagged_for_manager.

- **`DfcS`** — **Managed mode cannot apply a row filter** — promoted — ref: `DfcS` — 2026-10-30

- **`JXF7`** — **Findings filed against app-mfmanager: MnLo (t** — dismissed — 2026-10-30 — reason: Duplicate of MnLo (and of DfcS): a summary note restating the two app-mfmanager findings,
  both of which are promoted in this report.

- **`ZpGU`** — **Sequencing with task 006: the system-actor ma** — dismissed — 2026-10-30 — reason: Stale: it recommends mod-users adopt the hook only after phase 11 task 006 lands. Task 006 is
  done (its Status, plan/phase-11-identity-engine-proof-remediation/006-system-actor-marker-and-authz-contract.md,
  records the sixth p_system_actor argument), so the sequencing constraint is satisfied; the
  adoption work itself is carried by 8hQB and FZSa.

- **`EVW9`** — **No plan/notes edit needed.** — dismissed — 2026-10-30 — reason: Not actionable: a status note ("No plan/notes edit needed") describing no issue.

- **`XXY6`** — **j75L and qvSR: mod-core parts resolved; both** — dismissed — 2026-10-30 — reason: Duplicate of FZSa: the item itself says FZSa carries the remaining j75L adoption work; the rest
  is a process note for the manager about mod-users-store items j75L and qvSR, carried in
  flagged_for_manager.

- **`sxxR`** — **Plan notes: the row-filter predicate contract** — dismissed — 2026-10-30 — reason: Stale: checked. No note under mod-core plan/notes or any mod-users plan document describes
  the row-filter predicate's argument list (grep for p_credential_id and access_row_permitted
  finds only an unrelated mod-users function), and the authoritative contract in
  api/authz/setup/row_filter.go lines 70-77 and AGENTS.md (authz/setup row) already lists six
  arguments including p_system_actor. FZSa carries the six-argument adoption.

- **`m8Wd`** — **WZTj: largely satisfied by core_ensure_system** — dismissed — 2026-10-30 — reason: Not actionable here: process note, manager handles retargeting. It suggests the manager
  annotate or retarget WZTj (a mod-users project-store item); the remaining work it names (a
  declarative seeding mechanism and EXECUTE grant story) already lives in WZTj. Carried in
  flagged_for_manager.

- **`go3w`** — **Downstream finding FZSa (type:bug, needs-sibl** — dismissed — 2026-10-30 — reason: Duplicate of FZSa: a note announcing that FZSa was filed, restating its content.

- **`X03I`** — **Index confirmed_by_profile_id?** — promoted — ref: `X03I` — 2026-10-30

- **`p7RL`** — **mod-core parts of FAK8, 0b75 and h0m8 resolve** — dismissed — 2026-10-30 — reason: Not actionable as a finding: process note, manager handles the mod-users-store items FAK8,
  0b75 and h0m8. Their mod-core parts are done (phase 11 task 007 Status); the mod-users adoption
  work is carried by T9ZL. Carried in flagged_for_manager.

- **`T9ZL`** — **mod-users adoption: lockProfile uses dblock.N** — promoted — ref: `T9ZL` — 2026-10-30

- **`pyAX`** — **mod-repos does not build against current mod-** — promoted — ref: `pyAX` — 2026-10-30

- **`U6SE`** — **OrganizationServicer (exported interface tha…** — promoted — ref: `U6SE` — 2026-10-30

- **`xHmU`** — **CreateInTx was added to the exported Organiz…** — dismissed — 2026-10-30 — reason: Duplicate of U6SE: the same CreateInTx-on-OrganizationServicer issue at the same lines,
  reported by the correctness lens. Its bug claim ("any consumer module that implements or
  fakes OrganizationServicer stops compiling") was checked and does not hold: no implementer
  exists outside mod-core (see U6SE). The remaining design point is carried by U6SE, which is
  promoted.

- **`UlWW`** — **The three pg_catalog.current_setting(...) ca…** — promoted — ref: `UlWW` — 2026-10-30

- **`sNbh`** — **Fail-closed behaviour for the unbound case i…** — dismissed — 2026-10-30 — reason: Duplicate of 8FYk: both say mod-core does not enforce that a module predicate fails closed on
  NULL (unbound) inputs, and both recommend a paritytest conformance helper asserting refusal on
  all-NULL inputs. sNbh's alternative (a mod-core-owned bound flag) is one way to do the same
  hardening and is noted for 8FYk's backlog entry.

- **`7Bb9`** — **authz.go and AGENTS.md state that an impleme…** — promoted — ref: `7Bb9` — 2026-10-30

- **`PtOU`** — **BindAuthInputs costs one extra DB round trip…** — promoted — ref: `PtOU` — 2026-10-30

- **`DPlm`** — **core_is_operator_profile now adds two NOT EX…** — dismissed — 2026-10-30 — reason: Already satisfied: the item asks to confirm that principals.entity_id and
  system_actors.entity_id are indexed and that core_is_operator_profile stays STABLE.
  model/migrations/0001_baseline.sql line 980 (principals.entity_id BIGINT PRIMARY KEY), line
  1066 (system_actors.entity_id BIGINT PRIMARY KEY) and line 1645 (LANGUAGE sql STABLE) confirm
  all three. No change remains.

- **`znLa`** — **Baseline edited in place (core_is_operator_p…** — promoted — ref: `znLa` — 2026-10-30

- **`0kAh`** — **Fail-closed behavior is a breaking change fo…** — dismissed — 2026-10-30 — reason: Already fixed. The consumer-facing rule the finding wants is present: AGENTS.md line 130
  (opctx/ row) says WithSystemActor is the one thing that sets the marker, consumers key the
  exemption on IsSystemActor, and a context with no session, no credential and no marker is not
  trusted. api/opctx/opctx.go lines 79-87 and 124-134 say the same, and the authz/ row
  (line 126) states the assurance exemption applies only to IsSystemActor and anonymous
  contexts. The repository convention for these docs is current behaviour only, with no
  migration history (task 006 requirement 8), and the plan is pre-release with no backward
  compatibility. The only consumer found building such contexts (mod-users) is carried by FZSa.

- **`MnLo`** — **mfmanager rewriter misses 2 canonicals** — promoted — ref: `MnLo` — 2026-10-30

- **`8hQB`** — **Ddx9 (mod-users store): mod-core part resolve** — promoted — ref: `8hQB` — 2026-10-30

- **`FZSa`** — **needs-sibling: mod-users adopt SystemActor** — promoted — ref: `FZSa` — 2026-10-30

- **`U1kB`** — **Group-member trigger re-checks held grants** — promoted — ref: `U1kB` — 2026-10-30

- **`aQow`** — **BindAuthInputs overwrites the transaction-lo…** — promoted — ref: `aQow` — 2026-10-30

- **`erS4`** — **AuthContext.SystemActor is an exported field…** — promoted — ref: `erS4` — 2026-10-30

- **`6nAj`** — **The settings are ordinary custom GUCs (modul…** — promoted — ref: `6nAj` — 2026-10-30

- **`8FYk`** — **Unbound-call safety depends entirely on each…** — promoted — ref: `8FYk` — 2026-10-30

- **`OUgZ`** — **Hardened core_is_operator_profile still retu…** — promoted — ref: `OUgZ` — 2026-10-30

- **`ujE9`** — **OrganizationServicer.CreateInTx (added to th…** — promoted — ref: `ujE9` — 2026-10-30

- **`Vyst`** — **SystemActor is an exported field, so any cod…** — dismissed — ref: `erS4` — 2026-10-30 — reason: Duplicate of erS4, which is promoted to the project backlog.

- **`vJKh`** — **Requirement 5 carries a "Manager amendment 2…** — dismissed — 2026-11-10 — reason: Stale / not actionable. Reclassified from bug to documentation, since it is only a date
  in a plan record. The mismatch is confirmed: plan/phase-05-identity-final-coordination/
  003-close-superseded-followups.md:113 says "Manager amendment 2026-11-10", while the
  Status block at :161 is dated 2026-11-09. The task is complete ("succeeded"), so it will
  not run again, and the document is an ephemeral plan file that plan close-out deletes.
  The amendment's substance is correct and agrees with the Status block at :165-166: the
  O75M fix e3271710 was verified on main and its removal was not requested. Changing the
  date would change no verification, code or durable doc. Promoting it would put a
  self-deleting plan-file typo into the durable backlog. This follows the earlier
  dismissal e5KM, a completed-task plan-doc wording note dismissed as stale.

- **`427c`** — **The row filter trusts transaction-local cust…** — promoted — ref: `427c` — 2026-11-10

- **`3Loc`** — **CreateInTx, which does not call the Authoriz…** — promoted — ref: `3Loc` — 2026-11-10

- **`SYUI`** — **Slug is interpolated via Sprintf into the ac…** — promoted — ref: `SYUI` — 2026-11-10

- **`gQeA`** — **The operator-actor list for wildcard and typ…** — fixed — ref: `phase-12-remediation-06/001-qualify-adr-operator-actor-list.md` — 2026-11-10

## Remediation

- Rounds used: 6 across all gates (resolved max_rounds: 4 per gate).
- Remediation tasks added: 14 (resolved max_tasks_per_remediation_round per round: 25).
- Remediation phases:
  - `remediation-01` — 1 task(s)
  - `remediation-02` — 1 task(s)
  - `remediation-03` — 7 task(s)
  - `remediation-04` — 3 task(s)
  - `remediation-05` — 1 task(s)
  - `remediation-06` — 1 task(s)
- Security review required: yes (at least one remediation phase carries `security_review: required`).

## Final Task State

# TODO

## Purpose and scope

Tracking document for the active plan.

## Tasks

### Phase 01 — Auth Context and Authorization Contract

- [x] [001-record-adr-resolved-decisions.md](./phase-01-auth-context-and-authz-contract/001-record-adr-resolved-decisions.md) — tier `sonnet-med` · branch `plan/identity-model-impl-01-001` · commit `a183626` · merge `f82ada9a3957a966d276761f91e888e7b4620fa2`
- [x] [002-opctx-auth-context.md](./phase-01-auth-context-and-authz-contract/002-opctx-auth-context.md) — tier `sonnet-med` · branch `plan/identity-model-impl-01-002` · commit `f6fd20f` · merge `ff15bee3b283d18b13d84ebb3d003b34ae3c354a`
- [x] [004-apiresp-action-required-error.md](./phase-01-auth-context-and-authz-contract/004-apiresp-action-required-error.md) — tier `sonnet-med` · branch `plan/identity-model-impl-01-004` · commit `3484994` · merge `8eda17ea93a8fffdd63667c49b0159dbff7bcf7f`
- [x] [003-authz-contract.md](./phase-01-auth-context-and-authz-contract/003-authz-contract.md) — tier `sonnet-high` · branch `plan/identity-model-impl-01-003` · commit `6487fe2` · merge `da3d805dd02ac48bf1f4c088fc0c731108402925`

### Phase 02 — Identity Schema and Entity Services

- [x] [001-rewrite-baseline-schema.md](./phase-02-identity-schema-and-entity-services/001-rewrite-baseline-schema.md) — tier `opus-high` · branch `plan/identity-model-impl-02-001` · commit `ddb4d6a` · merge `5b3e5c9`
- [x] [002-regenerate-queries-and-sqlstate-helpers.md](./phase-02-identity-schema-and-entity-services/002-regenerate-queries-and-sqlstate-helpers.md) — tier `sonnet-med` · branch `plan/identity-model-impl-02-002` · commit `854c24f` · merge `1f1a1fd`
- [x] [003-entity-types-and-service-core.md](./phase-02-identity-schema-and-entity-services/003-entity-types-and-service-core.md) — tier `sonnet-high` · branch `plan/identity-model-impl-02-003` · commit `b6a1697` · merge `0228014`
- [x] [004-organization-service-and-http.md](./phase-02-identity-schema-and-entity-services/004-organization-service-and-http.md) — tier `sonnet-med` · branch `plan/identity-model-impl-02-004` · commit `3d46c49` · merge `6400ef8`
- [x] [005-principal-services-and-apps.md](./phase-02-identity-schema-and-entity-services/005-principal-services-and-apps.md) — tier `sonnet-high` · branch `plan/identity-model-impl-02-005` · commit `dfb5e21` · merge `2c3238e`
- [x] [006-manifest-and-gui.md](./phase-02-identity-schema-and-entity-services/006-manifest-and-gui.md) — tier `sonnet-med` · branch `plan/identity-model-impl-02-006` · commit `bd78723` · merge `c06877f`
- [x] [007-schema-invariant-integration-tests.md](./phase-02-identity-schema-and-entity-services/007-schema-invariant-integration-tests.md) — tier `sonnet-high` · branch `plan/identity-model-impl-02-007` · commit `3d6e6c3` · merge `a20b956`
- [x] [008-adapt-authorization-tests-to-new-schema.md](./phase-02-identity-schema-and-entity-services/008-adapt-authorization-tests-to-new-schema.md) — tier `sonnet-med` · branch `plan/identity-model-impl-02-008` · commit `f94a653` · merge `617c0bf`
- [x] [009-service-layer-invariant-tests.md](./phase-02-identity-schema-and-entity-services/009-service-layer-invariant-tests.md) — tier `sonnet-high` · branch `plan/identity-model-impl-02-009` · commit `e8f17f9` · merge `35dd538`

### Phase 03 — Access Function Generator

- [x] [001-extend-authz-stand-ins.md](./phase-03-access-function-generator/001-extend-authz-stand-ins.md) — tier `sonnet-high` · branch `plan/identity-model-impl-03-001` · commit `c233377` · merge `1cdb481f586fa17299574dca0da7a32f4fe5482e`
- [x] [002-generator-scope-aware-arms.md](./phase-03-access-function-generator/002-generator-scope-aware-arms.md) — tier `opus-med` · branch `plan/identity-model-impl-03-002` · commit `feb6002` · merge `754403561a6db8baab2be89fed689a1e1ffd5183`
- [x] [003-owned-scope-and-own-arm-tests.md](./phase-03-access-function-generator/003-owned-scope-and-own-arm-tests.md) — tier `sonnet-high` · branch `plan/identity-model-impl-03-003` · commit `2edbca8` · merge `18b40bc0fc0854333d1ffb4d35c32b646706660d`

### Phase 04 — Documentation Updates

- [x] [001-update-architecture-docs.md](./phase-04-doc-updates/001-update-architecture-docs.md) — tier `sonnet-high` · branch `plan/identity-model-impl-04-001` · commit `67305b8` · merge `112ef044909b98cf894447d33ebcb40b550a8021`
- [x] [002-review-repository-docs.md](./phase-04-doc-updates/002-review-repository-docs.md) — tier `sonnet-low` · branch `plan/identity-model-impl-04-002` · commit `9572791` · merge `d6f49758b55aee745e60c88fdce17b8c219ec4e3`

### Phase 05 — Identity Final Coordination

- [x] [001-mod-core-drift-scan.md](./phase-05-identity-final-coordination/001-mod-core-drift-scan.md) — tier `sonnet-low` · branch `plan/identity-model-impl-05-001` · commit `abd1e37` · merge `256d123bcb3a5d83f96b767dbb411ee166fbd806`
- [x] [002-cross-project-coordinating-scan.md](./phase-05-identity-final-coordination/002-cross-project-coordinating-scan.md) — tier `sonnet-med` · branch `plan/identity-model-impl-05-002` · commit `5fb26cceb2620c5442280c5e50572abb6eedb30c` · merge `efee37c2d2a3e6860863c614af279489799e090a`
- [x] [003-close-superseded-followups.md](./phase-05-identity-final-coordination/003-close-superseded-followups.md) — tier `haiku-med` · branch `plan/identity-model-impl-05-003` · commit `481c3987b4154103b3a78252816211f9b834220c` · merge `cd604c355ef9eed244dd413cb4d5907c54ebac0a`

### Phase 06 — Remediation Round 1

- [x] [001-harden-authz-auth-context-gates.md](./phase-06-remediation-01/001-harden-authz-auth-context-gates.md) — tier `sonnet-med` · branch `plan/identity-model-impl-06-001` · commit `f7a57cb` · merge `8455439dbd1f4d3fb9514e67c5882070e4d6ebc7`

### Phase 07 — Remediation Round 2

- [x] [001-conform-impersonating-fixtures-to-session-invariant.md](./phase-07-remediation-02/001-conform-impersonating-fixtures-to-session-invariant.md) — tier `sonnet-low` · branch `plan/identity-model-impl-07-001` · commit `ad2a1c3` · merge `4e9c874e6668631e3eae6b64a7922cfdddb319fe`

### Phase 08 — Remediation Round 3

- [x] [001-guard-profile-deletion-and-ended-freeze.md](./phase-08-remediation-03/001-guard-profile-deletion-and-ended-freeze.md) — tier `sonnet-med` · branch `plan/identity-model-impl-08-001` · commit `2041d892d818a643ddf4a34da4d033160781d721` · merge `8f30f728798553493d91b03ec0bbc31447b94f72`
- [x] [002-purge-legacy-localstorage-token.md](./phase-08-remediation-03/002-purge-legacy-localstorage-token.md) — tier `haiku-med` · branch `plan/identity-model-impl-08-002` · commit `c1438c23d7aa0c688ace5a4038e8a96187944aef` · merge `f89b1eac26bd33895cb4af1fd98647896b152f3c`
- [x] [003-openapi-entity-view-kinds.md](./phase-08-remediation-03/003-openapi-entity-view-kinds.md) — tier `sonnet-low` · branch `plan/identity-model-impl-08-003` · commit `3cca6e7474a59342f9e98d46437612f0d2818755` · merge `274a87d002b03b9b1380e092874e94136024fa89`
- [x] [004-propagate-owner-within-domain-trigger-name.md](./phase-08-remediation-03/004-propagate-owner-within-domain-trigger-name.md) — tier `haiku-med` · branch `plan/identity-model-impl-08-004` · commit `91c7cfb06c5fb022cbc7b4f8f1fcba6e82ad67d4` · merge `996b06edf089b1a851b83caf4d017ac5abab2c10`
- [x] [005-platform-settings-truncate-guard.md](./phase-08-remediation-03/005-platform-settings-truncate-guard.md) — tier `sonnet-low` · branch `plan/identity-model-impl-08-005` · commit `58971f26c3e9c3080710f53b1b5f0de03bff3140` · merge `b64f665ba2c7a1e6d2bec17df5aeb16af9ff3abc`
- [x] [006-organization-empty-field-normalization.md](./phase-08-remediation-03/006-organization-empty-field-normalization.md) — tier `sonnet-low` · branch `plan/identity-model-impl-08-006` · commit `8f49ca47ce3e907525a85b9122eb6d483670b58b` · merge `b9babc6881b2d0fbae56db02e091354f4f1fa517`
- [x] [007-revoke-public-execute-on-ensure-system-actor.md](./phase-08-remediation-03/007-revoke-public-execute-on-ensure-system-actor.md) — tier `sonnet-high` · branch `plan/identity-model-impl-08-007` · commit `44cfe33984a14dee69f514a3010e1bc200ca96bd` · merge `0f346fc99bfb577766948b3dd6d06837fff310ac`

### Phase 09 — Remediation Round 4

- [x] [001-harden-legacy-token-purge.md](./phase-09-remediation-04/001-harden-legacy-token-purge.md) — tier `sonnet-med` · branch `plan/identity-model-impl-09-001` · commit `4cfa80b` · merge `a4a227c`
- [x] [002-openapi-entity-view-disabled-at.md](./phase-09-remediation-04/002-openapi-entity-view-disabled-at.md) — tier `haiku-med` · branch `plan/identity-model-impl-09-002` · commit `5befc2b` · merge `eb923edd`
- [x] [003-organization-create-blank-normalization.md](./phase-09-remediation-04/003-organization-create-blank-normalization.md) — tier `sonnet-low` · branch `plan/identity-model-impl-09-003` · commit `8afdc9f` · merge `1119acc8`

### Phase 10 — Remediation Round 5

- [x] [001-exclude-owner-row-from-owned-scope-arm.md](./phase-10-remediation-05/001-exclude-owner-row-from-owned-scope-arm.md) — tier `sonnet-med` · branch `plan/identity-model-impl-10-001` · commit `58e5622` · merge `5470088d72e2ca46379b6789c96b3638b658b264`

### Phase 11 — mod-core remediation: identity engine proof

- [x] [001-enforce-impersonation-session-invariant.md](./phase-11-identity-engine-proof-remediation/001-enforce-impersonation-session-invariant.md) — tier `sonnet-high` · branch `plan/identity-model-impl-11-001` · commit `3e7d211` · merge `72afe959ea3a2d4911182b126b0c465593d58f8e`
- [x] [002-harden-core-is-operator-profile.md](./phase-11-identity-engine-proof-remediation/002-harden-core-is-operator-profile.md) — tier `sonnet-high` · branch `plan/identity-model-impl-11-002` · commit `e327171` · merge `5becb37846294ed82386370005faf6b0b37317e0`
- [x] [003-document-service-account-app-binding.md](./phase-11-identity-engine-proof-remediation/003-document-service-account-app-binding.md) — tier `sonnet-low` · branch `plan/identity-model-impl-11-003` · commit `b2b3953` · merge `e28258504bd2b716aa15350d9f53d59fa382d05b`
- [x] [004-fix-sqlstate-and-invariants-doc-wording.md](./phase-11-identity-engine-proof-remediation/004-fix-sqlstate-and-invariants-doc-wording.md) — tier `haiku-med` · branch `plan/identity-model-impl-11-004` · commit `b3152b0` · merge `21d94a28fdbbd14bac03e1cedc60c3586152c012`
- [x] [005-list-side-row-filter-hook.md](./phase-11-identity-engine-proof-remediation/005-list-side-row-filter-hook.md) — tier `opus-high` · branch `plan/identity-model-impl-11-005` · commit `c674a30` · merge `d73d16415d68a105608908631d0c5cc1dc537e85`
- [x] [006-system-actor-marker-and-authz-contract.md](./phase-11-identity-engine-proof-remediation/006-system-actor-marker-and-authz-contract.md) — tier `sonnet-high` · branch `plan/identity-model-impl-11-006` · commit `85a3df7` · merge `b430cb61154f58138611773ecdbf68568b6621a1`
- [x] [007-profile-lock-org-create-in-tx-policy-index.md](./phase-11-identity-engine-proof-remediation/007-profile-lock-org-create-in-tx-policy-index.md) — tier `sonnet-med` · branch `plan/identity-model-impl-11-007` · commit `69ccb37` · merge `114dbb6dccd54ed813353ac7aa3963a5dd5fbd41`

### Phase 12 — Remediation Round 6

- [x] [001-qualify-adr-operator-actor-list.md](./phase-12-remediation-06/001-qualify-adr-operator-actor-list.md) — tier `sonnet-low` · branch `plan/identity-model-impl-12-001` · commit `50f7652` · merge `bed0b93bed99f256b978f5bc7da461564bd87f84`
