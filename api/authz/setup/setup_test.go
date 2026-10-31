package setup_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/moduleforge/core-api/authz/setup"
)

// ownArmClause builds the exact own-arm WHERE-clause text — the type
// predicate conjoined with the profile_own_subject owner equality and the
// ownership_confers operation test — as GrantTableGenerator emits it for slug.
// The type predicate substring recurs verbatim on every UNION arm, so checking
// the type predicate and the owner equality as independent strings.Contains
// calls cannot detect a regression that drops the type predicate from
// specifically the own arm while leaving it on the others: strings.Contains
// would still find both substrings somewhere in the body. Checking the
// conjoined substring proves the type predicate is scoping the SAME clause as
// the owner check, which is what stops one type's owned rows (e.g. a user's
// tags) from leaking into another type's access function (e.g. task).
func ownArmClause(slug string) string {
	return fmt.Sprintf("type_is_or_descends_from(e.fundamental_type_id, '%s')\n"+
		"    AND e.owner_id = profile_own_subject(p_actor_entity_id)\n"+
		"    AND EXISTS (SELECT 1 FROM authz_operations o WHERE o.id = ANY(p_op_ids) AND o.ownership_confers)", slug)
}

// ownedScopeArmClause builds the exact owned-scope arm text as
// GrantTableGenerator emits it for slug: the owner join, the actor chain, the
// type predicate, the scope and operation filters and the target-type match,
// conjoined so they are proven to belong to the SAME arm.
func ownedScopeArmClause(slug string) string {
	return fmt.Sprintf(`SELECT e.id FROM entities e
  JOIN grants g ON g.target_id = e.owner_id
  JOIN ActorChain ac ON g.actor_id = ac.aid
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%s')
    AND e.id <> e.owner_id
    AND g.scope = 'owned'
    AND g.operation_id = ANY(p_op_ids)
    AND (g.target_type_id IS NULL
      OR e.fundamental_type_id = g.target_type_id
      OR (g.include_subtypes AND EXISTS (
        SELECT 1 FROM types gt
        WHERE gt.id = g.target_type_id
          AND type_is_or_descends_from(e.fundamental_type_id, gt.slug))))`, slug)
}

// TestGrantTableGenerator_ScopeAwareArms checks, for one slug's GenerateFuncs
// output, that the four arms are present and type-scoped, that the wildcard
// and GrantedTarget CTEs consider only entity-scope grants, and that the
// removed actor-owns-row predicate and created_by_profile_id are absent.
func TestGrantTableGenerator_ScopeAwareArms(t *testing.T) {
	t.Parallel()
	const slug = "tag"
	out, err := setup.GenerateFuncs(setup.NewGrantTableGenerator(), []string{slug})
	if err != nil {
		t.Fatalf("GenerateFuncs: %v", err)
	}
	for _, want := range []string{
		// wildcard CTE: NULL target, entity scope only.
		"          AND g.target_id IS NULL\n          AND g.scope = 'entity'",
		// GrantedTarget CTE: targeted, entity scope only.
		"          AND g.target_id IS NOT NULL\n          AND g.scope = 'entity'",
		// wildcard arm.
		"WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')\n    AND EXISTS(SELECT 1 FROM WildcardAdmin)",
		// entity-grant arm.
		"JOIN TargetChain tc ON tc.tid = e.id\n  WHERE type_is_or_descends_from(e.fundamental_type_id, 'tag')",
		instanceArmClause(slug),
		ownedScopeArmClause(slug),
		ownArmClause(slug),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q; got:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "g.scope = 'entity'"); got != 2 {
		t.Errorf("g.scope = 'entity' must appear exactly twice (WildcardAdmin, GrantedTarget); got %d", got)
	}
	for _, banned := range []string{"owner_id = p_actor_entity_id", "created_by_profile_id"} {
		if strings.Contains(out, banned) {
			t.Errorf("output must not contain %q; got:\n%s", banned, out)
		}
	}
}

