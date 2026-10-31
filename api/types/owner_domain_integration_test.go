//go:build integration

package types_test

// owner_domain_integration_test.go proves, against the throwaway Postgres, the
// entity-level database invariants of model/migrations/0001_baseline.sql:
// the owner domain (SQLSTATE MF003), owner_id / created_by_profile_id
// immutability, and the organizations table constraints. It replaces the
// deleted natural-person self-owner integration test (the retired MF002 rule).
//
// Every test runs in a rolled-back transaction; rejected statements run in
// savepoints. Type ids are resolved by slug.

import (
	"testing"
)

// selfOwned inserts an entity of typeSlug that owns itself explicitly (the
// owner_id is the row's own id, chosen up front from the id sequence).
func (f *fx) selfOwned(typeSlug string) (int64, error) {
	f.t.Helper()
	id := f.scanInt(`SELECT nextval(pg_get_serial_sequence('public.entities', 'id'))`)
	var got int64
	err := f.tryScan([]any{&got}, `
INSERT INTO public.entities (id, fundamental_type_id, owner_id) VALUES ($1, $2, $1) RETURNING id`,
		id, f.typeID(typeSlug))
	return got, err
}

// TestOwnerDomainAccepted covers requirement 1, accepted owners: NULL, a user,
// an organization, a natural person, a self-owned legal entity and a
// self-owned user (defaulted and explicit).
func TestOwnerDomainAccepted(t *testing.T) {
	f := newFx(t)
	user := f.user()
	org := f.org()
	person := f.person()

	t.Run("NULL owner", func(t *testing.T) {
		for _, slug := range []string{"app", "organization", "natural_person", "system_actor", "profile"} {
			id, err := f.tryEntity(slug, nil, nil)
			requireOK(t, "NULL owner on "+slug, err)
			if err == nil && f.ownerOf(id) != nil {
				t.Errorf("%s with NULL owner got owner %v; want NULL (only users default to self)", slug, *f.ownerOf(id))
			}
		}
	})

	t.Run("user, organization and natural person owners", func(t *testing.T) {
		for name, owner := range map[string]int64{"user": user, "organization": org, "natural_person": person} {
			id, err := f.tryEntity("app", &owner, nil)
			requireOK(t, "app owned by "+name, err)
			if err == nil {
				if got := f.ownerOf(id); got == nil || *got != owner {
					t.Errorf("app owned by %s: owner_id = %v, want %d", name, got, owner)
				}
			}
		}
	})

	t.Run("service account owned by user or organization", func(t *testing.T) {
		for name, owner := range map[string]int64{"user": user, "organization": org} {
			_, err := f.tryEntity("service_account", &owner, nil)
			requireOK(t, "service account owned by "+name, err)
		}
	})

	t.Run("self-owned legal entities", func(t *testing.T) {
		for _, slug := range []string{"organization", "natural_person"} {
			id, err := f.selfOwned(slug)
			requireOK(t, "self-owned "+slug, err)
			if err == nil {
				if got := f.ownerOf(id); got == nil || *got != id {
					t.Errorf("self-owned %s: owner_id = %v, want %d", slug, got, id)
				}
			}
		}
	})

	t.Run("self-owned user, default and explicit", func(t *testing.T) {
		defaulted := f.entity("user", nil, nil)
		if got := f.ownerOf(defaulted); got == nil || *got != defaulted {
			t.Errorf("defaulted user: owner_id = %v, want self %d", got, defaulted)
		}
		explicit, err := f.selfOwned("user")
		requireOK(t, "explicitly self-owned user", err)
		if err == nil {
			if got := f.ownerOf(explicit); got == nil || *got != explicit {
				t.Errorf("explicit self-owned user: owner_id = %v, want %d", got, explicit)
			}
		}
		// An explicit non-self owner on a user is kept, not overridden.
		owned, err := f.tryEntity("user", &user, nil)
		requireOK(t, "user owned by another user", err)
		if err == nil {
			if got := f.ownerOf(owned); got == nil || *got != user {
				t.Errorf("user owned by user: owner_id = %v, want %d", got, user)
			}
		}
	})
}

