package httpapi

// Identities shared by the order test suites (apps, entities, field crypto
// keys). The admin/owner may act; the stranger is authenticated but never
// allowed.
const (
	orderAdminID    int64 = 1
	orderOwnerID    int64 = 1
	orderStrangerID int64 = 2
	// orderUserID is the user entity holding the owner's and the stranger's
	// personal profiles in the entity order fixture.
	orderUserID int64 = 900
)
