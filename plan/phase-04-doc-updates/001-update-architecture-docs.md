# Update Architecture Docs

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Update mod-core's architecture documents under `docs/architecture/` so they describe the identity
model the three previous mod-core phases built: the owner domain, the ownership subject,
`created_by_profile_id`, the new ownership default, owned-scope grants, `AuthorizeTypeIn` and the
per-operation own arm. Follow the `update-architecture-docs` task-procedure at
`plugins/flow/task-procedures/update-architecture-docs/SKILL.md`.

Scope is the architecture documents only. The repository-level docs (`AGENTS.md`, `README.md`,
`model/README.md`, `gui/README.md`, `next-steps.md`, `api/openapi.fragment.yaml`) belong to the
parallel task `002-review-repository-docs` in this phase; do not edit them here, so the two tasks
touch disjoint files.

role_doc: `plugins/flow/roles/architect-data.md` (the implications are primarily data-model,
schema and database-enforced invariants, with the authorization contract built on them).

## Requirements

1. **Read the implementation task documents that surfaced the architectural implications.** These
   are every task document in the following plan directories (paths relative to the plan
   worktree), all completed by the time this phase runs:
   - `plan/phase-01-auth-context-and-authz-contract/` (the ADR's resolved decisions, `opctx.AuthContext`,
     the `authz` contract including `AuthorizeTypeIn` and the anonymous-aware `RequireAuthenticated`);
   - `plan/phase-02-identity-schema-and-entity-services/` (baseline schema rewrite, owner-domain
     trigger `MF003`, profile invariants `MF004`, platform settings `MF005`, `created_by_profile_id`,
     the ownership-aware `service.CreateEntity`, organizations, service accounts, system actors);
   - `plan/phase-03-access-function-generator/` (owned-scope arm with `include_subtypes`, the scope
     filter on the wildcard and entity arms, the per-operation own arm).

   Read the code on the plan branch as the source of truth where a task document and the code
   differ. The binding names are in [the mod-core API surface](../notes/mod-core-api-surface.md)
   and the reasons in [decisions and resolutions](../notes/decisions-and-resolutions.md).
2. **Review and update these files** (repository-relative):
   - `docs/architecture/entity-ownership.md` — rewrite for the new model: the owner domain (`NULL`,
     or an entity whose type descends from `user` or `legal_entity`; a service account must have a
     non-NULL owner other than itself; violations raise `MF003`, helper `types.IsOwnerDomainError`);
     the insert-time self-owner default applying only to `user`; natural persons owned by whoever
     recorded them (no longer self-owned); the ownership subject (`profile_ownership_subject`) and
     how `service.CreateEntity` defaults the owner from it, with `WithOwner`/`WithoutOwner` and the
     requirement to authorize with `AuthorizeTypeIn` first; `created_by_profile_id` (immutable, a
     non-deferrable FK, NULL only for seeded and system rows, never an authority input); `owner_id`
     immutability; the trigger firing-order rule. Remove MF002 (state that it is retired and never
     reused), `entities_owner_self_natural_person`, `CreateEntityWithOwner`, and the
     "service_account ownership is under separate review" text.
   - `docs/architecture/type-entities.md` — the ownership default for new entities and the updated
     type tree and SQL function lists (new functions such as `is_profile`,
     `profile_ownership_subject`, `profile_own_subject`, `core_is_operator_profile`,
     `core_claim_operator_party`, `core_ensure_system_actor`, the three-argument
     `core_create_entity`; the pinned search-path rule extended to them).
   - `docs/architecture/type-level-authorization.md` — owned-scope grants (`scope`,
     `target_type_id`, `include_subtypes`), `OwnerScopedTypeAuthorizer` and the fail-closed
     `authz.AuthorizeTypeIn` helper with its fallback rule, the documented `Authorize` arms in
     order, the scope filter (`WildcardAdmin` and `GrantedTarget` consider only `scope = 'entity'`),
     the per-operation own arm (`profile_own_subject` and `ownership_confers`; `impersonate` never
     conferred), the anonymous context answering 401, and the mod-core call sites as they now are.
     State the division of labour that every conforming `Authorizer` relies on (decision D23,
     mod-users U5 and U14):
     - the host's authentication middleware evaluates liveness and profile availability
       (confinement, party gate, party `min_acr`) once per request, before installing the
       `AuthContext`;
     - `Authorize` trusts that context and applies only the operation-level assurance gate
       (`op.min_acr`, `op.max_auth_age`), and only when the context carries a `SessionID` or
       `CredentialID`;
     - trusted system-actor contexts and the anonymous context skip both;
     - an assurance-gate refusal is returned as the shared `apiresp` action-required error
       (`apiresp.ActionRequired`, decision D29), which `WriteError` renders as the step-up action
       wherever it surfaces.
     Remove all `assume` and sudo wording.
   - `docs/architecture/display-name-http.md` — the renderer list (organization replaces
     corporation; new entity kinds; the `profile` renderer belongs to mod-users), and any sudo or
     `assume` wording.
   - `docs/architecture/identity-model.md` (the ADR) — align the "Authorization engine" section with
     decision D5: the own subject is computed inside the generated `accessible_*` functions via
     `profile_own_subject(p_actor_entity_id)`; the function signature and parameter name do not
     change (there is no `own_subject` parameter). Phase 1 task `001-record-adr-resolved-decisions`
     already moved liveness out of the prelude and aligned the cross-plan facts (decisions D21 to
     D26). Confirm that its wording still matches the implemented `Authorize` contract, and change
     nothing else. Do not change the ADR status line and do not remove its "superseded by this
     design" pointers in "Related documents"; the final coordination phase owns both.
   - `docs/architecture/observer-registration.md` — check only; edit if it uses the removed actor
     or sudo accessors.