// TestOwnerDomainRejected covers requirement 1, rejected owners: a profile, a
// service account, a system actor, an app, a type entity and an actor-group
// stand-in cannot own anything; a service account cannot be owned by NULL or
// by itself.
func TestOwnerDomainRejected(t *testing.T) {
	f := newFx(t)
	user := f.user()
	org := f.org()

	standIn := f.registerStandInType("actorgroup")
	candidates := map[string]int64{
		"profile":              f.profileEntity(nil),
		"service account":      f.entity("service_account", &org, nil),
		"system actor":         f.entity("system_actor", nil, nil),
		"app":                  f.entity("app", nil, nil),
		"type entity":          f.scanInt(`SELECT entity_id FROM public.types WHERE slug = 'user'`),
		"actor-group stand-in": f.entity(standIn, nil, nil),
		"personal profile":     f.personalProfile(user),
		"sentinel type entity": f.scanInt(`SELECT entity_id FROM public.types WHERE slug = 'type'`),
	}

	for name, owner := range candidates {
		_, err := f.tryEntity("app", ptr(owner), nil)
		requireMF003(t, "app owned by "+name, err)
		// The same rule holds for the other owned shapes.
		_, err = f.tryEntity("organization", ptr(owner), nil)
		requireMF003(t, "organization owned by "+name, err)
		_, err = f.tryEntity("service_account", ptr(owner), nil)
		requireMF003(t, "service account owned by "+name, err)
		_, err = f.tryEntity("user", ptr(owner), nil)
		requireMF003(t, "user owned by "+name, err)
	}

	t.Run("raw INSERT", func(t *testing.T) {
		appOwner := candidates["app"]
		err := f.try(`INSERT INTO public.entities (fundamental_type_id, owner_id) VALUES ($1, $2)`,
			f.typeID("organization"), appOwner)
		requireMF003(t, "raw insert with an app owner", err)
	})

	t.Run("self-owned non-domain types", func(t *testing.T) {
		for _, slug := range []string{"app", "profile", "system_actor", "service_account"} {
			_, err := f.selfOwned(slug)
			requireMF003(t, "self-owned "+slug, err)
		}
	})

	t.Run("service account owner is non-NULL and not itself", func(t *testing.T) {
		_, err := f.tryEntity("service_account", nil, nil)
		requireMF003(t, "service account with NULL owner", err)
		_, err = f.selfOwned("service_account")
		requireMF003(t, "self-owned service account", err)
		_, err = f.tryEntity("service_account", &user, nil)
		requireOK(t, "service account owned by a user", err)
	})
}

