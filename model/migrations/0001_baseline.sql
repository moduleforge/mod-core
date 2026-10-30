-- +goose Up

-- mod-core baseline schema.
--
-- Collapsed on 2026-10-14 from migrations 0001-0017, 0099 and 0100 while
-- pre-release. Databases that recorded those versions in
-- goose_db_version_core must be dropped and recreated; there is no in-place
-- upgrade path from the old chain. New migrations append as 0002..0099.
--
-- Rewritten in place on 2026-10-20, still pre-release, for the identity model
-- (docs/architecture/identity-model.md): the principal / profile / party type
-- tree, a single organization type with a legal form, entity created-by stamping,
-- the generalized owner domain, profile and platform-settings invariants, and
-- the seeded anonymous system actor. A database created from the earlier
-- baseline must be dropped and recreated.
--
-- SQLSTATE contract raised by this file (Go helpers live in api/types):
--   MF001  creating an entity of a deprecated type
--   MF002  retired (was the natural-person self-owner rule); never reused
--   MF003  owner-domain violation
--   MF004  profile invariant violation
--   MF005  platform-settings invariant violation
-- Unique violations on the profile partial indexes stay standard 23505; the
-- index names profiles_one_personal_per_holder and
-- profiles_one_open_per_holder_party are part of the contract.

-- Precondition: mod-core's relations live in `public`. The function bodies
-- below are `public.`-qualified and pinned to `search_path = public, pg_temp`,
-- so the baseline only works when it creates its relations in `public`. An
-- ordering in which another schema (for example app-mfmanager's per-app schema)
-- is first on the search_path and already exists would create them elsewhere
-- and fail; that ordering is unsupported, so fail early with a clear message.
-- +goose StatementBegin
DO $$
BEGIN
  IF current_schema() IS DISTINCT FROM 'public' THEN
    RAISE EXCEPTION 'mod-core migrations must run with public as the current schema, but current_schema() is %', current_schema();
  END IF;
END $$;
-- +goose StatementEnd

-- Helper functions used across the schema.

-- set_updated_at() — generic trigger function that stamps updated_at = now()
-- on any table that has an updated_at column. Applied via BEFORE UPDATE triggers.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION set_updated_at() RETURNS TRIGGER AS $$
BEGIN
  NEW.updated_at = now();
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TABLE types (
  id             BIGSERIAL PRIMARY KEY,
  slug           TEXT UNIQUE NOT NULL,
  parent_id      BIGINT REFERENCES types(id) CHECK (parent_id IS DISTINCT FROM id),
  concrete       BOOLEAN NOT NULL,
  name           TEXT NOT NULL,
  description    TEXT,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  deprecated_at  TIMESTAMPTZ,
  -- The entity that represents this type (type-scoped grants target it through
  -- grants.target_id). Nullable at the DDL level: the entities table does not
  -- exist yet, so the FK to entities(id) is added further down, where the
  -- entities table is created; that section also installs the AFTER INSERT trigger that creates and links the entity
  -- and the deferred invariant that makes the column non-NULL at commit.
  entity_id      BIGINT UNIQUE
);

CREATE INDEX types_parent_id_idx ON types(parent_id);

-- Append-only enforcement: rows may never be DELETEd, and may only be UPDATEd
-- to set/unset deprecated_at, with one further exception: entity_id may be set
-- exactly once (NULL -> non-NULL) to an entity whose fundamental type is the
-- sentinel type 'type' (see "Type entities" below). Setting deprecated_at on the
-- sentinel row itself is rejected, because every later type registration
-- creates an entity of the sentinel type.
--
-- The body references the entities table, which does not exist yet. plpgsql
-- resolves relations at run time, so the function is definable here.
-- +goose StatementBegin
CREATE FUNCTION types_reject_mutation() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'types rows are append-only; DELETE is not permitted';
  END IF;
  IF OLD.id IS DISTINCT FROM NEW.id
     OR OLD.slug IS DISTINCT FROM NEW.slug
     OR OLD.parent_id IS DISTINCT FROM NEW.parent_id
     OR OLD.concrete IS DISTINCT FROM NEW.concrete
     OR OLD.name IS DISTINCT FROM NEW.name
     OR OLD.description IS DISTINCT FROM NEW.description
     OR OLD.created_at IS DISTINCT FROM NEW.created_at
  THEN
    RAISE EXCEPTION 'types rows are append-only; only deprecated_at may be updated';
  END IF;
  IF OLD.entity_id IS DISTINCT FROM NEW.entity_id THEN
    IF OLD.entity_id IS NOT NULL OR NEW.entity_id IS NULL THEN
      RAISE EXCEPTION 'types.entity_id is immutable once set';
    END IF;
    IF NOT EXISTS (
      SELECT 1
        FROM public.entities e
        JOIN public.types s ON s.id = e.fundamental_type_id AND s.slug = 'type'
       WHERE e.id = NEW.entity_id
    ) THEN
      RAISE EXCEPTION 'types.entity_id must reference an entity of the sentinel type ''type''';
    END IF;
  END IF;
  IF OLD.slug = 'type'
     AND NEW.deprecated_at IS NOT NULL
     AND OLD.deprecated_at IS DISTINCT FROM NEW.deprecated_at
  THEN
    RAISE EXCEPTION 'the sentinel type ''type'' cannot be deprecated';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER types_no_delete
  BEFORE DELETE ON types
  FOR EACH ROW EXECUTE FUNCTION types_reject_mutation();

CREATE TRIGGER types_append_only_update
  BEFORE UPDATE ON types
  FOR EACH ROW EXECUTE FUNCTION types_reject_mutation();

-- type_is_or_descends_from(p_type_id, p_target_slug) — returns TRUE if the
-- type identified by p_type_id is, or is a descendant of, the type with slug
-- p_target_slug. Used by subtype BEFORE INSERT triggers to assert ancestry.
-- Placed here (after CREATE TABLE types) so the SQL-language function can
-- resolve the types relation at parse time.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION type_is_or_descends_from(p_type_id BIGINT, p_target_slug TEXT)
RETURNS BOOLEAN AS $$
WITH RECURSIVE walk AS (
  SELECT id, slug, parent_id FROM public.types WHERE id = p_type_id
  UNION ALL
  SELECT t.id, t.slug, t.parent_id
  FROM public.types t JOIN walk w ON t.id = w.parent_id
)
SELECT EXISTS (SELECT 1 FROM walk WHERE slug = p_target_slug);
$$ LANGUAGE sql STABLE
SET search_path = public, pg_temp;
-- +goose StatementEnd

-- ---------------------------------------------------------------------------
-- Type tree seeds
--
--   entity
--   ├── legal_entity (abstract party)
--   │   ├── natural_person
--   │   └── organization
--   ├── principal (abstract authenticatable root)
--   │   ├── user             (type only; the users table belongs to mod-users)
--   │   ├── service_account
--   │   └── system_actor
--   ├── profile              (the only authority subject)
--   └── app                  (seeded further down, after the type-entity trigger)
--   type                     (sentinel second root; see "Type entities")
--
-- types.id values follow insertion order and are not a contract: every
-- reference resolves a type by slug.
-- ---------------------------------------------------------------------------

-- Seed: abstract root type 'entity'. Every object in the system is an Entity.
INSERT INTO types (slug, parent_id, concrete, name, description)
VALUES (
  'entity',
  NULL,
  false,
  'Entity',
  'Abstract root type. Every object in the system is an Entity.'
);

-- Seed: abstract type 'legal_entity', child of 'entity'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'entity') THEN
    RAISE EXCEPTION 'seed for legal_entity requires parent slug ''entity'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'legal_entity',
  id,
  false,
  'Legal Entity',
  'Abstract party: an entity with legal standing (natural persons and organizations).'
FROM types WHERE slug = 'entity';

-- Seed: concrete type 'natural_person', child of 'legal_entity'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'legal_entity') THEN
    RAISE EXCEPTION 'seed for natural_person requires parent slug ''legal_entity'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'natural_person',
  id,
  true,
  'Natural Person',
  'A human individual with legal standing.'
FROM types WHERE slug = 'legal_entity';

-- Seed: concrete type 'organization', child of 'legal_entity'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'legal_entity') THEN
    RAISE EXCEPTION 'seed for organization requires parent slug ''legal_entity'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'organization',
  id,
  true,
  'Organization',
  'A legally independent body; its legal form is recorded in organizations.legal_form.'
FROM types WHERE slug = 'legal_entity';

-- Seed: abstract type 'principal', child of 'entity'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'entity') THEN
    RAISE EXCEPTION 'seed for principal requires parent slug ''entity'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'principal',
  id,
  false,
  'Principal',
  'Abstract authenticatable root: users, service accounts and system actors.'
FROM types WHERE slug = 'entity';

-- Seed: concrete type 'user', child of 'principal'. mod-core seeds the type
-- because its own invariants (owner domain, self-owner default, party-profile
-- holder, ownership subject) name it; the users table and the user-only
-- invariants belong to mod-users.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'principal') THEN
    RAISE EXCEPTION 'seed for user requires parent slug ''principal'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'user',
  id,
  true,
  'User',
  'A human principal.'
