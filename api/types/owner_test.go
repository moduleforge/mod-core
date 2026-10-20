package types_test

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/moduleforge/core-api/types"
)

func TestSQLStateHelpers(t *testing.T) {
	helpers := []struct {
		name  string
		code  string
		other string
		is    func(error) bool
	}{
		{"owner domain", types.OwnerDomainSQLState, types.ProfileInvariantSQLState, types.IsOwnerDomainError},
		{"profile invariant", types.ProfileInvariantSQLState, types.PlatformSettingsSQLState, types.IsProfileInvariantError},
		{"platform settings", types.PlatformSettingsSQLState, types.OwnerDomainSQLState, types.IsPlatformSettingsError},
	}
	for _, h := range helpers {
		cases := []struct {
			name string
			err  error
			want bool
		}{
			{"nil", nil, false},
			{"plain", fmt.Errorf("boom"), false},
			{"deprecated type code", &pgconn.PgError{Code: types.DeprecatedTypeSQLState}, false},
			{"other mod-core code", &pgconn.PgError{Code: h.other}, false},
			{"direct", &pgconn.PgError{Code: h.code}, true},
			{"wrapped", fmt.Errorf("ctx: %w", &pgconn.PgError{Code: h.code}), true},
		}
		for _, c := range cases {
			if got := h.is(c.err); got != c.want {
				t.Errorf("%s/%s: got %v, want %v", h.name, c.name, got, c.want)
			}
		}
	}
}

func TestSQLStateCodes(t *testing.T) {
	want := map[string]string{
		"owner domain":      "MF003",
		"profile invariant": "MF004",
		"platform settings": "MF005",
	}
	got := map[string]string{
		"owner domain":      types.OwnerDomainSQLState,
		"profile invariant": types.ProfileInvariantSQLState,
		"platform settings": types.PlatformSettingsSQLState,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %s, want %s", k, got[k], w)
		}
	}
}