// TestOwnerAndCreatedByImmutable covers requirement 2: owner_id and
// created_by_profile_id cannot change after insert; a no-op re-set is allowed.
func TestOwnerAndCreatedByImmutable(t *testing.T) {
	f := newFx(t)
	orgA := f.org()
	orgB := f.org()
	user := f.user()
	profile := f.personalProfile(user)
	otherProfile := f.profileEntity(&orgA)
	if err := f.insertProfile(otherProfile, user, &orgA, "active", nil); err != nil {
		t.Fatalf("party profile fixture: %v", err)
	}

	owned := f.entity("app", &orgA, &profile)
	unowned := f.entity("app", nil, nil)

	t.Run("owner_id", func(t *testing.T) {
		requireImmutable(t, "owner A -> owner B",
			f.try(`UPDATE public.entities SET owner_id = $2 WHERE id = $1`, owned, orgB), "owner_id")
		requireImmutable(t, "owner A -> NULL",
			f.try(`UPDATE public.entities SET owner_id = NULL WHERE id = $1`, owned), "owner_id")
		requireImmutable(t, "NULL -> owner",
			f.try(`UPDATE public.entities SET owner_id = $2 WHERE id = $1`, unowned, orgA), "owner_id")
		// A value outside the owner domain is still refused by the immutability
		// guard first (owner_id changed at all).
		requireImmutable(t, "owner A -> app",
			f.try(`UPDATE public.entities SET owner_id = $2 WHERE id = $1`, owned, unowned), "owner_id")
		requireOK(t, "no-op owner_id re-set",
			f.try(`UPDATE public.entities SET owner_id = $2 WHERE id = $1`, owned, orgA))
		if got := f.ownerOf(owned); got == nil || *got != orgA {
			t.Errorf("owner_id after rejected updates = %v, want %d", got, orgA)
		}
	})

	t.Run("created_by_profile_id", func(t *testing.T) {
		requireImmutable(t, "creator -> other profile",
			f.try(`UPDATE public.entities SET created_by_profile_id = $2 WHERE id = $1`, owned, otherProfile),
			"created_by_profile_id")
		requireImmutable(t, "creator -> NULL",
			f.try(`UPDATE public.entities SET created_by_profile_id = NULL WHERE id = $1`, owned),
			"created_by_profile_id")
		requireImmutable(t, "NULL -> creator",
			f.try(`UPDATE public.entities SET created_by_profile_id = $2 WHERE id = $1`, unowned, profile),
			"created_by_profile_id")
		requireOK(t, "no-op created_by_profile_id re-set",
			f.try(`UPDATE public.entities SET created_by_profile_id = $2 WHERE id = $1`, owned, profile))
		if got := f.scanNullable(`SELECT created_by_profile_id FROM public.entities WHERE id = $1`, owned); got == nil || *got != profile {
			t.Errorf("created_by_profile_id after rejected updates = %v, want %d", got, profile)
		}
	})

	t.Run("created_by_profile_id must name a profile", func(t *testing.T) {
		// The foreign key is immediate: a non-profile entity is refused at insert.
		_, err := f.tryEntity("app", nil, &orgA)
		requireSQLState(t, "created_by naming a non-profile", err, "23503")
	})
}

// TestOrganizationLegalForm covers requirement 7: the legal_form CHECK rejects
// an unknown value and NOT NULL is enforced on legal_form and legal_name.
func TestOrganizationLegalForm(t *testing.T) {
	f := newFx(t)
	insert := func(legalName, legalForm any) error {
		e := f.entity("organization", nil, nil)
		f.exec(`INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, e)
		return f.try(`INSERT INTO public.organizations (entity_id, legal_name, legal_form) VALUES ($1, $2, $3)`, e, legalName, legalForm)
	}

	for _, form := range []string{"corporation", "llc", "partnership", "nonprofit", "public_body", "trust"} {
		requireOK(t, "legal_form "+form, insert("Acme", form))
	}
	for _, form := range []string{"sole_proprietorship", "Corporation", "", "inc"} {
		requireSQLState(t, "unknown legal_form "+form, insert("Acme", form), "23514")
	}
	requireSQLState(t, "NULL legal_form", insert("Acme", nil), "23502")
	requireSQLState(t, "NULL legal_name", insert(nil, "llc"), "23502")

	// legal_form has no default: omitting it is the NOT NULL violation.
	e := f.entity("organization", nil, nil)
	f.exec(`INSERT INTO public.legal_entities (entity_id) VALUES ($1)`, e)
	requireSQLState(t, "omitted legal_form",
		f.try(`INSERT INTO public.organizations (entity_id, legal_name) VALUES ($1, 'Acme')`, e), "23502")

	// An UPDATE cannot sidestep the CHECK either.
	org := f.org()
	requireSQLState(t, "update to unknown legal_form",
		f.try(`UPDATE public.organizations SET legal_form = 'sole_proprietorship' WHERE entity_id = $1`, org), "23514")
	requireOK(t, "update to a valid legal_form",
		f.try(`UPDATE public.organizations SET legal_form = 'trust' WHERE entity_id = $1`, org))
}