FROM types WHERE slug = 'principal';

-- Seed: concrete type 'service_account', child of 'principal'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'principal') THEN
    RAISE EXCEPTION 'seed for service_account requires parent slug ''principal'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'service_account',
  id,
  true,
  'Service Account',
  'A non-human principal used by automated services and integrations.'
FROM types WHERE slug = 'principal';

-- Seed: concrete type 'system_actor', child of 'principal'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'principal') THEN
    RAISE EXCEPTION 'seed for system_actor requires parent slug ''principal'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'system_actor',
  id,
  true,
  'System Actor',
  'A platform-seeded principal with no credentials and no sessions (e.g. the anonymous actor). Trusted code acts through its profile; it never owns entities.'
FROM types WHERE slug = 'principal';

-- Seed: concrete type 'profile', child of 'entity'.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'entity') THEN
    RAISE EXCEPTION 'seed for profile requires parent slug ''entity'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'profile',
  id,
  true,
  'Profile',
  'The authority subject: a principal acting personally (personal profile) or for a party (party profile).'
FROM types WHERE slug = 'entity';

-- pgcrypto is the single Postgres-specific dependency; provides gen_random_uuid().
CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE entities (
  id                    BIGSERIAL PRIMARY KEY,
  uuid                  UUID UNIQUE NOT NULL DEFAULT gen_random_uuid(),
  fundamental_type_id   BIGINT NOT NULL REFERENCES types(id),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at           TIMESTAMPTZ
);

CREATE INDEX entities_fundamental_type_id_idx ON entities(fundamental_type_id);
CREATE INDEX entities_archived_at_idx ON entities(archived_at) WHERE archived_at IS NOT NULL;

-- Enforce that fundamental_type_id must reference a concrete type.
-- +goose StatementBegin
CREATE FUNCTION entities_check_concrete_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_concrete   BOOLEAN;
  v_deprecated TIMESTAMPTZ;
  v_slug       TEXT;
BEGIN
  SELECT concrete, deprecated_at, slug INTO v_concrete, v_deprecated, v_slug
    FROM public.types WHERE id = NEW.fundamental_type_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'entities: fundamental_type_id % does not reference a known type', NEW.fundamental_type_id;
  END IF;
  IF NOT v_concrete THEN
    RAISE EXCEPTION 'entities: fundamental_type_id must reference a concrete type; % is abstract', NEW.fundamental_type_id;
  END IF;
  -- Creating an entity of a deprecated type is rejected, INSERT only: a no-op
  -- UPDATE OF fundamental_type_id on an existing row of a since-deprecated type
  -- must keep working (real changes are blocked by entities_immutable_type).
  -- SQLSTATE 'MF001' is a stable contract; Go callers match it via
  -- types.IsDeprecatedTypeError (api/types/deprecated.go).
  IF TG_OP = 'INSERT' AND v_deprecated IS NOT NULL THEN
    RAISE EXCEPTION 'entities: type % is deprecated; new entities of it cannot be created', v_slug
      USING ERRCODE = 'MF001';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- Both triggers below are scoped to fundamental_type_id changes only.
-- The concrete-check validates that the (possibly unchanged) new value references a concrete type.
-- The immutable-check raises if the value actually changed (i.e., the column was modified).
CREATE TRIGGER entities_fundamental_type_concrete_check
  BEFORE INSERT OR UPDATE OF fundamental_type_id ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_check_concrete_type();

-- Enforce that fundamental_type_id is immutable after insert.
-- +goose StatementBegin
CREATE FUNCTION entities_immutable_type() RETURNS TRIGGER AS $$
BEGIN
  IF OLD.fundamental_type_id IS DISTINCT FROM NEW.fundamental_type_id THEN
    RAISE EXCEPTION 'entities: fundamental_type_id is immutable after insert';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER entities_fundamental_type_immutable
  BEFORE UPDATE OF fundamental_type_id ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_immutable_type();

CREATE TRIGGER entities_set_updated_at
  BEFORE UPDATE ON entities
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- Type entities
--
-- Every row of types is represented by exactly one entity whose fundamental
-- type is the sentinel type 'type'. grants.target_id and
-- authz_target_group_members.member_id can therefore point at a type. The
-- sentinel's own entity is of type 'type' (self-referential).
--
-- This lives here, not next to the types table, because the entities table
-- does not exist until above. The sentinel is inserted after the type-tree
-- seeds; no code depends on the resulting types.id values.
-- ---------------------------------------------------------------------------

-- 1. FK for types.entity_id (the column is declared on the types table). No
--    ON DELETE action: neither table is ever hard-deleted from.
ALTER TABLE types
  ADD CONSTRAINT types_entity_id_fkey
  FOREIGN KEY (entity_id) REFERENCES entities(id);

-- 2. The sentinel. It is a second root next to 'entity', not a child of it, so
--    type entities do not satisfy type_is_or_descends_from(..., 'entity').
--    Inserted before the creation trigger exists; its entity is created by the
--    seeding step below.
INSERT INTO types (slug, parent_id, concrete, name, description)
VALUES (
  'type',
  NULL,
  true,
  'Type',
  'Sentinel root type. Every type is represented by exactly one entity of this type, including this type itself.'
);

-- 3. The type-entity creation routine, shared by the AFTER INSERT trigger and
--    the seeding step below.
--
--    SECURITY DEFINER: in managed mode a module owner role registers types
--    with INSERT INTO types but holds only SELECT, REFERENCES on entities, so
--    an invoker-rights routine would fail with "permission denied". The
--    search_path is pinned so the unqualified names below cannot be hijacked.
--    It inserts into entities directly, never through core_create_entity,
--    because a managed app may shadow that function in its private schema.
-- +goose StatementBegin
CREATE FUNCTION types_create_entity_for(p_type_id BIGINT) RETURNS BIGINT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
  v_sentinel_id BIGINT;
  v_entity_id   BIGINT;
BEGIN
  SELECT id INTO v_sentinel_id FROM public.types WHERE slug = 'type';
  IF NOT FOUND THEN
    RAISE EXCEPTION 'types: sentinel type ''type'' is not registered';
  END IF;

  INSERT INTO public.entities (fundamental_type_id)
  VALUES (v_sentinel_id)
  RETURNING id INTO v_entity_id;

  UPDATE public.types
     SET entity_id = v_entity_id
   WHERE id = p_type_id AND entity_id IS NULL;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'types: type % does not exist or already has an entity', p_type_id;
  END IF;

  RETURN v_entity_id;
END;
$$;
-- +goose StatementEnd

-- Not a trigger function, so it must not be callable by arbitrary roles.
REVOKE EXECUTE ON FUNCTION types_create_entity_for(BIGINT) FROM PUBLIC;

-- 4. Create entities for every type that predates the trigger (the type-tree
--    seeds above and the sentinel), in types.id order.
-- +goose StatementBegin
DO $$
DECLARE
  r RECORD;
BEGIN
  FOR r IN SELECT id FROM types WHERE entity_id IS NULL ORDER BY id LOOP
    PERFORM types_create_entity_for(r.id);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Search path and definer notes for the type-entity section below, and for
-- every other function in this file. `public` is hard-coded: it is the pinned
-- search_path (`public, pg_temp`) and the schema qualifier on every relation
-- these functions touch, so a temporary table or a same-named relation or
-- function in another schema cannot shadow `types`, `entities`, `profiles` or
-- `type_is_or_descends_from`.
--
-- Rule: every invoker-rights function that reads a mod-core relation, or calls
-- another mod-core function, is pinned to `public, pg_temp` and qualifies each
-- reference with `public.`. That covers:
--   * guards and checks: types_reject_mutation, entities_check_concrete_type,
--     entities_reject_type_entity_archive, entities_owner_default_self,
--     entities_check_owner_domain and profiles_check_invariants;
--   * the subtype type-check triggers: legal_entities_check_type,
--     natural_persons_check_type, organizations_check_type,
--     apps_check_type, principals_check_type, service_accounts_check_type,
--     system_actors_check_type and profiles_check_type;
--   * the read-only helpers (all STABLE): type_is_or_descends_from,
--     is_profile, profile_ownership_subject_for, profile_ownership_subject,
--     profile_own_subject and core_is_operator_profile;
--   * core_claim_operator_party, the one invoker-rights writer outside the
--     entity-write seam.
--
-- SECURITY DEFINER functions, each also pinned and qualified:
--   * the type-entity creation routine and trigger (types_create_entity_for,
--     types_create_entity_trigger), because a managed module owner role that
--     registers a type cannot write entities;
--   * the deferred commit-time checks (types_check_entity_id_set,
--     entities_check_type_entity_referenced, principals_check_machine_profile,
--     profiles_check_machine_holder_on_delete),
--     because they fire at commit as the session role, which in managed mode
--     may lack SELECT on public.types or public.profiles;
--   * core_ensure_system_actor, so any module's migrations can create a system
--     actor without write access to mod-core's tables.
-- The EXECUTE grant of the trigger and creation routines is revoked from
-- PUBLIC (triggers do not need EXECUTE at fire time). core_ensure_system_actor
-- is revoked from PUBLIC too, like the other creation routines: it mints an
-- operator-trusted identity, so EXECUTE is held only by the function owner (the
-- migration-running role) and by the managed mod_<module>_owner roles of
-- modules whose migrations seed system actors (see its definition).
--
-- Deliberately excluded from the rule:
--   * core_create_entity, core_archive_entity and core_unarchive_entity: they
--     are the managed-mode name-shadowing seam (a managed app's schema supplies
--     a same-named function ahead of `public`), and a temp shadow only
--     redirects the caller's own write.
--   * set_updated_at, entities_immutable_type, entities_immutable_owner,
--     entities_immutable_created_by and platform_settings_guard: they reference
--     no relation or function.
--   * the accessible_*_ids_for_actor stubs: they are replaced at runtime by
--     the applied access-function generator, which qualifies them itself.

