//go:build integration

package types_test

// profile_invariants_integration_test.go proves the profile invariants of
// model/migrations/0001_baseline.sql against the throwaway Postgres: the two
// partial unique indexes (23505), the MF004 invariants enforced by
// profiles_check_invariants, the MF003 ownership-subject rule, and the
// commit-time (deferred) check on machine principals.
//
// Immediate-invariant tests run in rolled-back transactions. The deferred
// check can only be observed at commit, so those tests commit (or fail to
// commit) a real transaction; the rows a successful commit leaves behind carry
// unique generated slugs and labels.

import (
	"fmt"
	"testing"
	"time"
)

func now() *time.Time {
	n := time.Now()
	return &n
}

// TestProfileUniqueness covers requirement 3, the unique indexes:
// profiles_one_personal_per_holder and profiles_one_open_per_holder_party
// (23505), and rejoining a party after the previous profile ended.
func TestProfileUniqueness(t *testing.T) {
	f := newFx(t)
	user := f.user()
	org := f.org()
	otherOrg := f.org()

	f.personalProfile(user)

	t.Run("one personal profile per holder", func(t *testing.T) {
		pe := f.profileEntity(&user)
		requireUnique(t, "second personal profile", f.insertProfile(pe, user, nil, "active", nil),
			"profiles_one_personal_per_holder")
		// A suspended personal profile still occupies the slot.
		pe2 := f.profileEntity(&user)
		requireUnique(t, "second personal profile (suspended)", f.insertProfile(pe2, user, nil, "suspended", nil),
			"profiles_one_personal_per_holder")
		// Another holder is unaffected.
		other := f.user()
		requireOK(t, "personal profile of another holder", func() error {
			_, err := f.tryScanProfile(other)
			return err
		}())
	})

	t.Run("one open profile per holder and party", func(t *testing.T) {
		for _, status := range []string{"invited", "active", "suspended"} {
			h := f.user()
			f.partyProfile(h, org, status)
			dup := f.profileEntity(&org)
			requireUnique(t, "second open profile while first is "+status,
				f.insertProfile(dup, h, &org, "invited", nil), "profiles_one_open_per_holder_party")
		}
		// A different party for the same holder is fine.
		h := f.user()
		f.partyProfile(h, org, "active")
		requireOK(t, "same holder, different party",
			f.insertProfile(f.profileEntity(&otherOrg), h, &otherOrg, "invited", nil))
	})

	t.Run("rejoining after ended is allowed", func(t *testing.T) {
		h := f.user()
		first := f.partyProfile(h, org, "active")
		f.setStatus(first, "ended")
		requireOK(t, "rejoin after ended",
			f.insertProfile(f.profileEntity(&org), h, &org, "invited", nil))
		// ... and the ended row stays ended while the new one occupies the slot.
		requireUnique(t, "third open profile",
			f.insertProfile(f.profileEntity(&org), h, &org, "active", nil), "profiles_one_open_per_holder_party")
		// Several ended profiles may coexist.
		h2 := f.user()
		a := f.partyProfile(h2, org, "ended")
		b := f.partyProfile(h2, org, "ended")
		if a == b {
			t.Fatal("expected two distinct ended profiles")
		}
	})
}

// tryScanProfile builds a personal profile for holder without failing the
// test on error, so the caller can assert on it.
func (f *fx) tryScanProfile(holder int64) (int64, error) {
	f.t.Helper()
	pe := f.profileEntity(f.subjectFor(holder, nil))
	return pe, f.insertProfile(pe, holder, nil, "active", nil)
}

