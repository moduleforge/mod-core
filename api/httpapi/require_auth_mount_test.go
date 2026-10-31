package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/moduleforge/core-api/apiresp/ordertest"
	"github.com/moduleforge/core-api/observer"
)

// mountedRouters builds the three real routers the way a composing app does:
// NewRouter for /entities/*, and the two registrars onto one shared router.
func mountedRouters(t *testing.T) (core http.Handler, shared chi.Router) {
	t.Helper()
	// The entity order fixture's router is the real NewRouter over real
	// services and a seeded stub querier, so a request that clears the
	// RequireAuth gate reaches a handler that does not panic.
	core = newEntityOrderFixture().router

	apps := newTestAppsHandler(newAppsFakeQuerier(), &appsFakeAuthorizer{})
	fck := NewFieldCryptoKeyHandler(&fakeAppsDB{tx: &fakeAppsTx{}}, newFCKFakeQuerier(), &appsFakeAuthorizer{}, observer.NewObserverGroup(), nil)
	shared = chi.NewRouter()
	RegisterAppRoutes(shared, apps)
	RegisterFieldCryptoKeyRoutes(shared, fck)
	shared.Get("/peer/ping", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return core, shared
}

func do(h http.Handler, id ordertest.Identity, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req = req.WithContext(id(req.Context()))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

type mountedRoute struct {
	name   string
	h      http.Handler
	method string
	path   string
}

// allMountedRoutes lists every route of the three mounted groups.
func allMountedRoutes(core, shared http.Handler) []mountedRoute {
	const badUUID = "not-a-uuid"
	return []mountedRoute{
		{"core POST natural-persons", core, http.MethodPost, "/entities/natural-persons"},
		{"core GET natural-persons", core, http.MethodGet, "/entities/natural-persons/" + badUUID},
		{"core PUT natural-persons", core, http.MethodPut, "/entities/natural-persons/" + badUUID},
		{"core POST organizations", core, http.MethodPost, "/entities/organizations"},
		{"core GET organizations", core, http.MethodGet, "/entities/organizations/" + badUUID},
		{"core PUT organizations", core, http.MethodPut, "/entities/organizations/" + badUUID},
		{"core POST service-accounts", core, http.MethodPost, "/entities/service-accounts"},
		{"core GET service-accounts", core, http.MethodGet, "/entities/service-accounts/" + badUUID},
		{"core PUT service-accounts", core, http.MethodPut, "/entities/service-accounts/" + badUUID},
		{"core GET entity", core, http.MethodGet, "/entities/" + badUUID},
		{"core GET display-name", core, http.MethodGet, "/entities/" + badUUID + "/display-name"},
		{"core DELETE entity", core, http.MethodDelete, "/entities/" + badUUID},
		{"apps POST", shared, http.MethodPost, "/apps"},
		{"apps GET list", shared, http.MethodGet, "/apps"},
		{"apps GET one", shared, http.MethodGet, "/apps/" + badUUID},
		{"apps PUT", shared, http.MethodPut, "/apps/" + badUUID},
		{"apps DELETE", shared, http.MethodDelete, "/apps/" + badUUID},
		{"fck GET list", shared, http.MethodGet, "/field-crypto-keys"},
		{"fck POST rotations", shared, http.MethodPost, "/field-crypto-keys/rotations"},
		{"fck POST mark-compromised", shared, http.MethodPost, "/field-crypto-keys/not-a-number/mark-compromised"},
		{"fck PUT grace", shared, http.MethodPut, "/field-crypto-keys/not-a-number/grace"},
	}
}

// TestRequireAuthMounted_AnonymousIs401 proves the gate covers every route of
// every group, ahead of body parsing and path-UUID parsing: a malformed body
// and a malformed UUID are both 401 for an anonymous caller, never 400.
func TestRequireAuthMounted_AnonymousIs401(t *testing.T) {
	core, shared := mountedRouters(t)
	good := `{"slug":"a","name":"b"}`
	malformed := `{"slug":`

	routes := allMountedRoutes(core, shared)
	for _, rt := range routes {
		for _, body := range []string{malformed, good, ""} {
			t.Run(rt.name+"/body="+body, func(t *testing.T) {
				rec := do(rt.h, ordertest.Anonymous, rt.method, rt.path, body)
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("status: got %d, want 401 - body: %s", rec.Code, rec.Body.String())
				}
			})
		}
	}
}

// TestRequireAuthMounted_AnonymousActorIs401 proves the gate is anonymous-aware
// on every route: an AuthContext with Anonymous set is answered 401 exactly as
// a request with no AuthContext, ahead of body and path-UUID parsing.
func TestRequireAuthMounted_AnonymousActorIs401(t *testing.T) {
	core, shared := mountedRouters(t)
	for _, rt := range allMountedRoutes(core, shared) {
		for _, body := range []string{`{"slug":`, `{"slug":"a","name":"b"}`, ""} {
			t.Run(rt.name+"/body="+body, func(t *testing.T) {
				rec := do(rt.h, ordertest.AnonymousActor, rt.method, rt.path, body)
				if rec.Code != http.StatusUnauthorized {
					t.Fatalf("status: got %d, want 401 - body: %s", rec.Code, rec.Body.String())
				}
			})
		}
	}
}

// TestRequireAuthMounted_AuthContextPassesGate proves an authenticated
// AuthContext is never rejected with 401 on any route. The status past the gate
// is unconstrained here (400/403/404 from the stubbed deps are all fine). There
// is no panic guard: a handler panic fails the test rather than passing it.
func TestRequireAuthMounted_AuthContextPassesGate(t *testing.T) {
	core, shared := mountedRouters(t)
	for _, rt := range allMountedRoutes(core, shared) {
		t.Run(rt.name, func(t *testing.T) {
			rec := do(rt.h, ordertest.Profile(7), rt.method, rt.path, `{"slug":"a","name":"b"}`)
			if rec.Code == http.StatusUnauthorized {
				t.Fatalf("AuthContext got 401 - body: %s", rec.Body.String())
			}
		})
	}
}

// TestRequireAuthMounted_RegistrarDoesNotGatePeers proves the registrars scope
// RequireAuth to their own group: an unrelated route on the shared router
// stays reachable anonymously.
func TestRequireAuthMounted_RegistrarDoesNotGatePeers(t *testing.T) {
	_, shared := mountedRouters(t)
	for name, id := range map[string]ordertest.Identity{
		"no AuthContext":    ordertest.Anonymous,
		"anonymous context": ordertest.AnonymousActor,
	} {
		rec := do(shared, id, http.MethodGet, "/peer/ping", "")
		if rec.Code != http.StatusNoContent {
			t.Fatalf("peer route (%s): got %d, want 204 - body: %s", name, rec.Code, rec.Body.String())
		}
	}
}
