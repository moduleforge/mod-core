# Rewrite Baseline Schema

> **Ephemeral plan document.** This file is ephemeral and will be removed after the implementation is complete. Project documents must be updated or created to capture the context and information contained herein. Link only from other plan documents; do not link to this document from non-plan documents.

## Purpose and scope

Rewrite `model/migrations/0001_baseline.sql` in place to the identity model's type tree, tables,
triggers and SQL functions. The file is edited in place; no new migration file is added. This is
the riskiest task in the phase: trigger firing order, the self-reference in the owner-domain check,
deferred constraint triggers and the SECURITY DEFINER rules must all be right, and every other task
in the phase and every other plan participant builds on the names fixed here.

Scope is the SQL file only, plus the `model/README.md` rows that describe it (decision D16). No Go
code, queries or generated code change here; `model/queries/` and `model/db/` are the next task's.

Suggested role: `developer-sql` (with `architect-data` for review of the invariant split).

Dependencies: none inside the phase (the previous phase's Go changes do not touch SQL). Every other
task in this phase except `manifest-and-gui` depends on this one.

## Requirements

Implement exactly the contract in [the API surface note](../notes/mod-core-api-surface.md),
sections 1 to 4. The names there are binding; if a name must change, record the change and the
reason in the structured report and flag it, because other projects plan against it.

1. **Type tree** (API surface section 1): seed `principal` (abstract, child of `entity`), `user`
   (concrete, child of `principal`; decision D1: the type only, no `users` table), move
   `service_account` under `principal`, add `system_actor` (child of `principal`), `profile`
   (child of `entity`), and replace `corporation` with `organization` (child of `legal_entity`).
   The `corporation` type no longer exists. Update the `legal_entity` description to "abstract
   party". Nothing may depend on a hardcoded `types.id`.
2. **Tables** (section 2): `entities.created_by_profile_id` (immediate, non-deferrable FK to
   `profiles(entity_id)`, decision D14) with its immutability trigger and partial index; the
   replacement `(owner_id, fundamental_type_id)` partial index (drop `entities_owner_id_idx`);
   `principals`; rewritten `service_accounts` keyed by `entity_id` referencing `principals`, with
   `label` and `app_id`, synthetic `id` dropped; `system_actors`; `profiles` with the two named
   partial unique indexes `profiles_one_personal_per_holder` and
   `profiles_one_open_per_holder_party` and the `party_id` index; `organizations` replacing
   `corporations` (`legal_form` NOT NULL with the CHECK list and no default, `tax_id BYTEA`,
   `registration_number`, `jurisdiction`; decision D10); `apps.invite_only`; `platform_settings`
   (singleton row inserted with `operator_party_id` NULL); `profile_policy_confirmations`. Each
   subtype table gets the usual BEFORE INSERT type-check trigger pinned to
   `search_path = public, pg_temp` with `public.`-qualified references.
3. **Profile invariants** (section 2.5, SQLSTATE `MF004` unless stated): holder/party immutable;
   party-profile holder is a `user`; personal-profile status `active` or `suspended` only; the
   status transition graph with `ended` terminal and `ended_at` set exactly when `ended`; the
   profile entity's `owner_id` equals `profile_ownership_subject` of the new row (`MF003`); the
   deferred commit-time constraint trigger on `principals` requiring exactly one profile, the
   personal one, for `service_account` and `system_actor` descendants.
4. **Ownership triggers on `entities`** (section 3): retarget the self-default so only `user`
   descendants default `owner_id := NEW.id` (decision D3); add the owner-domain trigger raising
   `MF003` (owner NULL or a `user`/`legal_entity` descendant, self-reference judged by
   `NEW.fundamental_type_id`; `service_account` descendants need a non-NULL owner `<> NEW.id`);
   keep `entities_owner_immutable`; add the created-by immutability trigger. Delete
   `entities_owner_self_natural_person` and its function (MF002 is retired and never reused,
   decision D2). Choose trigger names so Postgres's name-ordered firing runs the self-default
   before the domain check on INSERT, and document the order in the baseline comment (the existing
   comment near `entities_owner_self_default` is the precedent).
5. **Platform settings invariants** (`MF005`): `operator_party_id` set-once (NULL to non-NULL only);
   DELETE rejected.
6. **SQL functions** (section 4): the single three-argument `core_create_entity` (SECURITY INVOKER,
   unqualified, not STRICT: it stays the managed-mode shadowing seam) replacing both old create
   variants (decision D4); `core_ensure_system_actor` (SECURITY DEFINER, pinned search_path, writes
   `public.entities` directly, idempotent, serialized on the slug's unique index, creates entity,
   principal, system actor row and active personal profile, returns the principal id; EXECUTE
   stays granted to PUBLIC; decision D12); `is_profile`, `profile_ownership_subject` (raises
   `MF004` for a non-profile), `profile_own_subject`, `core_is_operator_profile`,
   `core_claim_operator_party` (raises when the argument is not a `legal_entity`; decision D11).
   Read-only helpers are `STABLE`, invoker-rights, pinned search_path, `public.`-qualified.
   `core_archive_entity`/`core_unarchive_entity` unchanged.
7. **Access-function stubs**: keep the signature; stubs for `natural_person`, `organization` (new),
   `service_account`, `legal_entity`, `profile` (new), `authz_actor_group`, `authz_target_group`;
   remove `accessible_corporation_ids_for_actor`; no stub for `system_actor` or `principal`.
8. **Seed** the `anonymous` system actor (via `core_ensure_system_actor`), after every object it
   needs exists.
9. **Comments**: update the file header and the search-path rule comments, including the
   "deliberately excluded" list, to match the new functions and triggers.
10. **Docs**: update the `model/README.md` rows describing the baseline (decision D16).

## Validation

- `cd model && make verify` passes (goose validate and sqlc compile; sqlc compile may report errors
  from `model/queries/` that still name `corporations` or removed functions: that is expected here,
  is fixed by `regenerate-queries-and-sqlstate-helpers`, and must be stated in the report; the
  migration itself must parse).
- `cd model && make lint` passes: the baseline applies cleanly to an ephemeral Postgres.
- Manual smoke check against the throwaway Postgres (recipe in `AGENTS.md`, "Integration tests
  (throwaway Postgres)"), recorded in the report: the anonymous system actor exists with an active
  personal profile; `core_ensure_system_actor('anonymous', 'x')` returns the same id; inserting an
  entity owned by a profile raises `MF003`; a user-type entity inserted with NULL owner ends
  self-owned; `core_claim_operator_party` returns true once then false.
- `grep -n "corporation\|MF002\|core_create_entity_with_owner\|entities_owner_self_natural_person" model/migrations/0001_baseline.sql`
  returns no live definitions (a retirement comment for MF002 is acceptable).
- No file other than `model/migrations/0001_baseline.sql` and `model/README.md` changed.

## Metadata

architectural_impact: true

## Assumptions

- The previous phase (`auth-context-and-authz-contract`) has landed; it changed no SQL.
- `make build` and the Go test suites are expected to fail after this task until
  `regenerate-queries-and-sqlstate-helpers` and `entity-types-and-service-core` land; do not fix Go
  code here.

## References

- [Phase summary](../phases/identity-schema-and-entity-services.md).
- [Mod-core API surface](../notes/mod-core-api-surface.md), sections 1 to 5 and 8 (managed-mode
  notes for SECURITY DEFINER and invoker-rights reads).
- [Decisions and resolutions](../notes/decisions-and-resolutions.md), D1 to D4, D10 to D14, D19, D20.
- `docs/architecture/identity-model.md` (the ADR): "Type tree", "Data model", "Ownership and
  created-by", "Machine principals, system actors, guests and apps", "Organizations", "Invariants:
  database versus service layer".
- `mod-users/model/migrations/sql/0100_baseline.sql`: the current `system_actor` seed and
  `entities_no_system_actor_owner`, as reference for what mod-core takes over (do not edit
  mod-users).
- `model/migrations/0001_baseline.sql` existing precedents: `types_create_entity_for`
  (SECURITY DEFINER pattern), `entities_owner_self_default` (firing-order comment).

## Checkpoint hints

- After the type seeds, `principals`, `service_accounts`, `system_actors`, `profiles` and
  `organizations` tables with their type checks.
- After the ownership and created-by triggers on `entities`.
- After the profile and platform-settings invariant triggers.
- After the SQL functions, access-function stubs and the anonymous seed.

## Status

- **Outcome:** succeeded (2026-10-20).
- **Files:** `model/migrations/0001_baseline.sql` (rewritten in place), `model/README.md` (baseline
  rows, types.id statement).
- **Validation:**
  - `make verify`: goose validate passes. sqlc compile fails only on `model/queries/` (expected; fixed by
    `regenerate-queries-and-sqlstate-helpers`): `corporations.sql` (relation `corporations` missing),
    `entities.sql` (`core_create_entity(unknown)` and the removed `core_create_entity_with_owner`), and
    `service_accounts.sql` (synthetic `id` column dropped).
  - `make lint`: passes (applies cleanly to an ephemeral Postgres 16).
  - Manual smoke check against a throwaway Postgres 16: all required checks pass (anonymous system actor
    with an active personal profile; `core_ensure_system_actor('anonymous', 'x')` returns the same id
    and leaves the name unchanged; profile owner raises `MF003`; NULL-owner user ends self-owned;
    `core_claim_operator_party` true then false). About 40 further invariant checks pass (owner
    domain, profile invariants 1 to 7, `MF005` guards, partial unique indexes, slug format, concurrent
    `core_ensure_system_actor` serialization, SECURITY DEFINER call from an unprivileged role).
  - The grep check matches only the MF002 retirement comment in the header and the required
    `'corporation'` value in the `organizations.legal_form` CHECK list.
  - Only the two files above changed.
- **Name changes against the API surface (flag):** the owner-domain trigger is
  `entities_owner_within_domain`, not `entities_owner_domain`. `entities_owner_domain` would sort before
  `entities_owner_self_default` and fire before the self-default. `entities_owner_self_default` keeps
  its name because other projects reference it.
- **Additions not named in the API surface:** the internal helper
  `profile_ownership_subject_for(holder, party)` (the BEFORE INSERT owner check must judge a row that
  is not yet visible); `profiles_holder_id_idx`; a `system_actors.slug` format CHECK; `MF005` for
  `core_claim_operator_party` given a non-legal-entity argument; the profiles type check raises `MF004`.
- **Ordering constraint:** the `app` type seed must follow the last `ALTER TABLE entities`, because a
  type insert queues deferred trigger events and ALTER TABLE then fails with 55006. This is documented
  in the baseline.