-- 5. AFTER INSERT trigger: a type's entity is created by the type's own
--    insert. AFTER, not BEFORE: a BEFORE INSERT row trigger fires even when
--    INSERT ... ON CONFLICT (slug) DO NOTHING then skips the row, which would
--    orphan an entity. An AFTER row trigger fires only for inserted rows.
--
--    The trigger function is itself SECURITY DEFINER (it is the one the
--    inserting role reaches, and that role has no EXECUTE on the routine).
-- +goose StatementBegin
CREATE FUNCTION types_create_entity_trigger() RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
  IF NEW.entity_id IS NOT NULL THEN
    RAISE EXCEPTION 'types.entity_id is assigned by the creation trigger; callers may not supply it';
  END IF;
  PERFORM public.types_create_entity_for(NEW.id);
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER types_create_entity
  AFTER INSERT ON types
  FOR EACH ROW EXECUTE FUNCTION types_create_entity_trigger();

REVOKE EXECUTE ON FUNCTION types_create_entity_trigger() FROM PUBLIC;

-- 6. Deferred commit-time invariants (bidirectional pairing).
--
--    (a) every types row has a non-NULL entity_id. The trigger's NEW is the
--        pre-update snapshot (entity_id still NULL), so re-select by id.
-- +goose StatementBegin
CREATE FUNCTION types_check_entity_id_set() RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM public.types WHERE id = NEW.id AND entity_id IS NOT NULL) THEN
    RAISE EXCEPTION 'types: type % has no entity at commit', NEW.id;
  END IF;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER types_entity_id_required
  AFTER INSERT ON types
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION types_check_entity_id_set();

REVOKE EXECUTE ON FUNCTION types_check_entity_id_set() FROM PUBLIC;

--    (b) every entity of the sentinel type is referenced by a types.entity_id.
--        This rejects sentinel-typed entities created by anything other than
--        types_create_entity_for.
-- +goose StatementBegin
CREATE FUNCTION entities_check_type_entity_referenced() RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM public.types s WHERE s.slug = 'type' AND s.id = NEW.fundamental_type_id)
     AND NOT EXISTS (SELECT 1 FROM public.types t WHERE t.entity_id = NEW.id)
  THEN
    RAISE EXCEPTION 'entities: entity % has the sentinel type ''type'' but represents no type', NEW.id;
  END IF;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER entities_type_entity_referenced
  AFTER INSERT ON entities
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION entities_check_type_entity_referenced();

REVOKE EXECUTE ON FUNCTION entities_check_type_entity_referenced() FROM PUBLIC;

-- 7. Archive guard: types are append-only and deprecation is their only
--    lifecycle, so their entities may never be archived. BEFORE UPDATE OF
--    archived_at, like the other immutability guards in this file. Row
--    triggers for one event fire in alphabetical name order (see the note on
--    the entity ownership triggers below); this guard only raises, so its
--    position relative to the others is not load-bearing.
-- +goose StatementBegin
CREATE FUNCTION entities_reject_type_entity_archive() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
BEGIN
  IF OLD.archived_at IS NULL
     AND NEW.archived_at IS NOT NULL
     AND EXISTS (SELECT 1 FROM public.types s WHERE s.slug = 'type' AND s.id = NEW.fundamental_type_id)
  THEN
    RAISE EXCEPTION 'entities: type entities cannot be archived';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER entities_type_entity_no_archive
  BEFORE UPDATE OF archived_at ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_reject_type_entity_archive();

-- legal_entities is a pure FK-anchor table: no kind, no display_name, no
-- synthetic id, no timestamps (those live on entities). Any entity whose
-- fundamental type descends from 'legal_entity' may have a row here. A legal
-- entity is a party: it may own entities and be represented by party profiles.
CREATE TABLE legal_entities (
  entity_id BIGINT PRIMARY KEY REFERENCES entities(id) ON DELETE RESTRICT
);

-- Enforce that only entities whose fundamental type descends from 'legal_entity'
-- may be inserted into this table.
-- +goose StatementBegin
CREATE FUNCTION legal_entities_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'legal_entities: entity_id % does not reference a known entity', NEW.entity_id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'legal_entity') THEN
    RAISE EXCEPTION 'legal_entities: entity % fundamental type does not descend from legal_entity', NEW.entity_id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER legal_entities_type_check
  BEFORE INSERT ON legal_entities
  FOR EACH ROW EXECUTE FUNCTION legal_entities_check_type();

CREATE TABLE natural_persons (
  id          BIGSERIAL PRIMARY KEY,
  entity_id   BIGINT NOT NULL UNIQUE REFERENCES legal_entities(entity_id) ON DELETE RESTRICT,
  given_name  TEXT,
  family_name TEXT,
  -- ssn holds an AES-256-GCM blob (version || nonce || ciphertext || tag)
  -- produced by the application. NULL means no SSN is recorded. The
  -- database never sees plaintext.
  ssn         BYTEA,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Consumers should prefer joining through entity_id rather than the synthetic id.

-- Enforce that the entity's fundamental type is exactly 'natural_person'.
-- +goose StatementBegin
CREATE FUNCTION natural_persons_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'natural_persons: entity_id % does not reference a known entity', NEW.entity_id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'natural_person') THEN
    RAISE EXCEPTION 'natural_persons: entity % fundamental type is not natural_person', NEW.entity_id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER natural_persons_type_check
  BEFORE INSERT ON natural_persons
  FOR EACH ROW EXECUTE FUNCTION natural_persons_check_type();

CREATE TRIGGER natural_persons_set_updated_at
  BEFORE UPDATE ON natural_persons
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- organizations: one concrete type for every legally independent body. The
-- legal form is a column rather than a subtype because fundamental_type_id is
-- immutable and bodies change form; the CHECK list is the restriction to
-- legally independent bodies (sole proprietorships are the natural person).
-- legal_form has no default: it must be chosen deliberately.
CREATE TABLE organizations (
  entity_id           BIGINT PRIMARY KEY REFERENCES legal_entities(entity_id) ON DELETE RESTRICT,
  legal_name          TEXT NOT NULL,
  legal_form          TEXT NOT NULL CHECK (legal_form IN ('corporation', 'llc', 'partnership', 'nonprofit', 'public_body', 'trust')),
  jurisdiction        TEXT,
  registration_number TEXT,
  -- tax_id holds an AES-256-GCM blob (version || nonce || ciphertext || tag)
  -- produced by the application, the same envelope as natural_persons.ssn.
  -- NULL means no tax id is recorded. The database never sees plaintext.
  tax_id              BYTEA,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Enforce that the entity's fundamental type descends from 'organization'.
-- +goose StatementBegin
CREATE FUNCTION organizations_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'organizations: entity_id % does not reference a known entity', NEW.entity_id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'organization') THEN
    RAISE EXCEPTION 'organizations: entity % fundamental type is not organization', NEW.entity_id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER organizations_type_check
  BEFORE INSERT ON organizations
  FOR EACH ROW EXECUTE FUNCTION organizations_check_type();

CREATE TRIGGER organizations_set_updated_at
  BEFORE UPDATE ON organizations
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- Entity ownership
--
-- Owner domain (SQLSTATE MF003): entities.owner_id is NULL, a `user`, or a
-- `legal_entity`. Profiles, service accounts, system actors, apps, groups,
-- type entities and every domain type are outside the domain, so they never
-- own anything. A service account's owner is non-NULL and not itself. A
-- profile's owner is its ownership subject (checked on profiles, below).
-- owner_id is immutable after insert.
--
-- BEFORE row triggers on entities, in firing order. Postgres fires same-event
-- row triggers in alphabetical trigger-name order, and the names below are
-- chosen for it:
--
--   INSERT:
--     1. entities_fundamental_type_concrete_check  type is known and concrete
--     2. entities_owner_self_default               user: NULL owner -> NEW.id
--     3. entities_owner_within_domain              owner domain (MF003)
--   UPDATE OF owner_id:
--     1. entities_owner_immutable                  rejects any change
--     2. entities_owner_within_domain              backstop
--   UPDATE OF created_by_profile_id:
--     entities_created_by_immutable                rejects any change
--
-- The self-default must run before the domain check so that a defaulted
-- self-owner is judged by the domain rule ('...self_default' <
-- '...within_domain'). The concrete-type check runs first ('...f...' <
-- '...o...'), so the other two see a validated fundamental_type_id.
-- ---------------------------------------------------------------------------

