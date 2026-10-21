package types

import (
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
)

// OwnerDomainSQLState is the SQLSTATE raised when an entity's owner falls
// outside the owner domain: the owner is not a user or legal_entity, a
// service account's owner is NULL or itself, or a profile's owner is not its
// ownership subject (the entities_owner_within_domain trigger and the profiles
// ownership check in model/migrations/0001_baseline.sql). It is a custom code
// in the same non-standard class as DeprecatedTypeSQLState.
const OwnerDomainSQLState = "MF003"

// ProfileInvariantSQLState is the SQLSTATE raised when a profile invariant is
// violated: wrong holder type, personal-profile status, illegal status
// transition, holder or party change, or a not-a-profile argument.
const ProfileInvariantSQLState = "MF004"

// PlatformSettingsSQLState is the SQLSTATE raised when a platform-settings
// invariant is violated: the operator party is already set, or the singleton
// row is deleted.
const PlatformSettingsSQLState = "MF005"

// IsOwnerDomainError reports whether err is (or wraps) the Postgres error
// raised for an owner-domain violation.
func IsOwnerDomainError(err error) bool {
	return hasSQLState(err, OwnerDomainSQLState)
}

// IsProfileInvariantError reports whether err is (or wraps) the Postgres
// error raised for a profile invariant violation.
func IsProfileInvariantError(err error) bool {
	return hasSQLState(err, ProfileInvariantSQLState)
}

// IsPlatformSettingsError reports whether err is (or wraps) the Postgres
// error raised for a platform-settings invariant violation.
func IsPlatformSettingsError(err error) bool {
	return hasSQLState(err, PlatformSettingsSQLState)
}

func hasSQLState(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
