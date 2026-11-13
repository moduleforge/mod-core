package setup

import (
	"fmt"
	"regexp"
)

// sharedCTEPrefix is the recursive CTE block that appears at the top of every
// GrantTableGenerator-emitted access function body. It walks UP the actor group
// hierarchy from the requesting actor, collects the entity-scope grants for any
// of the requested operation IDs, and then walks DOWN the target group
// hierarchy to enumerate every target entity reachable from those grants.
//
// The four CTEs are:
//   - ActorChain: the actor plus every group the actor belongs to (transitively).
//   - WildcardAdmin: non-empty (contains a single row) when the actor chain
//     holds an entity-scope grant (scope = 'entity') with target_id IS NULL for
//     any operation in p_op_ids. A non-empty WildcardAdmin means the actor can
//     access all rows of the resource.
//   - GrantedTarget: the target entities/groups the actor chain holds an
//     entity-scope grant on (target_id IS NOT NULL). Owned-scope grants
//     (scope = 'owned') are deliberately excluded: their target_id names an
//     OWNER, not a granted entity, so admitting them here would let "everything
//     Acme owns" confer authority over Acme's own record.
//   - TargetChain: GrantedTarget plus all members reachable downward from it
//     through authz_target_group_members.
//
// Each generated body then adds a UNION of five SELECTs implementing the four
// authorization arms (see GrantTableGenerator):
//  1. wildcard: every row when WildcardAdmin is non-empty;
//  2. entity grant: a join against TargetChain, plus its instance
//     (type-entity) form: instances of exactly the type whose type entity is
//     in TargetChain (never type entities themselves);
//  3. owned-scope: an owned-scope grant whose target_id is the row's owner;
//  4. own: the row's owner is profile_own_subject(actor) and an operation in
//     p_op_ids confers ownership.
const sharedCTEPrefix = `WITH RECURSIVE
    ActorChain AS (
        SELECT p_actor_entity_id AS aid
        UNION
        SELECT agm.group_id
        FROM authz_actor_group_members agm
        JOIN ActorChain ac ON agm.member_id = ac.aid
    ),
    WildcardAdmin AS (
        SELECT 1 AS is_wildcard
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NULL
          AND g.scope = 'entity'
        LIMIT 1
    ),
    GrantedTarget AS (
        SELECT g.target_id AS tid
        FROM grants g
        JOIN ActorChain ac ON g.actor_id = ac.aid
        WHERE g.operation_id = ANY(p_op_ids)
          AND g.target_id IS NOT NULL
          AND g.scope = 'entity'
    ),
    TargetChain AS (
        SELECT tid FROM GrantedTarget
        UNION
        SELECT atgm.member_id
        FROM authz_target_group_members atgm
        JOIN TargetChain tc ON atgm.group_id = tc.tid
    )`

