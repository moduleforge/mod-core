package authz

import (
	"net/http"

	"github.com/moduleforge/core-api/apiresp"
)

// RequireAuth is HTTP middleware that enforces stage 1 of the error-precedence
// rule (401 unauthenticated) before any handler code runs. See
// docs/mf-standards/architecture/http-error-precedence.md.
//
// It calls RequireAuthenticated on the request context; when the context has no
// opctx.AuthContext, the AuthContext is Anonymous, or its ProfileID is not
// positive (a zero-value AuthContext fails closed), it writes the standard
// 401 "unauthenticated" envelope via apiresp.WriteError and does not call next.
// Otherwise it calls next with the request unchanged. Behavior change: the
// anonymous actor no longer passes this gate; any other installed AuthContext
// with a positive ProfileID (normal, impersonating, system actor) counts as authenticated.
//
// Mount it after the middleware that populates opctx (the AuthContext), and
// apply it only to route groups that require authentication; public routes must
// not get it. It works as r.Use(authz.RequireAuth) on a chi router or group and
// as a plain http.Handler wrapper.
func RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := RequireAuthenticated(r.Context()); err != nil {
			apiresp.WriteError(w, r, err)
			return
		}
		next.ServeHTTP(w, r)
	})
}