// TestGrantTableGenerator_ArmsForEverySlug asserts, for several slugs, that the
// body holds the four arms with the type predicate on each of the five SELECTs
// (wildcard, entity grant, instance form, owned-scope, own), the owned-scope
// predicate with include_subtypes, the own arm through
// profile_own_subject(p_actor_entity_id) gated by ownership_confers, and never
// reads created_by_profile_id.
func TestGrantTableGenerator_ArmsForEverySlug(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	for _, slug := range []string{"natural_person", "organization", "legal_entity", "tag", "task"} {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			body, err := gen.GenerateForResource(slug)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			predicate := "type_is_or_descends_from(e.fundamental_type_id, '" + slug + "')"
			if got := strings.Count(body, predicate); got != 5 {
				t.Errorf("type predicate must scope all five SELECTs; found %d", got)
			}
			if got := strings.Count(body, "SELECT e.id FROM entities e"); got != 5 {
				t.Errorf("want five arm SELECTs; found %d", got)
			}
			for _, want := range []string{
				"g.scope = 'owned'", "g.target_id = e.owner_id", "g.target_type_id IS NULL",
				"e.fundamental_type_id = g.target_type_id", "g.include_subtypes",
				"e.owner_id = profile_own_subject(p_actor_entity_id)",
				"o.id = ANY(p_op_ids) AND o.ownership_confers",
			} {
				if !strings.Contains(body, want) {
					t.Errorf("body missing %q", want)
				}
			}
			if strings.Contains(body, "created_by_profile_id") {
				t.Errorf("created_by_profile_id must never be read")
			}
		})
	}
}

// --- GenerateFuncs tests ---

func TestGenerateFuncs_WellFormedDDL(t *testing.T) {
	t.Parallel()
	gen := setup.PermissiveGenerator(map[string]string{
		"natural_person": "natural_persons",
		"tag":            "tags",
	})
	slugs := []string{"natural_person", "tag"}

	sql, err := setup.GenerateFuncs(gen, slugs)
	if err != nil {
		t.Fatalf("GenerateFuncs: unexpected error: %v", err)
	}

	// Both function names must appear.
	for _, slug := range slugs {
		want := "CREATE OR REPLACE FUNCTION accessible_" + slug + "_ids_for_actor"
		if !strings.Contains(sql, want) {
			t.Errorf("expected DDL to contain %q; got:\n%s", want, sql)
		}
	}

	// Both functions must be terminated.
	if count := strings.Count(sql, "$$;"); count != len(slugs) {
		t.Errorf("expected %d function terminators ($$;), got %d; sql:\n%s", len(slugs), count, sql)
	}

	// Required signature components.
	if !strings.Contains(sql, "p_actor_entity_id BIGINT") {
		t.Errorf("expected parameter p_actor_entity_id BIGINT in DDL")
	}
	if !strings.Contains(sql, "p_op_ids INT[]") {
		t.Errorf("expected parameter p_op_ids INT[] in DDL")
	}
	if !strings.Contains(sql, "RETURNS TABLE(entity_id BIGINT)") {
		t.Errorf("expected RETURNS TABLE(entity_id BIGINT) in DDL")
	}
	if !strings.Contains(sql, "LANGUAGE sql STABLE") {
		t.Errorf("expected LANGUAGE sql STABLE in DDL")
	}
}