-- 1. Nullable, self-referential ownership column.
--    No ON DELETE clause (default NO ACTION); entities are soft-deleted via
--    archived_at, so there is no hard-DELETE path for the RI action to guard.
ALTER TABLE entities
  ADD COLUMN owner_id BIGINT REFERENCES entities(id);

-- Supports the own arm (e.owner_id = profile_own_subject(actor)) and the
-- owned-scope arm (g.target_id = e.owner_id, optionally narrowed by type).
CREATE INDEX entities_owner_id_fundamental_type_id_idx
  ON entities(owner_id, fundamental_type_id) WHERE owner_id IS NOT NULL;

-- 2. "Owns itself" defaulting, for users only: a bring-your-own user owns
--    itself, and only a trigger can see NEW.id. Natural persons, service
--    accounts and every other type are never defaulted. Fires BEFORE INSERT
--    only. NEW.id is already populated here: the BIGSERIAL DEFAULT nextval()
--    is evaluated when the candidate tuple is formed, before row-level BEFORE
--    INSERT triggers run.
-- +goose StatementBegin
CREATE FUNCTION entities_owner_default_self() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
BEGIN
  IF NEW.owner_id IS NULL
     AND public.type_is_or_descends_from(NEW.fundamental_type_id, 'user')
  THEN
    NEW.owner_id := NEW.id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER entities_owner_self_default
  BEFORE INSERT ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_owner_default_self();

-- 3. Owner domain. A self-reference (owner_id = NEW.id) is judged by
--    NEW.fundamental_type_id, because the row being inserted is not yet
--    visible to a lookup. An owner_id that names no entity is left to the
--    entities_owner_id_fkey foreign key, which reports it precisely.
--
--    SQLSTATE 'MF003' is a stable contract; Go callers match it via
--    types.IsOwnerDomainError (api/types).
-- +goose StatementBegin
CREATE FUNCTION entities_check_owner_domain() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_owner_type_id BIGINT;
BEGIN
  IF NEW.owner_id IS NOT NULL THEN
    IF NEW.owner_id = NEW.id THEN
      v_owner_type_id := NEW.fundamental_type_id;
    ELSE
      SELECT fundamental_type_id INTO v_owner_type_id
        FROM public.entities WHERE id = NEW.owner_id;
    END IF;
    IF v_owner_type_id IS NOT NULL
       AND NOT public.type_is_or_descends_from(v_owner_type_id, 'user')
       AND NOT public.type_is_or_descends_from(v_owner_type_id, 'legal_entity')
    THEN
      RAISE EXCEPTION 'entities: owner % of entity % is outside the owner domain (owner must be a user or a legal_entity)', NEW.owner_id, NEW.id
        USING ERRCODE = 'MF003';
    END IF;
  END IF;
  IF public.type_is_or_descends_from(NEW.fundamental_type_id, 'service_account')
     AND (NEW.owner_id IS NULL OR NEW.owner_id = NEW.id)
  THEN
    RAISE EXCEPTION 'entities: service account % must have an owner other than itself', NEW.id
      USING ERRCODE = 'MF003';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER entities_owner_within_domain
  BEFORE INSERT OR UPDATE OF owner_id, fundamental_type_id ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_check_owner_domain();

-- 4. Immutability guard. BEFORE UPDATE OF owner_id
--    mirrors the existing entities_fundamental_type_immutable pattern above:
--    it only fires when owner_id is named in the UPDATE's SET list, and uses
--    IS DISTINCT FROM so a no-op re-set of the same value is allowed.
-- +goose StatementBegin
CREATE FUNCTION entities_immutable_owner() RETURNS TRIGGER AS $$
BEGIN
  IF OLD.owner_id IS DISTINCT FROM NEW.owner_id THEN
    RAISE EXCEPTION 'entities: owner_id is immutable after insert';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER entities_owner_immutable
  BEFORE UPDATE OF owner_id ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_immutable_owner();

-- apps is a pure FK-anchor table, keyed on entities.id (per the change
-- request: apps.id becomes a FK to entities.id, not a separate surrogate
-- key). No uuid, no timestamps, no archived_at: those all live on entities
-- (see the entities table above). The app's UUID is entities.uuid; archival is
-- entities.archived_at.
--
-- apps has mutable domain columns (slug, name, invite_only), like
-- organizations and service_accounts and unlike legal_entities, so it carries
-- its own updated_at and set_updated_at trigger: entities.updated_at only
-- changes on writes to the entities table itself, which an app edit never
-- touches.
--
-- invite_only: when true, starting a session for the app requires a `login`
-- grant on the app entity (enforced by mod-users). Apps are open by default.
CREATE TABLE apps (
  id          BIGINT PRIMARY KEY REFERENCES entities(id) ON DELETE RESTRICT,
  slug        TEXT NOT NULL UNIQUE,
  name        TEXT NOT NULL,
  invite_only BOOLEAN NOT NULL DEFAULT false,
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Enforce that only entities whose fundamental type descends from 'app'
-- may be inserted into this table.
-- +goose StatementBegin
CREATE FUNCTION apps_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'apps: id % does not reference a known entity', NEW.id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'app') THEN
    RAISE EXCEPTION 'apps: entity % fundamental type does not descend from app', NEW.id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER apps_type_check
  BEFORE INSERT ON apps
  FOR EACH ROW EXECUTE FUNCTION apps_check_type();