// TestProfileHolderAndType covers requirement 3: a party profile's holder must
// be a user (MF004), the profile row must sit on a profile-typed entity, and
// the holder and party are immutable.
func TestProfileHolderAndType(t *testing.T) {
	f := newFx(t)
	user := f.user()
	org := f.org()
	owner := f.org()
	sa, _ := f.serviceAccount(owner)
	actor, _ := f.systemActor()

	t.Run("party profile holder must be a user", func(t *testing.T) {
		requireOK(t, "user holder", f.insertProfile(f.profileEntity(&org), user, &org, "invited", nil))
		for name, holder := range map[string]int64{"service account": sa, "system actor": actor} {
			requireMF004(t, name+" holding a party profile",
				f.insertProfile(f.profileEntity(&org), holder, &org, "active", nil))
		}
	})

	t.Run("profile row requires a profile-typed entity", func(t *testing.T) {
		notProfile := f.entity("app", &org, nil)
		requireMF004(t, "profile row on an app entity",
			f.insertProfile(notProfile, user, &org, "active", nil))
		requireMF004(t, "profile row on an organization entity",
			f.insertProfile(org, user, &org, "active", nil))
	})

	t.Run("holder and party are immutable", func(t *testing.T) {
		party := f.partyProfile(user, owner, "active")
		other := f.user()
		requireMF004(t, "change party profile holder",
			f.try(`UPDATE public.profiles SET holder_id = $2 WHERE entity_id = $1`, party, other))
		requireMF004(t, "change party profile party",
			f.try(`UPDATE public.profiles SET party_id = $2 WHERE entity_id = $1`, party, org))
		requireMF004(t, "clear party profile party",
			f.try(`UPDATE public.profiles SET party_id = NULL WHERE entity_id = $1`, party))

		personal := f.personalProfile(other)
		requireMF004(t, "change personal profile holder",
			f.try(`UPDATE public.profiles SET holder_id = $2 WHERE entity_id = $1`, personal, user))
		requireMF004(t, "give a personal profile a party",
			f.try(`UPDATE public.profiles SET party_id = $2 WHERE entity_id = $1`, personal, org))

		// Re-setting the same values is not a change.
		requireOK(t, "no-op holder and party re-set",
			f.try(`UPDATE public.profiles SET holder_id = holder_id, party_id = party_id WHERE entity_id = $1`, party))
	})
}

// TestProfilePersonalStatus covers requirement 3: a personal profile's status
// is only ever active or suspended.
func TestProfilePersonalStatus(t *testing.T) {
	f := newFx(t)
	for _, status := range []string{"invited", "ended"} {
		h := f.user()
		pe := f.profileEntity(&h)
		var endedAt *time.Time
		if status == "ended" {
			endedAt = now() // consistent ended_at, so only the personal rule can fail
		}
		requireMF004(t, "personal profile inserted "+status, f.insertProfile(pe, h, nil, status, endedAt))
	}
	for _, status := range []string{"active", "suspended"} {
		h := f.user()
		pe := f.profileEntity(&h)
		requireOK(t, "personal profile inserted "+status, f.insertProfile(pe, h, nil, status, nil))
	}

	// Updates: active <-> suspended is allowed, ending a personal profile is not.
	h := f.user()
	pe := f.personalProfile(h)
	requireOK(t, "personal active -> suspended", f.trySetStatus(pe, "suspended"))
	requireOK(t, "personal suspended -> active", f.trySetStatus(pe, "active"))
	requireMF004(t, "personal active -> ended", f.trySetStatus(pe, "ended"))
	requireMF004(t, "personal active -> invited", f.trySetStatus(pe, "invited"))
	f.setStatus(pe, "suspended")
	requireMF004(t, "personal suspended -> ended", f.trySetStatus(pe, "ended"))
}