func TestGenerateFuncs_SingleSlug(t *testing.T) {
	t.Parallel()
	gen := setup.PermissiveGenerator(map[string]string{"tag": "tags"})
	sql, err := setup.GenerateFuncs(gen, []string{"tag"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(sql, "CREATE OR REPLACE FUNCTION accessible_tag_ids_for_actor") {
		prefix := sql
		if len(prefix) > 80 {
			prefix = prefix[:80]
		}
		t.Errorf("unexpected SQL prefix: %q", prefix)
	}
}

func TestGenerateFuncs_EmptySlugs(t *testing.T) {
	t.Parallel()
	gen := setup.PermissiveGenerator(nil)
	sql, err := setup.GenerateFuncs(gen, nil)
	if err != nil {
		t.Fatalf("unexpected error for empty slugs: %v", err)
	}
	if sql != "" {
		t.Errorf("expected empty string for empty slugs; got %q", sql)
	}
}

func TestGenerateFuncs_GeneratorError(t *testing.T) {
	t.Parallel()
	// PermissiveGenerator returns an error for unmapped slugs.
	gen := setup.PermissiveGenerator(map[string]string{"tag": "tags"})
	_, err := setup.GenerateFuncs(gen, []string{"unknown_slug"})
	if err == nil {
		t.Fatal("expected error for unmapped slug; got nil")
	}
}

func TestGenerateFuncs_MultipleSlugsSeparated(t *testing.T) {
	t.Parallel()
	gen := setup.PermissiveGenerator(map[string]string{
		"natural_person":  "natural_persons",
		"tag":             "tags",
		"service_account": "service_accounts",
	})
	slugs := []string{"natural_person", "tag", "service_account"}
	sql, err := setup.GenerateFuncs(gen, slugs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Functions should be separated by a blank line.
	if !strings.Contains(sql, "\n\nCREATE OR REPLACE FUNCTION") {
		t.Error("expected blank-line separator between function definitions")
	}
}

// --- PermissiveGenerator tests ---

func TestPermissiveGenerator_Body(t *testing.T) {
	t.Parallel()
	gen := setup.PermissiveGenerator(map[string]string{"tag": "tags"})
	body, err := gen.GenerateForResource("tag")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := "SELECT entity_id FROM tags"
	if body != want {
		t.Errorf("body = %q; want %q", body, want)
	}
}

func TestPermissiveGenerator_UnknownSlugErrors(t *testing.T) {
	t.Parallel()
	gen := setup.PermissiveGenerator(map[string]string{"tag": "tags"})
	_, err := gen.GenerateForResource("nonexistent")
	if err == nil {
		t.Fatal("expected error for unmapped slug; got nil")
	}
}

func TestPermissiveGenerator_MultipleResources(t *testing.T) {
	t.Parallel()
	tableMap := map[string]string{
		"natural_person": "natural_persons",
		"organization":   "organizations",
		"tag":            "tags",
	}
	gen := setup.PermissiveGenerator(tableMap)
	for slug, table := range tableMap {
		body, err := gen.GenerateForResource(slug)
		if err != nil {
			t.Errorf("slug %q: unexpected error: %v", slug, err)
			continue
		}
		want := "SELECT entity_id FROM " + table
		if body != want {
			t.Errorf("slug %q: body = %q; want %q", slug, body, want)
		}
	}
}

// --- DenyingGenerator tests ---

func TestDenyingGenerator_Body(t *testing.T) {
	t.Parallel()
	gen := setup.DenyingGenerator()
	cases := []string{"natural_person", "organization", "tag", "service_account", "any_slug"}
	for _, slug := range cases {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			body, err := gen.GenerateForResource(slug)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			want := "SELECT 0::BIGINT WHERE FALSE"
			if body != want {
				t.Errorf("body = %q; want %q", body, want)
			}
		})
	}
}

// --- GrantTableGenerator tests ---

func TestGrantTableGenerator_Tag(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	body, err := gen.GenerateForResource("tag")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Must contain the CTE skeleton.
	if !strings.Contains(body, "ActorChain") {
		t.Errorf("body missing ActorChain CTE; got:\n%s", body)
	}
	if !strings.Contains(body, "TargetChain") {
		t.Errorf("body missing TargetChain CTE; got:\n%s", body)
	}
	if !strings.Contains(body, "p_op_ids") {
		t.Errorf("body missing p_op_ids reference; got:\n%s", body)
	}
	// Type-scoped own semantics: the generic own-arm keys on owner_id, scoped to
	// the tag type. The subject_id access predicate has been dropped (subject_id
	// remains a data column; it is no longer used for access), and the body no
	// longer references the downstream tags table.
	if !strings.Contains(body, "type_is_or_descends_from(e.fundamental_type_id, 'tag')") {
		t.Errorf("tag body missing type predicate; got:\n%s", body)
	}
	// Own-arm specific: the type predicate and owner_id equality must appear
	// conjoined in the same WHERE clause (see ownArmClause doc comment).
	if !strings.Contains(body, ownArmClause("tag")) {
		t.Errorf("tag body missing conjoined own-arm clause (type predicate scoping owner_id check); got:\n%s", body)
	}
	if strings.Contains(body, "subject_id") {
		t.Errorf("tag body must not reference subject_id (access predicate dropped); got:\n%s", body)
	}
	if strings.Contains(body, "FROM tags") {
		t.Errorf("tag body must not reference the downstream tags table; got:\n%s", body)
	}
}

func TestGrantTableGenerator_Task(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	// "task" has no case in GrantTableGenerator (mod-core has never heard of it),
	// yet the generic body generates correctly for it — the zero-mod-core-code
	// proof that a new resource type gets row-scoping for free.
	body, err := gen.GenerateForResource("task")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Must contain the CTE skeleton.
	if !strings.Contains(body, "ActorChain") {
		t.Errorf("body missing ActorChain CTE; got:\n%s", body)
	}
	if !strings.Contains(body, "TargetChain") {
		t.Errorf("body missing TargetChain CTE; got:\n%s", body)
	}
	if !strings.Contains(body, "p_op_ids") {
		t.Errorf("body missing p_op_ids reference; got:\n%s", body)
	}
	// Type-scoped own semantics, identical shape to every other slug: the type
	// predicate scopes the own-arm so an actor's rows of other types cannot leak
	// into the task access function.
	if !strings.Contains(body, "type_is_or_descends_from(e.fundamental_type_id, 'task')") {
		t.Errorf("task body missing type predicate; got:\n%s", body)
	}
	// Own-arm specific: the type predicate and owner_id equality must appear
	// conjoined in the same WHERE clause (see ownArmClause doc comment).
	if !strings.Contains(body, ownArmClause("task")) {
		t.Errorf("task body missing conjoined own-arm clause (type predicate scoping owner_id check); got:\n%s", body)
	}
	if !strings.Contains(body, "JOIN TargetChain") {
		t.Errorf("task body missing granted-target TargetChain join; got:\n%s", body)
	}
	// mod-core has no compile-time knowledge of the downstream tasks table; the
	// body is generated purely from entities + the type hierarchy.
	if strings.Contains(body, "FROM tasks") {
		t.Errorf("task body must not reference the downstream tasks table; got:\n%s", body)
	}
}

func TestGrantTableGenerator_NaturalPerson(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	body, err := gen.GenerateForResource("natural_person")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(body, "ActorChain") {
		t.Errorf("body missing ActorChain CTE; got:\n%s", body)
	}
	// Own predicate: owner_id = the actor's own subject, scoped to type.
	// Checked as a conjoined substring (see ownArmClause doc comment) so the
	// type predicate and owner_id equality are proven to be in the same clause.
	if !strings.Contains(body, ownArmClause("natural_person")) {
		t.Errorf("natural_person body missing conjoined own-arm clause (type predicate scoping owner_id check); got:\n%s", body)
	}
	if !strings.Contains(body, "type_is_or_descends_from(e.fundamental_type_id, 'natural_person')") {
		t.Errorf("natural_person body missing type predicate; got:\n%s", body)
	}
}

func TestGrantTableGenerator_Organization(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	body, err := gen.GenerateForResource("organization")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Under the shared generic template the organization body DOES contain the
	// own-arm text (e.owner_id = profile_own_subject(p_actor_entity_id)). Which
	// rows it reaches is decided by the ownership data model and by
	// profile_own_subject, and is verified by DB/integration tests, not by
	// SQL-text inspection here.
	if !strings.Contains(body, "type_is_or_descends_from(e.fundamental_type_id, 'organization')") {
		t.Errorf("organization body missing type predicate; got:\n%s", body)
	}
	// Must still include the grants CTE path.
	if !strings.Contains(body, "TargetChain") {
		t.Errorf("organization body missing TargetChain CTE; got:\n%s", body)
	}
}

func TestGrantTableGenerator_LegalEntity(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	body, err := gen.GenerateForResource("legal_entity")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Post-refactor legal_entity routes through the same generic body: the type
	// predicate matches both natural_person and organization (they descend from
	// legal_entity), so the old delegation to the concrete sub-type functions is
	// gone.
	if !strings.Contains(body, "type_is_or_descends_from(e.fundamental_type_id, 'legal_entity')") {
		t.Errorf("legal_entity body missing type predicate; got:\n%s", body)
	}
	if strings.Contains(body, "accessible_natural_person_ids_for_actor") {
		t.Errorf("legal_entity body must not delegate to sub-type functions; got:\n%s", body)
	}
}

func TestGrantTableGenerator_ServiceAccount(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	body, err := gen.GenerateForResource("service_account")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Checked as a conjoined substring (see ownArmClause doc comment) so the
	// type predicate and owner_id equality are proven to be in the same clause.
	if !strings.Contains(body, ownArmClause("service_account")) {
		t.Errorf("service_account body missing conjoined own-arm clause (type predicate scoping owner_id check); got:\n%s", body)
	}
	if !strings.Contains(body, "type_is_or_descends_from(e.fundamental_type_id, 'service_account')") {
		t.Errorf("service_account body missing type predicate; got:\n%s", body)
	}
}

func TestGrantTableGenerator_InvalidSlugFormat(t *testing.T) {
	t.Parallel()
	gen := setup.NewGrantTableGenerator()
	// The error path now signals a malformed slug (SQL-injection guard on the
	// interpolated slug), not an unknown slug.
	for _, bad := range []string{"bad slug; DROP", "Tag'"} {
		if _, err := gen.GenerateForResource(bad); err == nil {
			t.Errorf("expected error for malformed slug %q; got nil", bad)
		}
	}
	// A well-formed but previously-unknown slug still generates a body: mod-core
	// has no allow-list, so a resource type it has never heard of works.
	const wellFormedSlug = "widget"
	body, err := gen.GenerateForResource(wellFormedSlug)
	if err != nil {
		t.Fatalf("well-formed slug %q: unexpected error: %v", wellFormedSlug, err)
	}
	if body == "" {
		t.Errorf("well-formed slug %q: expected non-empty body", wellFormedSlug)
	}
}

// --- NoDownstreamTableRefs ---

// downstreamTableRefPatterns is the literal "no per-downstream-resource
// knowledge" list: substrings that would indicate GrantTableGenerator has
// compiled-in awareness of a specific downstream resource's table or access
// function, rather than staying generic over the entities table plus the
// type hierarchy.
var downstreamTableRefPatterns = []string{
	"FROM tags",
	"FROM tasks",
	"FROM authz_actor_groups",
	"FROM authz_target_groups",
	"accessible_natural_person_ids_for_actor",
	"accessible_organization_ids_for_actor",
}

// TestGrantTableGenerator_NoDownstreamTableRefs is the machine-checkable
// statement of the plan's architectural goal: GrantTableGenerator emits the
// same generic, slug-parameterized body for every registered resource type,
// with zero per-downstream-resource knowledge baked into mod-core. A new
// resource type gets row-scoping with zero mod-core change.
func TestGrantTableGenerator_NoDownstreamTableRefs(t *testing.T) {
	t.Parallel()
	slugs := []string{
		"natural_person",
		"organization",
		"service_account",
		"legal_entity",
		"tag",
		"task",
		"authz_actor_group",
		"authz_target_group",
	}

	gen := setup.NewGrantTableGenerator()
	bodies := make(map[string]string, len(slugs))

	for _, slug := range slugs {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			body, err := gen.GenerateForResource(slug)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !strings.Contains(body, "ActorChain") {
				t.Errorf("body missing ActorChain CTE; got:\n%s", body)
			}
			if !strings.Contains(body, "TargetChain") {
				t.Errorf("body missing TargetChain CTE; got:\n%s", body)
			}
			if !strings.Contains(body, "p_op_ids") {
				t.Errorf("body missing p_op_ids reference; got:\n%s", body)
			}
			wantTypePredicate := "type_is_or_descends_from(e.fundamental_type_id, '" + slug + "')"
			if !strings.Contains(body, wantTypePredicate) {
				t.Errorf("body missing type predicate %q; got:\n%s", wantTypePredicate, body)
			}
			// Own-arm specific: checked as a conjoined substring (see
			// ownArmClause doc comment) so the type predicate and owner_id
			// equality are proven to be in the same clause, not merely present
			// somewhere in the body.
			if !strings.Contains(body, ownArmClause(slug)) {
				t.Errorf("slug %q: body missing conjoined own-arm clause (type predicate scoping owner_id check); got:\n%s", slug, body)
			}
		})
	}

	// Second pass: re-generate (bodies map is independent of t.Run's parallel
	// subtests above) and assert none of the eight bodies contains any
	// per-downstream-resource reference. legal_entity is included here too —
	// post-refactor it no longer delegates to the natural_person/organization
	// sub-type functions, so the same zero-knowledge invariant holds across
	// all eight slugs.
	for _, slug := range slugs {
		body, err := gen.GenerateForResource(slug)
		if err != nil {
			t.Fatalf("slug %q: unexpected error: %v", slug, err)
		}
		bodies[slug] = body
	}

	for _, slug := range slugs {
		body := bodies[slug]
		for _, pattern := range downstreamTableRefPatterns {
			if strings.Contains(body, pattern) {
				t.Errorf("slug %q: body must not contain downstream reference %q; got:\n%s", slug, pattern, body)
			}
		}
	}
}