3. **Durable content only.** Write the durable content into the project docs themselves. Never link
   the plan task documents or plan notes listed above from any project doc; those paths are plain
   code text in this task document, not links to carry over. No project doc may link into `plan/`.
4. Keep cross-links between architecture docs valid (for example, the ADR's links to
   `entity-ownership.md` and `type-level-authorization.md`) and keep each doc's existing
   `## Purpose and scope` and `## Related documents` structure.
5. If the ADR's data-model sketch or ER diagram (`identity-model-er.mmd`/`.svg`) diverges from the
   implemented names beyond decision D5, do not rewrite it here; list each divergence in the
   structured report for the final coordination phase.

## Validation

- Each of the six files above was reviewed; the structured report states, per file, whether it was
  changed and why or why not.
- `grep -nE "MF002|entities_owner_self_natural_person|CreateEntityWithOwner|under separate review" docs/architecture/entity-ownership.md docs/architecture/type-entities.md docs/architecture/type-level-authorization.md docs/architecture/display-name-http.md`
  returns nothing except a sentence stating that MF002 is retired.
- `grep -nE "\bsudo\b|\bassume\b|EffectiveActorEntityID|SudoActorEntityID|WithSudoActor" docs/architecture/type-level-authorization.md docs/architecture/display-name-http.md docs/architecture/type-entities.md docs/architecture/entity-ownership.md`
  returns nothing.
- `grep -n "own_subject" docs/architecture/identity-model.md` shows no remaining claim that the
  `accessible_*` functions gain an `own_subject` parameter.
- `docs/architecture/type-level-authorization.md` states that liveness and profile availability
  run in the authentication middleware and that `Authorize` applies only the operation-level
  assurance gate (manual check).
- `grep -rn "plan/" docs/architecture/` shows no link into `plan/`.
- Every relative link in the edited files resolves to an existing file and heading.
- The edited files follow the markdown style standards (title case H1, sentence-case section
  titles, `## Purpose and scope` first, fenced code blocks with a language).

## Metadata

architectural_impact: true

## References

- [The mod-core API surface](../notes/mod-core-api-surface.md) — binding names and semantics
  (sections 3, 4, 5, 7.2, 7.3, 7.6).
- [Decisions and resolutions](../notes/decisions-and-resolutions.md) — D2 to D7, D14, D18, D23 and D29
  in particular.
- `plugins/flow/task-procedures/update-architecture-docs/SKILL.md` — the procedure this task follows.

## Checkpoint hints

- After rewriting `docs/architecture/entity-ownership.md`.
- After updating `type-entities.md` and `type-level-authorization.md`.
- After the ADR D5 alignment and `display-name-http.md`.

## Status

- Outcome: succeeded (2026-10-22).
- Validation: all seven checks passed. The retired-name grep returns only the sentence in `docs/architecture/entity-ownership.md` stating that `MF002` is retired; the removed-accessor grep returns nothing; the `own_subject` grep shows only the `profile_own_subject` computation and the "there is no `own_subject` parameter" statement; no `plan/` link in `docs/architecture/`; every relative link resolves except pre-existing links into the unchecked-out `docs/mf-standards` submodule.
- Changed: `docs/architecture/entity-ownership.md` (rewritten), `docs/architecture/type-entities.md`, `docs/architecture/type-level-authorization.md`, `docs/architecture/display-name-http.md`, `docs/architecture/identity-model.md` (decision D5 wording only).
- Reviewed, unchanged: `docs/architecture/observer-registration.md` (no use of the removed actor or sudo accessors).
- Code read as the source of truth: trigger `entities_owner_within_domain`, `core_ensure_system_actor` with EXECUTE revoked from PUBLIC (decision D12 as amended), the owned-scope arm's `e.id <> e.owner_id` exclusion, `apiresp.ActionRequired`, and `opctx.AuthContext`.