// TestProfileStatusTransitions covers requirement 3: every legal and every
// illegal status transition, 'ended' terminal.
func TestProfileStatusTransitions(t *testing.T) {
	f := newFx(t)
	states := []string{"invited", "active", "suspended", "ended"}
	legal := map[[2]string]bool{
		{"invited", "active"}:   true,
		{"invited", "ended"}:    true,
		{"active", "suspended"}: true,
		{"suspended", "active"}: true,
		{"active", "ended"}:     true,
		{"suspended", "ended"}:  true,
	}
	for _, from := range states {
		for _, to := range states {
			if from == to {
				continue
			}
			name := fmt.Sprintf("%s->%s", from, to)
			t.Run(name, func(t *testing.T) {
				holder := f.user()
				party := f.org()
				pe := f.partyProfile(holder, party, from)
				err := f.trySetStatus(pe, to)
				if legal[[2]string{from, to}] {
					requireOK(t, name+" (legal)", err)
					if err == nil {
						var got string
						if qerr := f.tx.QueryRow(f.ctx, `SELECT status FROM public.profiles WHERE entity_id = $1`, pe).Scan(&got); qerr != nil || got != to {
							t.Errorf("%s: status = %q (err %v), want %q", name, got, qerr, to)
						}
					}
				} else {
					requireMF004(t, name+" (illegal)", err)
				}
			})
		}
	}

	t.Run("ended is terminal", func(t *testing.T) {
		pe := f.partyProfile(f.user(), f.org(), "ended")
		for _, to := range []string{"invited", "active", "suspended"} {
			requireMF004(t, "ended -> "+to, f.trySetStatus(pe, to))
		}
		// Re-asserting 'ended' is not a transition; it is allowed.
		requireOK(t, "ended -> ended", f.trySetStatus(pe, "ended"))
	})
}

// TestProfileEndedAt covers requirement 3: ended_at is set exactly when the
// status is 'ended'.
func TestProfileEndedAt(t *testing.T) {
	f := newFx(t)
	org := f.org()

	t.Run("insert", func(t *testing.T) {
		h := f.user()
		requireMF004(t, "ended without ended_at",
			f.insertProfile(f.profileEntity(&org), h, &org, "ended", nil))
		requireMF004(t, "active with ended_at",
			f.insertProfile(f.profileEntity(&org), h, &org, "active", now()))
		requireMF004(t, "invited with ended_at",
			f.insertProfile(f.profileEntity(&org), h, &org, "invited", now()))
		requireOK(t, "ended with ended_at",
			f.insertProfile(f.profileEntity(&org), h, &org, "ended", now()))
	})

	t.Run("update", func(t *testing.T) {
		pe := f.partyProfile(f.user(), org, "active")
		requireMF004(t, "status ended without ended_at",
			f.try(`UPDATE public.profiles SET status = 'ended' WHERE entity_id = $1`, pe))
		requireMF004(t, "ended_at set on an active profile",
			f.try(`UPDATE public.profiles SET ended_at = now() WHERE entity_id = $1`, pe))
		requireOK(t, "status ended with ended_at",
			f.try(`UPDATE public.profiles SET status = 'ended', ended_at = now() WHERE entity_id = $1`, pe))
		requireMF004(t, "ended_at cleared on an ended profile",
			f.try(`UPDATE public.profiles SET ended_at = NULL WHERE entity_id = $1`, pe))
	})

	t.Run("ended_at and end_reason are frozen once ended", func(t *testing.T) {
		pe := f.partyProfile(f.user(), org, "active")
		requireOK(t, "end with reason",
			f.try(`UPDATE public.profiles SET status = 'ended', ended_at = now() - interval '1 hour', end_reason = 'first' WHERE entity_id = $1`, pe))
		requireMF004(t, "repeat ended update overwriting ended_at",
			f.try(`UPDATE public.profiles SET status = 'ended', ended_at = now() WHERE entity_id = $1`, pe))
		requireMF004(t, "repeat ended update overwriting end_reason",
			f.try(`UPDATE public.profiles SET status = 'ended', end_reason = 'second' WHERE entity_id = $1`, pe))
		var unchanged bool
		if err := f.tx.QueryRow(f.ctx, `SELECT ended_at < now() - interval '30 minutes' AND end_reason = 'first' FROM public.profiles WHERE entity_id = $1`, pe).Scan(&unchanged); err != nil || !unchanged {
			t.Errorf("ended_at/end_reason changed (err %v, unchanged %v)", err, unchanged)
		}
	})
}