// instanceArmClause builds the exact instance-arm WHERE-clause text as
// GrantTableGenerator emits it for slug: the exact-type join, the TargetChain
// join through types.entity_id, the type predicate, and the type-entity
// exclusion, all conjoined so they are proven to belong to the SAME arm.
func instanceArmClause(slug string) string {
	return fmt.Sprintf(`SELECT e.id FROM entities e
  JOIN types t ON t.id = e.fundamental_type_id
  JOIN TargetChain tc ON tc.tid = t.entity_id
  WHERE type_is_or_descends_from(e.fundamental_type_id, '%s')
    AND NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)`, slug)
}

// TestGrantTableGenerator_InstanceArm asserts the instance-semantics arm is
// present for every slug with its exact-type join, type predicate and
// type-entity exclusion conjoined, and that no parent/child type walk exists.
func TestGrantTableGenerator_InstanceArm(t *testing.T) {
	t.Parallel()
	slugs := []string{
		"natural_person", "organization", "service_account", "legal_entity",
		"tag", "task", "authz_actor_group", "authz_target_group", "type",
	}
	gen := setup.NewGrantTableGenerator()
	for _, slug := range slugs {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			body, err := gen.GenerateForResource(slug)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			for _, want := range []string{
				"JOIN types t ON t.id = e.fundamental_type_id",
				"NOT EXISTS (SELECT 1 FROM types tt WHERE tt.entity_id = e.id)",
			} {
				if !strings.Contains(body, want) {
					t.Errorf("body missing %q; got:\n%s", want, body)
				}
			}
			if !strings.Contains(body, instanceArmClause(slug)) {
				t.Errorf("body missing conjoined instance-arm clause; got:\n%s", body)
			}
			if got := strings.Count(body, "NOT EXISTS (SELECT 1 FROM types tt"); got != 1 {
				t.Errorf("exclusion must appear exactly once (instance arm only); got %d", got)
			}
			if strings.Contains(body, "parent_id") {
				t.Errorf("body must not walk the type hierarchy via parent_id; got:\n%s", body)
			}
		})
	}
}

// --- InterfaceCompliance ---

func TestInterfaceCompliance(t *testing.T) {
	t.Parallel()
	var (
		_ setup.AccessFuncGenerator = setup.NewGrantTableGenerator()
		_ setup.AccessFuncGenerator = setup.PermissiveGenerator(nil)
		_ setup.AccessFuncGenerator = setup.DenyingGenerator()
	)
}