CREATE TRIGGER apps_set_updated_at
  BEFORE UPDATE ON apps
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ---------------------------------------------------------------------------
-- Principals
--
-- A principal is an authenticatable entity: a user (mod-users' users table),
-- a service account or a system actor. Every principal row anchors the
-- subtype tables below and is the holder of profiles. disabled_at is the kill
-- switch: mod-users writes it, and liveness disables every profile of the
-- principal on the next request.
-- ---------------------------------------------------------------------------
CREATE TABLE principals (
  entity_id       BIGINT PRIMARY KEY REFERENCES entities(id) ON DELETE RESTRICT,
  disabled_at     TIMESTAMPTZ,
  disabled_reason TEXT,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Enforce that only entities whose fundamental type descends from 'principal'
-- may be inserted into this table.
-- +goose StatementBegin
CREATE FUNCTION principals_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'principals: entity_id % does not reference a known entity', NEW.entity_id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'principal') THEN
    RAISE EXCEPTION 'principals: entity % fundamental type does not descend from principal', NEW.entity_id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER principals_type_check
  BEFORE INSERT ON principals
  FOR EACH ROW EXECUTE FUNCTION principals_check_type();

CREATE TRIGGER principals_set_updated_at
  BEFORE UPDATE ON principals
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- service_accounts: the generic machine principal. Keyed by entity_id (no
-- synthetic id). Descendant types (e.g. app-mfmanager's app_service_identity)
-- also have their row here. app_id optionally names the app whose backend
-- acts through the account. The owner rule (non-NULL, not itself, in the
-- owner domain) is enforced on entities by entities_owner_within_domain.
CREATE TABLE service_accounts (
  entity_id   BIGINT PRIMARY KEY REFERENCES principals(entity_id) ON DELETE RESTRICT,
  label       TEXT NOT NULL,
  app_id      BIGINT REFERENCES apps(id) ON DELETE RESTRICT,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Enforce that the entity's fundamental type descends from 'service_account'.
-- +goose StatementBegin
CREATE FUNCTION service_accounts_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'service_accounts: entity_id % does not reference a known entity', NEW.entity_id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'service_account') THEN
    RAISE EXCEPTION 'service_accounts: entity % fundamental type is not service_account', NEW.entity_id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER service_accounts_type_check
  BEFORE INSERT ON service_accounts
  FOR EACH ROW EXECUTE FUNCTION service_accounts_check_type();

CREATE TRIGGER service_accounts_set_updated_at
  BEFORE UPDATE ON service_accounts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- system_actors: principals with no credentials and no sessions; trusted code
-- places their profile on the request context directly. Rows are created only
-- by core_ensure_system_actor (below), which also creates the principal and
-- the personal profile. The slug is lower_snake_case segments, optionally
-- dotted (e.g. 'anonymous', 'billing.paddle_sync'). No updated_at: rows are
-- never updated after insert.
CREATE TABLE system_actors (
  entity_id  BIGINT PRIMARY KEY REFERENCES principals(entity_id) ON DELETE RESTRICT,
  slug       TEXT UNIQUE NOT NULL CHECK (slug ~ '^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$'),
  name       TEXT NOT NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Enforce that the entity's fundamental type descends from 'system_actor'.
-- +goose StatementBegin
CREATE FUNCTION system_actors_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'system_actors: entity_id % does not reference a known entity', NEW.entity_id;
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'system_actor') THEN
    RAISE EXCEPTION 'system_actors: entity % fundamental type is not system_actor', NEW.entity_id;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER system_actors_type_check
  BEFORE INSERT ON system_actors
  FOR EACH ROW EXECUTE FUNCTION system_actors_check_type();

-- ---------------------------------------------------------------------------
-- Profiles
--
-- A profile is the only authority subject: grants are held by profiles, and
-- every request acts as one. It is the pair (holder principal, represented
-- party) plus a lifecycle. party_id NULL is the holder's personal profile.
--
-- Database invariants (SQLSTATE MF004 unless stated; Go callers match it via
-- types.IsProfileInvariantError, api/types):
--   1. the entity descends from 'profile' (profiles_type_check);
--   2. holder_id and party_id are immutable;
--   3. a party profile's holder is a `user`;
--   4. a personal profile's status is 'active' or 'suspended';
--   5. status transitions: invited -> active | ended, active <-> suspended,
--      active | suspended -> ended; 'ended' is terminal; ended_at is set
--      exactly when status is 'ended', and once ended, ended_at and end_reason
--      are frozen;
--   6. the profile entity's owner_id is the ownership subject of the new row
--      (MF003);
--   7. a service account or system actor has exactly one profile, its
--      personal one, at commit (deferred triggers on principals INSERT and on
--      profiles DELETE).
-- 2 to 6 are profiles_validate_invariants; uniqueness is the two partial
-- unique indexes (standard 23505, index names are part of the contract).
-- ---------------------------------------------------------------------------
CREATE TABLE profiles (
  entity_id             BIGINT PRIMARY KEY REFERENCES entities(id) ON DELETE RESTRICT,
  holder_id             BIGINT NOT NULL REFERENCES principals(entity_id) ON DELETE RESTRICT,
  party_id              BIGINT REFERENCES legal_entities(entity_id) ON DELETE RESTRICT,
  status                TEXT NOT NULL CHECK (status IN ('invited', 'active', 'suspended', 'ended')),
  source                TEXT NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'idp_jit', 'scim')),
  invited_by_profile_id BIGINT REFERENCES profiles(entity_id) ON DELETE RESTRICT,
  -- Set when the profile first becomes active (service layer).
  started_at            TIMESTAMPTZ,
  -- Set exactly when status is 'ended' (invariant 5).
  ended_at              TIMESTAMPTZ,
  end_reason            TEXT,
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- One personal profile per holder.
CREATE UNIQUE INDEX profiles_one_personal_per_holder
  ON profiles(holder_id) WHERE party_id IS NULL;

-- One non-ended profile per (holder, party). 'ended' is terminal, so
-- rejoining a party creates a new row.
CREATE UNIQUE INDEX profiles_one_open_per_holder_party
  ON profiles(holder_id, party_id) WHERE status <> 'ended';

-- The partial unique indexes above do not serve "every profile of a holder"
-- (ended profiles included) or the principals foreign-key check.
CREATE INDEX profiles_holder_id_idx ON profiles(holder_id);

CREATE INDEX profiles_party_id_idx ON profiles(party_id) WHERE party_id IS NOT NULL;

-- Invariant 1. Raises MF004 rather than the plain exception of the other
-- type checks, because the type check is part of the profile invariant
-- contract.
-- +goose StatementBegin
CREATE FUNCTION profiles_check_type() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'profiles: entity_id % does not reference a known entity', NEW.entity_id
      USING ERRCODE = 'MF004';
  END IF;
  IF NOT public.type_is_or_descends_from(v_type_id, 'profile') THEN
    RAISE EXCEPTION 'profiles: entity % fundamental type does not descend from profile', NEW.entity_id
      USING ERRCODE = 'MF004';
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER profiles_type_check
  BEFORE INSERT ON profiles
  FOR EACH ROW EXECUTE FUNCTION profiles_check_type();

CREATE TRIGGER profiles_set_updated_at
  BEFORE UPDATE ON profiles
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Profile read helpers. All STABLE, invoker-rights, pinned and qualified (see
-- the search-path rule above).

-- is_profile(p_entity_id): true iff a profiles row exists for the id. The
-- single "actor-capable" definition (mod-authz's grant-actor and
-- actor-group-member triggers, mod-workflows, mod-users).
-- +goose StatementBegin
CREATE FUNCTION is_profile(p_entity_id BIGINT) RETURNS BOOLEAN
LANGUAGE sql STABLE
SET search_path = public, pg_temp
AS $$
  SELECT EXISTS (SELECT 1 FROM public.profiles WHERE entity_id = p_entity_id);
$$;
-- +goose StatementEnd

-- profile_ownership_subject_for(p_holder_id, p_party_id): the ownership
-- subject of a (holder, party) pair. Party profile: the party. Personal
-- profile of a `user`: the holder. Personal profile of a `service_account`:
-- the service account's owner. Anything else (a system actor): NULL.
-- Shared by profile_ownership_subject and profiles_check_invariants, which
-- must judge a row before it is visible.
-- +goose StatementBegin
CREATE FUNCTION profile_ownership_subject_for(p_holder_id BIGINT, p_party_id BIGINT) RETURNS BIGINT
LANGUAGE sql STABLE
SET search_path = public, pg_temp
AS $$
  SELECT CASE
    WHEN p_party_id IS NOT NULL THEN p_party_id
    ELSE (
      SELECT CASE
        WHEN public.type_is_or_descends_from(h.fundamental_type_id, 'user') THEN h.id
        WHEN public.type_is_or_descends_from(h.fundamental_type_id, 'service_account') THEN h.owner_id
      END
        FROM public.entities h
       WHERE h.id = p_holder_id
    )
  END;
$$;
-- +goose StatementEnd

-- profile_ownership_subject(p_profile_id): the owner an entity created by
-- this profile receives by default. Raises MF004 when the id is not a profile.
-- Under impersonation the caller passes the impersonated (target) profile.
-- +goose StatementBegin
CREATE FUNCTION profile_ownership_subject(p_profile_id BIGINT) RETURNS BIGINT
LANGUAGE plpgsql STABLE
SET search_path = public, pg_temp
AS $$
DECLARE
  v_holder_id BIGINT;
  v_party_id  BIGINT;
BEGIN
  SELECT holder_id, party_id INTO v_holder_id, v_party_id
    FROM public.profiles WHERE entity_id = p_profile_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'profile_ownership_subject: entity % is not a profile', p_profile_id
      USING ERRCODE = 'MF004';
  END IF;
  RETURN public.profile_ownership_subject_for(v_holder_id, v_party_id);
END;
$$;
-- +goose StatementEnd

-- profile_own_subject(p_profile_id): the holder when the profile is a
-- personal profile held by a `user`; NULL otherwise (party profiles, service
-- accounts, system actors, non-profiles). Feeds the authorization own arm
-- (e.owner_id = profile_own_subject(actor)).
-- +goose StatementBegin
CREATE FUNCTION profile_own_subject(p_profile_id BIGINT) RETURNS BIGINT
LANGUAGE sql STABLE
SET search_path = public, pg_temp
AS $$
  SELECT p.holder_id
    FROM public.profiles p
    JOIN public.entities h ON h.id = p.holder_id
   WHERE p.entity_id = p_profile_id
     AND p.party_id IS NULL
     AND public.type_is_or_descends_from(h.fundamental_type_id, 'user');
$$;
-- +goose StatementEnd

-- Invariants 2 to 6. One function for INSERT and UPDATE so that every write
-- is judged, whichever columns the UPDATE names. The trigger name sorts after
-- profiles_type_check ('...type...' < '...validate...'), so on INSERT the
-- entity's type is already validated when this runs.
-- +goose StatementBegin
CREATE FUNCTION profiles_check_invariants() RETURNS TRIGGER
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_holder_type_id BIGINT;
  v_owner_id       BIGINT;
  v_subject_id     BIGINT;
BEGIN
  IF TG_OP = 'UPDATE' THEN
    -- 2. holder and party are immutable.
    IF OLD.holder_id IS DISTINCT FROM NEW.holder_id
       OR OLD.party_id IS DISTINCT FROM NEW.party_id
    THEN
      RAISE EXCEPTION 'profiles: holder_id and party_id are immutable (profile %)', NEW.entity_id
        USING ERRCODE = 'MF004';
    END IF;
    -- 5. the status transition graph; 'ended' is terminal.
    IF OLD.status IS DISTINCT FROM NEW.status
       AND (OLD.status, NEW.status) NOT IN (
         ('invited', 'active'),
         ('invited', 'ended'),
         ('active', 'suspended'),
         ('suspended', 'active'),
         ('active', 'ended'),
         ('suspended', 'ended')
       )
    THEN
      RAISE EXCEPTION 'profiles: illegal status transition % -> % (profile %)', OLD.status, NEW.status, NEW.entity_id
        USING ERRCODE = 'MF004';
    END IF;
  END IF;

  -- 4. a personal profile is only ever active or suspended.
  IF NEW.party_id IS NULL AND NEW.status NOT IN ('active', 'suspended') THEN
    RAISE EXCEPTION 'profiles: a personal profile must be active or suspended, not % (profile %)', NEW.status, NEW.entity_id
      USING ERRCODE = 'MF004';
  END IF;

  -- 5. once a profile is ended, ended_at and end_reason are frozen.
  IF TG_OP = 'UPDATE' AND OLD.status = 'ended'
     AND (OLD.ended_at IS DISTINCT FROM NEW.ended_at
          OR OLD.end_reason IS DISTINCT FROM NEW.end_reason)
  THEN
    RAISE EXCEPTION 'profiles: ended_at and end_reason cannot change once a profile is ended (profile %)', NEW.entity_id
      USING ERRCODE = 'MF004';
  END IF;

  -- 5. ended_at is set exactly when status is 'ended'.
  IF (NEW.status = 'ended') IS DISTINCT FROM (NEW.ended_at IS NOT NULL) THEN
    RAISE EXCEPTION 'profiles: ended_at must be set exactly when status is ended (profile %)', NEW.entity_id
      USING ERRCODE = 'MF004';
  END IF;

  IF TG_OP = 'INSERT' THEN
    -- 3. a party profile's holder is a user (holder and party are immutable,
    --    so INSERT is the only place this can change).
    IF NEW.party_id IS NOT NULL THEN
      SELECT fundamental_type_id INTO v_holder_type_id
        FROM public.entities WHERE id = NEW.holder_id;
      IF v_holder_type_id IS NULL
         OR NOT public.type_is_or_descends_from(v_holder_type_id, 'user')
      THEN
        RAISE EXCEPTION 'profiles: the holder % of a party profile must be a user', NEW.holder_id
          USING ERRCODE = 'MF004';
      END IF;
    END IF;

    -- 6. the profile entity's owner is the row's ownership subject. The
    --    entities row is already inserted; owner_id is immutable, so the
    --    check holds for the profile's lifetime.
    SELECT owner_id INTO v_owner_id FROM public.entities WHERE id = NEW.entity_id;
    v_subject_id := public.profile_ownership_subject_for(NEW.holder_id, NEW.party_id);
    IF v_owner_id IS DISTINCT FROM v_subject_id THEN
      RAISE EXCEPTION 'profiles: the owner of profile % must be its ownership subject %, not %', NEW.entity_id, v_subject_id, v_owner_id
        USING ERRCODE = 'MF003';
    END IF;
  END IF;

  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER profiles_validate_invariants
  BEFORE INSERT OR UPDATE ON profiles
  FOR EACH ROW EXECUTE FUNCTION profiles_check_invariants();