// TestProfileOwnerIsOwnershipSubject covers requirement 3: the profile
// entity's owner equals the profile's ownership subject (MF003), for each
// profile kind.
func TestProfileOwnerIsOwnershipSubject(t *testing.T) {
	f := newFx(t)
	user := f.user()
	party := f.org()
	otherParty := f.org()
	saOwner := f.org()

	t.Run("party profile", func(t *testing.T) {
		requireMF003(t, "owner NULL",
			f.insertProfile(f.profileEntity(nil), user, &party, "invited", nil))
		requireMF003(t, "owner is another party",
			f.insertProfile(f.profileEntity(&otherParty), user, &party, "invited", nil))
		requireMF003(t, "owner is the holder",
			f.insertProfile(f.profileEntity(&user), user, &party, "invited", nil))
		requireOK(t, "owner is the party",
			f.insertProfile(f.profileEntity(&party), user, &party, "invited", nil))
	})

	t.Run("user personal profile", func(t *testing.T) {
		h := f.user()
		requireMF003(t, "owner NULL", f.insertProfile(f.profileEntity(nil), h, nil, "active", nil))
		requireMF003(t, "owner is an organization", f.insertProfile(f.profileEntity(&party), h, nil, "active", nil))
		requireOK(t, "owner is the holder", f.insertProfile(f.profileEntity(&h), h, nil, "active", nil))
	})

	t.Run("service account personal profile", func(t *testing.T) {
		// A service account row without its profile yet (the profile is what is
		// under test; the rolled-back transaction never reaches the commit check).
		sa2 := f.entity("service_account", &saOwner, nil)
		f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, sa2)
		f.exec(`INSERT INTO public.service_accounts (entity_id, label) VALUES ($1, $2)`, sa2, newSlug("sa"))
		requireMF003(t, "owner NULL", f.insertProfile(f.profileEntity(nil), sa2, nil, "active", nil))
		// The account itself is outside the owner domain, so the entity-level rule
		// refuses such a profile entity before the profile row exists.
		_, err := f.tryEntity("profile", &sa2, nil)
		requireMF003(t, "profile entity owned by the account itself", err)
		requireMF003(t, "owner is another organization", f.insertProfile(f.profileEntity(&party), sa2, nil, "active", nil))
		requireOK(t, "owner is the account's owner", f.insertProfile(f.profileEntity(&saOwner), sa2, nil, "active", nil))
	})

	t.Run("system actor personal profile", func(t *testing.T) {
		h := f.entity("system_actor", nil, nil)
		f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, h)
		f.exec(`INSERT INTO public.system_actors (entity_id, slug, name) VALUES ($1, $2, 'x')`, h, newSlug("actor"))
		requireMF003(t, "owner is an organization", f.insertProfile(f.profileEntity(&party), h, nil, "active", nil))
		requireMF003(t, "owner is a user", f.insertProfile(f.profileEntity(&user), h, nil, "active", nil))
		requireOK(t, "owner NULL", f.insertProfile(f.profileEntity(nil), h, nil, "active", nil))
	})
}

// commitErr runs build inside a real transaction and returns the commit
// error. build must leave the transaction open.
func commitErr(t *testing.T, build func(f *fx)) error {
	t.Helper()
	f := newFx(t)
	build(f)
	return f.tx.Commit(f.ctx)
}

