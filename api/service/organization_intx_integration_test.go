//go:build integration

package service_test

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/moduleforge/core-api/observer"
	"github.com/moduleforge/core-api/service"
	"github.com/moduleforge/core-model/dblock"
)

// orgInTxAuthz counts every authorization call.
type orgInTxAuthz struct{ calls *int }

func (a orgInTxAuthz) Authorize(context.Context, string, *int64) error {
	*a.calls++
	return nil
}

// orgInTxObserver records in-tx and post-commit create observations.
type orgInTxObserver struct {
	mu          sync.Mutex
	inTx        []int64
	afterCommit int
}

func (o *orgInTxObserver) Observe(_ context.Context, _ pgx.Tx, op, resource string, id *int64, _, _ any) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if op == "create" && resource == "organization" && id != nil {
		o.inTx = append(o.inTx, *id)
	}
	return nil
}

func (o *orgInTxObserver) ObserveAfterCommit(context.Context, string, string, *int64, any) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.afterCommit++
}

// TestOrganizationCreateInTx creates organizations inside a caller transaction
// with WithoutOwner and WithOwner, without any Authorizer call, and checks the
// stored rows, the encrypted tax_id, the in-tx observation and that nothing is
// visible before commit.
func TestOrganizationCreateInTx(t *testing.T) {
	var azCalls int
	obs := &orgInTxObserver{}
	svcs := idinvServices(t, orgInTxAuthz{calls: &azCalls}, observer.NewObserverGroup(obs))
	orgSvc := svcs.Organization.(*service.OrganizationService)
	user := idinvUser(t)
	ctx := user.ctx()

	type result struct {
		id        int64
		name, tax string
	}
	create := func(t *testing.T, name, tax string, opts ...service.CreateOption) (result, pgx.Tx) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
		org, _, id, err := orgSvc.CreateInTx(ctx, tx, service.CreateOrganizationInput{
			LegalName: "  " + name + "  ", LegalForm: "corporation", Jurisdiction: " ", TaxID: " " + tax + " ",
		}, opts...)
		if err != nil {
			t.Fatalf("CreateInTx: %v", err)
		}
		if org.EntityID != id {
			t.Fatalf("organization entity id %d != returned id %d", org.EntityID, id)
		}
		return result{id: id, name: strings.TrimSpace(name), tax: tax}, tx
	}

	assertStored := func(t *testing.T, r result) {
		t.Helper()
		var legalName string
		var jurisdiction *string
		var blob []byte
		if err := pool.QueryRow(context.Background(),
			`SELECT legal_name, jurisdiction, tax_id FROM organizations WHERE entity_id = $1`, r.id).
			Scan(&legalName, &jurisdiction, &blob); err != nil {
			t.Fatalf("read organization: %v", err)
		}
		if legalName != r.name {
			t.Errorf("legal_name = %q; want %q", legalName, r.name)
		}
		if jurisdiction != nil {
			t.Errorf("jurisdiction = %q; want NULL", *jurisdiction)
		}
		if len(blob) == 0 || strings.Contains(string(blob), r.tax) {
			t.Errorf("tax_id column = %q; want a non-empty encrypted blob", blob)
		}
		plain, err := orgSvc.GetDecryptedTaxID(context.Background(), svcs.Querier(), r.id)
		if err != nil || plain != r.tax {
			t.Errorf("decrypted tax_id = %q, %v; want %q", plain, err, r.tax)
		}
	}

	exists := func(id int64) bool {
		return idinvCount(t, `SELECT count(*) FROM organizations WHERE entity_id = $1`, id) == 1
	}

	t.Run("WithoutOwner", func(t *testing.T) {
		azBefore := azCalls
		r, tx := create(t, uniqueMarker("OrgNoOwner"), "11-1111111", service.WithoutOwner())
		if exists(r.id) {
			t.Error("organization visible before commit")
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
		assertStored(t, r)
		idinvWantOwner(t, "ownerless org", r.id, nil, user.profileID)
		if azCalls != azBefore {
			t.Errorf("Authorizer called %d time(s) by CreateInTx; want 0", azCalls-azBefore)
		}
		obs.mu.Lock()
		defer obs.mu.Unlock()
		if !containsID(obs.inTx, r.id) {
			t.Error("in-tx create observation missing")
		}
		if obs.afterCommit != 0 {
			t.Error("CreateInTx must not call ObserveAfterCommit")
		}
	})

	t.Run("WithOwner", func(t *testing.T) {
		azBefore := azCalls
		r, tx := create(t, uniqueMarker("OrgOwned"), "22-2222222", service.WithOwner(user.holderID))
		if exists(r.id) {
			t.Error("organization visible before commit")
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
		assertStored(t, r)
		idinvWantOwner(t, "owned org", r.id, &user.holderID, user.profileID)
		if azCalls != azBefore {
			t.Errorf("Authorizer called %d time(s) by CreateInTx; want 0", azCalls-azBefore)
		}
	})

	t.Run("rollback discards", func(t *testing.T) {
		r, tx := create(t, uniqueMarker("OrgRolledBack"), "33-3333333", service.WithoutOwner())
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
		if exists(r.id) {
			t.Error("organization survived rollback")
		}
	})
}

func containsID(ids []int64, id int64) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

// TestProfilePolicyConfirmationsPartyIDIndex asserts the baseline defines an
// index leading with party_id on profile_policy_confirmations (the primary key
// leads with profile_id).
func TestProfilePolicyConfirmationsPartyIDIndex(t *testing.T) {
	var def string
	err := pool.QueryRow(context.Background(), `
SELECT indexdef FROM pg_indexes
WHERE schemaname = 'public' AND tablename = 'profile_policy_confirmations'
  AND indexname = 'profile_policy_confirmations_party_id_idx'`).Scan(&def)
	if err != nil {
		t.Fatalf("party_id index missing: %v", err)
	}
	if !strings.Contains(def, "(party_id)") {
		t.Errorf("index definition = %q; want it on (party_id)", def)
	}
}

// TestProfileByEntityIDForUpdate locks a profile row through the dblock
// package and proves a second transaction cannot lock it until the first ends.
func TestProfileByEntityIDForUpdate(t *testing.T) {
	user := idinvUser(t)
	ctx := context.Background()

	tx1, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx1.Rollback(ctx) //nolint:errcheck // best-effort
	p, err := dblock.New(tx1).GetProfileByEntityIDForUpdate(ctx, user.profileID)
	if err != nil {
		t.Fatalf("GetProfileByEntityIDForUpdate: %v", err)
	}
	if p.EntityID != user.profileID || p.HolderID != user.holderID {
		t.Errorf("profile = %+v; want entity %d held by %d", p, user.profileID, user.holderID)
	}
	want, err := coreQ.GetProfileByEntityID(ctx, user.profileID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dblock.Profile(want), p) {
		t.Errorf("locked row %+v differs from GetProfileByEntityID %+v", p, want)
	}

	tx2, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback(ctx) //nolint:errcheck // best-effort
	if _, err := tx2.Exec(ctx, `SELECT entity_id FROM profiles WHERE entity_id = $1 FOR UPDATE NOWAIT`, user.profileID); err == nil {
		t.Error("second transaction locked the row while the first held it FOR UPDATE")
	}
}