-- Invariant 7, deferred to commit: a principal whose type descends from
-- 'service_account' or 'system_actor' has exactly one profile, its personal
-- one. Deferred because the principal row is inserted before its profile.
-- Users are not checked: a bring-your-own user has a personal profile and an
-- organization-managed user has none (mod-users' rules).
-- +goose StatementBegin
CREATE FUNCTION principals_check_machine_profile() RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id   BIGINT;
  v_profiles  BIGINT;
  v_personal  BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = NEW.entity_id;
  IF NOT FOUND THEN
    -- The principal row is gone again (deleted in the same transaction).
    RETURN NULL;
  END IF;
  IF public.type_is_or_descends_from(v_type_id, 'service_account')
     OR public.type_is_or_descends_from(v_type_id, 'system_actor')
  THEN
    SELECT count(*), count(*) FILTER (WHERE party_id IS NULL)
      INTO v_profiles, v_personal
      FROM public.profiles WHERE holder_id = NEW.entity_id;
    IF v_profiles <> 1 OR v_personal <> 1 THEN
      RAISE EXCEPTION 'principals: machine principal % must have exactly one profile, its personal profile, at commit (has % profiles, % personal)', NEW.entity_id, v_profiles, v_personal
        USING ERRCODE = 'MF004';
    END IF;
  END IF;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER principals_machine_personal_profile
  AFTER INSERT ON principals
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION principals_check_machine_profile();

REVOKE EXECUTE ON FUNCTION principals_check_machine_profile() FROM PUBLIC;

-- Invariant 7, re-applied on profile DELETE: deleting a machine principal's
-- profile must not leave it without its one personal profile at commit.
-- Deleting the principal's entity, principal and profile together in one
-- transaction still commits (the holder is gone by commit time).
-- +goose StatementBegin
CREATE FUNCTION profiles_check_machine_holder_on_delete() RETURNS TRIGGER
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id   BIGINT;
  v_profiles  BIGINT;
  v_personal  BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = OLD.holder_id;
  IF NOT FOUND OR NOT EXISTS (SELECT 1 FROM public.principals WHERE entity_id = OLD.holder_id) THEN
    -- The holder is gone again (deleted in the same transaction).
    RETURN NULL;
  END IF;
  IF public.type_is_or_descends_from(v_type_id, 'service_account')
     OR public.type_is_or_descends_from(v_type_id, 'system_actor')
  THEN
    SELECT count(*), count(*) FILTER (WHERE party_id IS NULL)
      INTO v_profiles, v_personal
      FROM public.profiles WHERE holder_id = OLD.holder_id;
    IF v_profiles <> 1 OR v_personal <> 1 THEN
      RAISE EXCEPTION 'profiles: machine principal % must have exactly one profile, its personal profile, at commit (has % profiles, % personal)', OLD.holder_id, v_profiles, v_personal
        USING ERRCODE = 'MF004';
    END IF;
  END IF;
  RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER profiles_machine_holder_personal_profile
  AFTER DELETE ON profiles
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION profiles_check_machine_holder_on_delete();

REVOKE EXECUTE ON FUNCTION profiles_check_machine_holder_on_delete() FROM PUBLIC;

-- ---------------------------------------------------------------------------
-- Entity created-by
--
-- entities.created_by_profile_id is the profile that created the row; NULL
-- only for seeded and system rows. Immutable after insert. An immediate,
-- non-deferrable foreign key: a sign-up flow stamps the acting (anonymous
-- system actor's) profile, never the profile being created.
--
-- It is never an authority input: no authorization code (Go or generated
-- SQL) may read it. A "creator arm" would let departed members keep access.
--
-- Added here rather than in CREATE TABLE entities because profiles, which it
-- references, depends on entities.
-- ---------------------------------------------------------------------------
ALTER TABLE entities
  ADD COLUMN created_by_profile_id BIGINT
    REFERENCES profiles(entity_id) ON DELETE RESTRICT NOT DEFERRABLE;

CREATE INDEX entities_created_by_profile_id_idx
  ON entities(created_by_profile_id) WHERE created_by_profile_id IS NOT NULL;

-- Same shape as entities_immutable_owner.
-- +goose StatementBegin
CREATE FUNCTION entities_immutable_created_by() RETURNS TRIGGER AS $$
BEGIN
  IF OLD.created_by_profile_id IS DISTINCT FROM NEW.created_by_profile_id THEN
    RAISE EXCEPTION 'entities: created_by_profile_id is immutable after insert';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER entities_created_by_immutable
  BEFORE UPDATE OF created_by_profile_id ON entities
  FOR EACH ROW EXECUTE FUNCTION entities_immutable_created_by();

-- Seed: concrete type 'app', child of 'entity' (not a principal, never an
-- owner). Its type entity is created by the types_create_entity trigger.
--
-- Placement is load-bearing: this is the first type inserted after the
-- deferred constraint triggers on types and entities exist, so it queues
-- commit-time trigger events on both tables, and ALTER TABLE refuses a table
-- with pending trigger events (SQLSTATE 55006). It must therefore follow the
-- last ALTER TABLE entities above (created_by_profile_id). The apps table
-- itself is created earlier, because service_accounts references it.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM types WHERE slug = 'entity') THEN
    RAISE EXCEPTION 'seed for app requires parent slug ''entity'' to exist';
  END IF;
END $$;
-- +goose StatementEnd

INSERT INTO types (slug, parent_id, concrete, name, description)
SELECT
  'app',
  id,
  true,
  'App',
  'A registered application principal that consumes moduleforge module APIs.'
FROM types WHERE slug = 'entity';

-- ---------------------------------------------------------------------------
-- Entity-write function seam (managed-mode access).
--
-- These SECURITY INVOKER functions wrap the entity-write queries
-- (model/queries/entities.sql). The wrapper itself changes nothing for a
-- standalone deployment: SECURITY INVOKER (the default, so not stated
-- explicitly below) runs the body as the calling role against unqualified,
-- and therefore unchanged-resolution, table names.
--
-- The reason to introduce the wrapper at all is managed mode: MFManager
-- generates a SECURITY DEFINER function of the same name in a managed app's
-- private schema. Because that schema resolves ahead of `public` in the
-- managed app's search path, an unqualified call to e.g. core_create_entity
-- resolves to the platform-owned SECURITY DEFINER body instead of this one
-- -- without the caller (or this function) changing at all. See
-- app-mfmanager/docs/architecture/managed-app-foundation-access.md.
--
-- core_create_entity(type, owner, created_by) is the single entity-create
-- seam: every creation stamps a resolved owner and a creator. Not STRICT:
-- p_owner_id is legitimately NULL (platform content, or a user that
-- entities_owner_self_default fills in) and p_created_by_profile_id is NULL
-- for system rows. STRICT would short-circuit to NULL instead of running the
-- INSERT.
--
-- Defined after entities.created_by_profile_id exists: a SQL-language body is
-- validated at CREATE FUNCTION time.
-- ---------------------------------------------------------------------------

-- +goose StatementBegin
CREATE FUNCTION core_create_entity(p_fundamental_type_id BIGINT, p_owner_id BIGINT, p_created_by_profile_id BIGINT) RETURNS entities
LANGUAGE sql VOLATILE AS $$
    INSERT INTO entities (fundamental_type_id, owner_id, created_by_profile_id)
    VALUES (p_fundamental_type_id, p_owner_id, p_created_by_profile_id)
    RETURNING id, uuid, fundamental_type_id, created_at, updated_at, archived_at, owner_id, created_by_profile_id;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION core_archive_entity(p_uuid UUID) RETURNS void
LANGUAGE sql VOLATILE AS $$
    UPDATE entities
    SET archived_at = now()
    WHERE uuid = p_uuid AND archived_at IS NULL;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION core_unarchive_entity(p_uuid UUID) RETURNS void
LANGUAGE sql VOLATILE AS $$
    UPDATE entities
    SET archived_at = NULL
    WHERE uuid = p_uuid AND archived_at IS NOT NULL;
$$;
-- +goose StatementEnd

-- ---------------------------------------------------------------------------
-- Platform settings
--
-- A singleton row (id = 1), not an entity. operator_party_id names the party
-- that runs the deployment: only its profiles, system actors and service
-- accounts it owns are operator actors (core_is_operator_profile). It is
-- set-once (NULL -> non-NULL), and core_claim_operator_party is the race-free
-- arbiter for the setup-token bootstrap. The row cannot be deleted or truncated.
--
-- SQLSTATE 'MF005' is a stable contract; Go callers match it via
-- types.IsPlatformSettingsError (api/types).
-- ---------------------------------------------------------------------------
CREATE TABLE platform_settings (
  id                    SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
  operator_party_id     BIGINT REFERENCES legal_entities(entity_id) ON DELETE RESTRICT,
  allow_byo_identity    BOOLEAN NOT NULL DEFAULT true,
  allow_platform_grants BOOLEAN NOT NULL DEFAULT true,
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose StatementBegin
CREATE FUNCTION platform_settings_guard() RETURNS TRIGGER AS $$
BEGIN
  IF TG_OP = 'DELETE' THEN
    RAISE EXCEPTION 'platform_settings: the singleton row cannot be deleted'
      USING ERRCODE = 'MF005';
  END IF;
  IF TG_OP = 'TRUNCATE' THEN
    RAISE EXCEPTION 'platform_settings: the singleton row cannot be truncated'
      USING ERRCODE = 'MF005';
  END IF;
  IF OLD.operator_party_id IS NOT NULL
     AND OLD.operator_party_id IS DISTINCT FROM NEW.operator_party_id
  THEN
    RAISE EXCEPTION 'platform_settings: operator_party_id is already set and cannot change'
      USING ERRCODE = 'MF005';
  END IF;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
-- +goose StatementEnd

CREATE TRIGGER platform_settings_no_delete
  BEFORE DELETE ON platform_settings
  FOR EACH ROW EXECUTE FUNCTION platform_settings_guard();

CREATE TRIGGER platform_settings_no_truncate
  BEFORE TRUNCATE ON platform_settings
  FOR EACH STATEMENT EXECUTE FUNCTION platform_settings_guard();

CREATE TRIGGER platform_settings_operator_party_set_once
  BEFORE UPDATE OF operator_party_id ON platform_settings
  FOR EACH ROW EXECUTE FUNCTION platform_settings_guard();

CREATE TRIGGER platform_settings_set_updated_at
  BEFORE UPDATE ON platform_settings
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

INSERT INTO platform_settings (id, operator_party_id) VALUES (1, NULL);

-- core_is_operator_profile(p_profile_id): true for a profile whose party is
-- the operator party, for a system actor's profile, and for the profile of a
-- service account owned by the operator party. With no operator party set,
-- only system actors' profiles qualify. mod-authz adds the "group owned by
-- the operator party" case itself.
--
-- Excluded, whatever the profile's party or holder:
--   * a profile whose status is 'ended' or 'suspended' ('invited' and 'active'
--     profiles qualify, so a grant to an operator profile before it is
--     accepted keeps working);
--   * a profile whose holder is a disabled principal
--     (principals.disabled_at IS NOT NULL);
--   * the anonymous system actor's profile (holder in system_actors with
--     slug 'anonymous'), so every consumer gets the same answer without
--     excluding it themselves.
-- Request-time liveness still runs in the host's authentication middleware;
-- these exclusions are defence in depth.
-- +goose StatementBegin
CREATE FUNCTION core_is_operator_profile(p_profile_id BIGINT) RETURNS BOOLEAN
LANGUAGE sql STABLE
SET search_path = public, pg_temp
AS $$
  SELECT EXISTS (
    SELECT 1
      FROM public.profiles p
      JOIN public.entities h ON h.id = p.holder_id
      LEFT JOIN public.platform_settings s ON s.id = 1
     WHERE p.entity_id = p_profile_id
       AND p.status IN ('invited', 'active')
       AND NOT EXISTS (
             SELECT 1 FROM public.principals pr
              WHERE pr.entity_id = p.holder_id
                AND pr.disabled_at IS NOT NULL
           )
       AND NOT EXISTS (
             SELECT 1 FROM public.system_actors sa
              WHERE sa.entity_id = p.holder_id
                AND sa.slug = 'anonymous'
           )
       AND (
             (s.operator_party_id IS NOT NULL AND p.party_id = s.operator_party_id)
          OR public.type_is_or_descends_from(h.fundamental_type_id, 'system_actor')
          OR (s.operator_party_id IS NOT NULL
              AND h.owner_id = s.operator_party_id
              AND public.type_is_or_descends_from(h.fundamental_type_id, 'service_account'))
       )
  );
$$;
-- +goose StatementEnd

-- core_claim_operator_party(p_party_id): sets operator_party_id when it is
-- still NULL and returns true iff this call set it. Two concurrent callers
-- serialize on the singleton row; the loser re-evaluates the WHERE clause
-- after the winner commits and updates nothing. Raises MF005 when p_party_id
-- is not a legal_entity (the foreign key additionally requires its
-- legal_entities row).
-- +goose StatementBegin
CREATE FUNCTION core_claim_operator_party(p_party_id BIGINT) RETURNS BOOLEAN
LANGUAGE plpgsql
SET search_path = public, pg_temp
AS $$
DECLARE
  v_type_id BIGINT;
BEGIN
  SELECT fundamental_type_id INTO v_type_id FROM public.entities WHERE id = p_party_id;
  IF v_type_id IS NULL
     OR NOT public.type_is_or_descends_from(v_type_id, 'legal_entity')
  THEN
    RAISE EXCEPTION 'core_claim_operator_party: entity % is not a legal_entity', p_party_id
      USING ERRCODE = 'MF005';
  END IF;
  UPDATE public.platform_settings
     SET operator_party_id = p_party_id
   WHERE id = 1 AND operator_party_id IS NULL;
  RETURN FOUND;
END;
$$;
-- +goose StatementEnd

-- profile_policy_confirmations records an outside-collaborator
-- policy-mismatch confirmation: party_id's member (confirmed_by_profile_id)
-- confirmed that profile_id may act for the party although its credentials do
-- not meet the party's credential/provider rule. It never exempts from the
-- party's min_acr (enforced by mod-users).
CREATE TABLE profile_policy_confirmations (
  profile_id              BIGINT REFERENCES profiles(entity_id) ON DELETE RESTRICT,
  party_id                BIGINT REFERENCES legal_entities(entity_id) ON DELETE RESTRICT,
  confirmed_by_profile_id BIGINT NOT NULL REFERENCES profiles(entity_id) ON DELETE RESTRICT,
  confirmed_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (profile_id, party_id)
);

-- The primary key leads with profile_id; this index serves per-party lookups
-- and deletes (for example dropping all confirmations for a party).
CREATE INDEX profile_policy_confirmations_party_id_idx ON profile_policy_confirmations(party_id);

-- field_crypto_keys holds every AES-256-GCM field-encryption key this
-- database has ever used: exactly one active key (retired_at IS NULL),
-- which all new encryption uses, plus an indefinite number of retired,
-- decrypt-only keys kept so blobs written under them stay readable until
-- re-encrypt-on-read has moved them onto the active key.
--
-- version is the value carried in each stored blob's version prefix
-- (version || nonce || ciphertext || tag) and bound into the AEAD as
-- additional authenticated data, so a blob names the exact row that can
-- decrypt it. GENERATED ALWAYS AS IDENTITY because no application code may
-- ever choose a version number: reusing one would silently make ciphertext
-- undecryptable. Gaps are expected and harmless — a lost first-boot race
-- consumes a value without inserting a row.
--
-- Exactly one active key is a database-level invariant, enforced by the
-- field_crypto_keys_one_active partial unique index below. That index also
-- replaces the id = 1 CHECK the previous single-row shape of this table
-- used to converge concurrent first-boot INSERTs on one winner: the
-- bootstrap INSERT is always an active-key INSERT, so concurrent
-- bootstraps race on that index exactly as they used to race on the
-- primary key, and the loser adopts the winner's key rather than
-- generating one of its own.
--
-- Deliberately not modeled as an entity (no FK to entities.id): this is
-- bootstrap/operational data unrelated to the domain entity hierarchy, the
-- same reasoning that keeps goose_db_version_core a bare table. It
-- likewise gets no accessible_*_ids_for_actor access function
-- (see the access function stubs below) — there is no actor-scoped read path
-- into key material.
CREATE TABLE field_crypto_keys (
  -- Wire version tag. Starts at 1; 0 is never issued, so application code
  -- may treat a 0 version prefix as a malformed blob.
  version           INTEGER PRIMARY KEY GENERATED ALWAYS AS IDENTITY,
  -- 32 bytes = AES-256. UNIQUE so an operator cannot re-introduce key
  -- material already on file — notably a key previously retired as
  -- compromised — under a fresh version number.
  key_bytes         BYTEA NOT NULL UNIQUE CHECK (octet_length(key_bytes) = 32),
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- NULL = this is the active key, the one all new encryption uses. Set
  -- when a rotation demotes it to decrypt-only. Never cleared: a retired
  -- key is never re-activated.
  retired_at        TIMESTAMPTZ,
  -- End of the decrypt grace window for a retired key, resolved to an
  -- absolute instant from the operator-supplied grace period in days,
  -- against the database clock, at the moment of retirement. NULL = no
  -- expiry, and NULL is the default: a retired key stays usable for
  -- decryption indefinitely unless an operator deliberately sets a
  -- deadline. Once this instant passes the key is no longer loaded by the
  -- cipher and any blob still carrying its version fails loudly rather
  -- than decrypting.
  decryptable_until TIMESTAMPTZ,
  -- NULL = not known to be compromised. When set, re-encrypt-on-read must
  -- fail the read rather than return plaintext whenever it cannot persist
  -- the re-encrypted blob. Set either at rotation time or afterwards, when
  -- a key previously believed safe turns out not to be.
  compromised_at    TIMESTAMPTZ,
  -- A grace deadline and a compromise flag both describe a key that is no
  -- longer the active encryption key. Refusing either on the active row
  -- makes "we know this key leaked but we are still encrypting under it"
  -- unrepresentable: marking the active key compromised is a rotation, not
  -- a flag update.
  CONSTRAINT field_crypto_keys_retired_only_flags CHECK (
    (decryptable_until IS NULL AND compromised_at IS NULL) OR retired_at IS NOT NULL
  ),
  CONSTRAINT field_crypto_keys_grace_after_retirement CHECK (
    decryptable_until IS NULL OR decryptable_until >= retired_at
  )
);

-- At most one active key. Unique over a constant-true expression,
-- restricted to the rows where retired_at IS NULL, so a second active row
-- is a unique violation rather than a state the application has to
-- police. Also the first-boot convergence arbiter (see the table comment).
CREATE UNIQUE INDEX field_crypto_keys_one_active
  ON field_crypto_keys ((retired_at IS NULL))
  WHERE retired_at IS NULL;

-- retired_at and compromised_at are self-timestamping, but a grace-window
-- extension writes only decryptable_until; updated_at is what records when
-- that happened. Same set_updated_at() helper every other mutable table
-- uses.
CREATE TRIGGER field_crypto_keys_set_updated_at
  BEFORE UPDATE ON field_crypto_keys
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- No secondary indexes: this table gains one row per rotation and is read
-- in full at process start.

--
-- Access function stubs for core-module entity resources.
--
-- These define the function signatures that list/search queries JOIN against
-- for row-level scoping. The bodies here are stubs that return the empty set.
-- At application startup, the chosen Authorizer implementation calls
-- core-module/api/authz/setup.ApplyFuncs(...) which replaces these bodies via
-- CREATE OR REPLACE FUNCTION with the real policy.
--
-- Signatures take a second parameter p_op_ids INT[] carrying the
-- satisfied-by closure for the requested operation. p_actor_entity_id is
-- always the acting profile's entity id.
--
-- No stub exists for system_actor or principal: neither is ever listed
-- through an actor-scoped read path.
--
-- See docs/mf-standards/architecture/authorization-design.md "Row-level scoping".

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_natural_person_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_organization_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_service_account_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_legal_entity_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_profile_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_authz_actor_group_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION accessible_authz_target_group_ids_for_actor(p_actor_entity_id BIGINT, p_op_ids INT[])
RETURNS TABLE(entity_id BIGINT) LANGUAGE sql STABLE AS $$
    SELECT 0::BIGINT AS entity_id WHERE FALSE
$$;
-- +goose StatementEnd

-- ---------------------------------------------------------------------------
-- System actors: creation function and the anonymous seed
-- ---------------------------------------------------------------------------

-- core_ensure_system_actor(p_slug, p_name): idempotently creates a system
-- actor and returns its principal entity id. If p_slug exists, its id is
-- returned unchanged (the name is not updated). Otherwise it creates the
-- entities row (type system_actor, owner NULL, created_by NULL), the
-- principals row, the system_actors row and the active personal profile
-- (owner NULL, its ownership subject; created_by NULL).
--
-- SECURITY DEFINER with a pinned search_path, writing public.entities
-- directly (never through the shadowable core_create_entity), like
-- types_create_entity_for.
--
-- EXECUTE is revoked from PUBLIC, like the other creation routines: a system
-- actor's profile is operator-trusted (core_is_operator_profile), so an
-- unrestricted caller could mint an operator identity. EXECUTE is held only by:
--   * the function owner (the migration-running role), which keeps it
--     implicitly; this is how the anonymous seed below and every migration run
--     by that role call it;
--   * the managed-mode mod_<module>_owner roles of modules whose migrations
--     seed system actors. The baseline creates no roles, so it cannot name them;
--     app-mfmanager's managed-mode setup grants EXECUTE to those roles when it
--     creates them.
--
-- Concurrency: callers serialize on the system_actors slug unique index. A
-- concurrent caller for the same slug blocks on that index until the first
-- commits, then gets a unique violation; the sub-block rolls its own entity
-- and principal back (with their queued deferred checks) and returns the
-- winner's id.
-- +goose StatementBegin
CREATE FUNCTION core_ensure_system_actor(p_slug TEXT, p_name TEXT) RETURNS BIGINT
LANGUAGE plpgsql
SECURITY DEFINER
SET search_path = public, pg_temp
AS $$
DECLARE
  v_actor_type_id   BIGINT;
  v_profile_type_id BIGINT;
  v_actor_id        BIGINT;
  v_profile_id      BIGINT;
BEGIN
  SELECT entity_id INTO v_actor_id FROM public.system_actors WHERE slug = p_slug;
  IF FOUND THEN
    RETURN v_actor_id;
  END IF;

  SELECT id INTO v_actor_type_id FROM public.types WHERE slug = 'system_actor';
  IF NOT FOUND THEN
    RAISE EXCEPTION 'core_ensure_system_actor: type ''system_actor'' is not registered';
  END IF;
  SELECT id INTO v_profile_type_id FROM public.types WHERE slug = 'profile';
  IF NOT FOUND THEN
    RAISE EXCEPTION 'core_ensure_system_actor: type ''profile'' is not registered';
  END IF;

  BEGIN
    INSERT INTO public.entities (fundamental_type_id)
    VALUES (v_actor_type_id)
    RETURNING id INTO v_actor_id;
    INSERT INTO public.principals (entity_id) VALUES (v_actor_id);
    INSERT INTO public.system_actors (entity_id, slug, name)
    VALUES (v_actor_id, p_slug, p_name);
  EXCEPTION WHEN unique_violation THEN
    SELECT entity_id INTO v_actor_id FROM public.system_actors WHERE slug = p_slug;
    IF NOT FOUND THEN
      RAISE;
    END IF;
    RETURN v_actor_id;
  END;

  INSERT INTO public.entities (fundamental_type_id)
  VALUES (v_profile_type_id)
  RETURNING id INTO v_profile_id;
  INSERT INTO public.profiles (entity_id, holder_id, party_id, status, started_at)
  VALUES (v_profile_id, v_actor_id, NULL, 'active', now());

  RETURN v_actor_id;
END;
$$;
-- +goose StatementEnd

REVOKE EXECUTE ON FUNCTION core_ensure_system_actor(TEXT, TEXT) FROM PUBLIC;

-- Seed: the anonymous system actor. Unauthenticated requests carry its
-- profile, which holds no grants. Seeded last, once every object it touches
-- (types, entities and its triggers, principals, system_actors, profiles and
-- their invariants) exists. Resolved by slug everywhere; no id is fixed.
SELECT core_ensure_system_actor('anonymous', 'Anonymous');