// TestMachinePrincipalProfileDeferredCheck covers requirement 4: a service
// account or system actor without exactly one (personal) profile fails at
// commit; with one, it commits.
func TestMachinePrincipalProfileDeferredCheck(t *testing.T) {
	newServiceAccount := func(f *fx, owner int64) int64 {
		id := f.entity("service_account", &owner, nil)
		f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, id)
		f.exec(`INSERT INTO public.service_accounts (entity_id, label) VALUES ($1, $2)`, id, newSlug("sa"))
		return id
	}
	newSystemActor := func(f *fx) int64 {
		id := f.entity("system_actor", nil, nil)
		f.exec(`INSERT INTO public.principals (entity_id) VALUES ($1)`, id)
		f.exec(`INSERT INTO public.system_actors (entity_id, slug, name) VALUES ($1, $2, 'x')`, id, newSlug("actor"))
		return id
	}

	t.Run("service account without a profile fails at commit", func(t *testing.T) {
		err := commitErr(t, func(f *fx) { newServiceAccount(f, f.org()) })
		requireMF004(t, "service account with no profile", err)
	})

	t.Run("system actor without a profile fails at commit", func(t *testing.T) {
		err := commitErr(t, func(f *fx) { newSystemActor(f) })
		requireMF004(t, "system actor with no profile", err)
	})

	t.Run("service account with its personal profile commits", func(t *testing.T) {
		err := commitErr(t, func(f *fx) {
			sa := newServiceAccount(f, f.org())
			f.personalProfile(sa)
		})
		requireOK(t, "service account with a personal profile", err)
	})

	t.Run("profile added later in the same transaction satisfies the check", func(t *testing.T) {
		err := commitErr(t, func(f *fx) {
			owner := f.org()
			sa := newServiceAccount(f, owner)
			other := newServiceAccount(f, owner)
			f.personalProfile(other)
			f.personalProfile(sa)
		})
		requireOK(t, "profiles created after both principals", err)
	})

	t.Run("system actor with its personal profile commits", func(t *testing.T) {
		err := commitErr(t, func(f *fx) {
			actor := newSystemActor(f)
			f.personalProfile(actor)
		})
		requireOK(t, "system actor with a personal profile", err)
	})

	t.Run("a suspended personal profile still counts", func(t *testing.T) {
		// The check counts profile rows regardless of status.
		err := commitErr(t, func(f *fx) {
			sa := newServiceAccount(f, f.org())
			pe := f.personalProfile(sa)
			f.setStatus(pe, "suspended")
		})
		requireOK(t, "service account with a suspended personal profile", err)
	})

	t.Run("a user is not checked", func(t *testing.T) {
		err := commitErr(t, func(f *fx) { f.user() })
		requireOK(t, "user with no profile", err)
	})

	t.Run("SET CONSTRAINTS IMMEDIATE surfaces the same failure inside the transaction", func(t *testing.T) {
		f := newFx(t)
		newServiceAccount(f, f.org())
		requireMF004(t, "immediate check of a profile-less service account",
			f.try(`SET CONSTRAINTS principals_machine_personal_profile IMMEDIATE`))
	})
}

// TestMachinePrincipalProfileDeletion covers invariant 7 on profile DELETE:
// deleting a machine principal's sole profile fails at commit, while deleting
// the entity, principal and profile together commits.
func TestMachinePrincipalProfileDeletion(t *testing.T) {
	cases := map[string]struct {
		make    func(f *fx) int64
		subtype string
	}{
		"service account": {func(f *fx) int64 { id, _ := f.serviceAccount(f.org()); return id }, "service_accounts"},
		"system actor":    {func(f *fx) int64 { id, _ := f.systemActor(); return id }, "system_actors"},
	}
	for name, c := range cases {
		t.Run(name+" sole profile deletion fails at commit", func(t *testing.T) {
			err := commitErr(t, func(f *fx) {
				id := c.make(f)
				f.exec(`DELETE FROM public.profiles WHERE holder_id = $1`, id)
			})
			requireMF004(t, name+" without its profile", err)
		})
		t.Run(name+" deleted together with its profile commits", func(t *testing.T) {
			err := commitErr(t, func(f *fx) {
				id := c.make(f)
				f.exec(`DELETE FROM public.profiles WHERE holder_id = $1`, id)
				f.exec(`DELETE FROM public.`+c.subtype+` WHERE entity_id = $1`, id)
				f.exec(`DELETE FROM public.principals WHERE entity_id = $1`, id)
				f.exec(`DELETE FROM public.entities WHERE id = $1`, id)
			})
			requireOK(t, name+" removed with its profile", err)
		})
	}
}