// GrantTableGenerator is the production AccessFuncGenerator. Grants stored in
// the grants table (potentially via actor/target groups), together with entity
// ownership, determine which rows an actor (always the acting profile's entity
// id) can list.
//
// The body is a single generic UNION parameterized only by the runtime
// type-slug. It selects entities of the requested type via
// type_is_or_descends_from and admits a row through any of four arms:
//
//  1. Wildcard: the actor chain holds a grant with target_id IS NULL and
//     scope = 'entity' for an operation in p_op_ids (the WildcardAdmin CTE).
//  2. Entity grant: the row is in TargetChain, i.e. reachable from a
//     scope = 'entity' grant directly or through target groups. Its instance
//     (type-entity) form admits instances of exactly the type whose type entity
//     is in TargetChain. Owned-scope grants never feed this arm, so an
//     owned-scope grant on a party never confers authority over the party's
//     own record.
//  3. Owned-scope: the actor chain holds a grant for an operation in p_op_ids
//     with scope = 'owned' and target_id = e.owner_id, where target_type_id is
//     NULL (every type the owner owns), equals the row's fundamental type, or,
//     with include_subtypes, names a type the row's type descends from. The
//     subtype test resolves the grant type's slug from types and reuses
//     type_is_or_descends_from, so no further SQL helper is needed. Owned-scope
//     grants do not walk target groups (the owner is target_id itself);
//     actor-group membership applies through ActorChain. The arm never yields
//     the owner's own row (e.id <> e.owner_id): an owned-scope grant on a party
//     reaches what the party owns, never the party's own record, including a
//     self-owned user (a user's entity is its own owner).
//  4. Own: e.owner_id = profile_own_subject(p_actor_entity_id) and some
//     operation in p_op_ids has authz_operations.ownership_confers. The own
//     subject is the holder of a user's PERSONAL profile and NULL for every
//     other actor (party profiles, service accounts, system actors), so only a
//     user acting through their personal profile reaches the rows they own.
//     The conferring test runs over the whole satisfied-by closure; it equals
//     "the requested operation confers" because mod-authz enforces that an
//     operation implying a non-conferring operation is itself non-conferring.
//     Ownership therefore never confers impersonate (nor manage, which implies
//     it).
//
// p_op_ids must be exactly one request's satisfied-by closure (the requested
// operation plus every operation that implies it). The own arm tests
// ownership_confers over the whole closure and relies on mod-authz's
// operation-implication invariant (an operation implying a non-conferring
// operation is itself non-conferring) for that to equal "the requested
// operation confers"; passing an arbitrary union of operations breaks it.
//
// mod-core has no compile-time knowledge of any downstream resource table
// (tags, tasks, authz_*_groups); adding a new resource type requires zero
// changes here. The generated SQL never reads entities.created_by_profile_id:
// creation provenance is not authority.
//
// Two invariants govern the body:
//   - The type predicate (type_is_or_descends_from) appears on EVERY arm. An
//     owner may own entities of many types; scoping every arm by type stops one
//     type's rows (e.g. a user's tags) leaking into another type's access
//     function (e.g. task).
//   - Self-access is not expressed by omitting SQL. Which rows the own arm
//     reaches is decided by the ownership data model (entities.owner_id, which
//     is NULL for organizations and type entities, and for groups a system
//     actor creates; a group created through mod-authz is owned by its
//     creator's ownership subject) and by profile_own_subject, and is verified
//     by DB/integration tests, not SQL-text checks.
//
// WARNING (instance semantics): a scope = 'entity' grant on a type's entity
// lists every existing and future instance of exactly that type, for every
// operation in the grant's closure (so list also lists, and manage covers
// everything). The same holds through type-only target groups, at any nesting
// depth. There is no subtype or parent-type walk, and the arm never yields a
// type entity itself: without that exclusion a grant on the sentinel "type"
// entity would confer authority over every type. Single-row Authorize
// implementations must apply the same rules for all four arms, or list and
// single-row checks disagree.
//
// The emitted text is deliberately unqualified: the canonical relations and
// functions (see canonicalRelations and canonicalFunctions) appear bare,
// because app-mfmanager rewrites the text in managed mode and fails closed if a
// canonical name stops appearing bare. ApplyFuncs qualifies every canonical
// reference with its resolved schema on the standalone path; callers that
// bypass ApplyFuncs and execute GenerateFuncs output directly must qualify for
// themselves.
//
// Non-Entity dependent data (e.g. contacts) does NOT get its own access
// function; list queries for such data JOIN the parent entity's access function.
//
// The generator applies no module gate of its own. A module whose single-row
// Authorize adds an implementation-level gate before the four arms (such as an
// owning party's authentication policy) wraps this generator, or its own
// decorator around it, in NewRowFilterGenerator with the same predicate, and
// binds each transaction's request authentication with BindAuthInputs; see
// RowFilterGenerator. Used directly, the output is unchanged by the hook.
type GrantTableGenerator struct{}

// NewGrantTableGenerator constructs a GrantTableGenerator.
func NewGrantTableGenerator() *GrantTableGenerator { return &GrantTableGenerator{} }

// slugPattern guards the slug that is interpolated into the SQL string literal.
// Registered resource slugs are lower_snake_case; anything else is rejected so a
// caller cannot inject SQL through the type-slug parameter.
var slugPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// GenerateForResource returns the SQL SELECT body for the access function
// targeting slug. The body is wrapped in a CREATE OR REPLACE FUNCTION shell by
// GenerateFuncs; the body itself uses the sharedCTEPrefix plus the generic
// UNION of the four arms (wildcard, entity grant with its instance form,
// owned-scope, own), each SELECT scoped to the requested type via
// type_is_or_descends_from.
//
// The error return signals an INVALID slug format (an SQL-injection guard on the
// interpolated slug), not an unknown slug: any well-formed lower_snake_case slug
// generates a correct body, including resource types mod-core has never seen.
func (*GrantTableGenerator) GenerateForResource(slug string) (string, error) {
	if !slugPattern.MatchString(slug) {
		return "", fmt.Errorf("GrantTableGenerator: invalid resource slug %q", slug)
	}
	return sharedCTEPrefix + fmt.Sprintf(`
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%[1]s')
    AND EXISTS(SELECT 1 FROM WildcardAdmin)
UNION
SELECT e.id FROM entities e
  JOIN TargetChain tc ON tc.tid = e.id
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%[1]s')
UNION
SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%[1]s')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)
UNION
SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%[1]s')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))
UNION
SELECT e.id FROM entities e
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%[1]s')
    AND e.owner_id = profile_own_subject(p_actor_entity_id)
    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)`, slug), nil
}
