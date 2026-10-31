// Package httpapi exposes a mountable chi subrouter serving core entity routes.
// Consumers call NewRouter(deps) and mount the returned router under their
// preferred path prefix (typically /v1).
package httpapi

import (
	"time"

	"github.com/moduleforge/core-api/service"
	"github.com/moduleforge/core-api/types"
	coredb "github.com/moduleforge/core-model/db"
)

// entityViewResponse converts a service.EntityView into a JSON-serialisable
// map. Used by entity-CRUD handlers that return the resolved view after a
// mutation or lookup. The "kind" JSON key carries the fundamental_type_slug.
// A kind without a dedicated view renders as just kind and uuid. Other
// entities are referenced by uuid; internal ids never appear.
// Tax-id fields are included when non-empty; access-control is enforced by
// the Authorizer before this function is reached.
func entityViewResponse(p service.EntityView) map[string]any {
	resp := map[string]any{
		"kind": p.Kind,
	}

	if p.Entity.Uuid != (coredb.GetEntityByUUIDRow{}).Uuid {
		resp["uuid"] = p.Entity.Uuid.String()
	}

	switch p.Kind {
	case "natural_person":
		if np := p.NaturalPerson; np != nil {
			resp["given_name"] = np.GivenName.String
			resp["family_name"] = np.FamilyName.String
		}
	case "organization":
		if org := p.Organization; org != nil {
			resp["legal_name"] = org.LegalName
			resp["legal_form"] = org.LegalForm
			resp["jurisdiction"] = org.Jurisdiction.String
			resp["registration_number"] = org.RegistrationNumber.String
		}
	case "service_account":
		if sa := p.ServiceAccount; sa != nil {
			resp["label"] = sa.Label
			if sa.AppUUID != nil {
				resp["app_uuid"] = sa.AppUUID.String()
			}
			if sa.DisabledAt != nil {
				resp["disabled_at"] = sa.DisabledAt.UTC().Format(time.RFC3339)
			}
		}
	case "system_actor":
		if sa := p.SystemActor; sa != nil {
			resp["slug"] = sa.Slug
			resp["name"] = sa.Name
		}
	case "profile":
		if pv := p.Profile; pv != nil {
			resp["holder_uuid"] = pv.HolderUUID.String()
			if pv.PartyUUID != nil {
				resp["party_uuid"] = pv.PartyUUID.String()
			}
			resp["status"] = pv.Status
			resp["source"] = pv.Source
		}
	case types.SentinelSlug:
		// Internal ids (types.id, parent id, entity id) are never exposed.
		if ti := p.Type; ti != nil {
			resp["type_slug"] = ti.Slug
			resp["type_name"] = ti.Name
			resp["type_description"] = ti.Description
			resp["concrete"] = ti.Concrete
			if ti.DeprecatedAt != nil {
				resp["deprecated_at"] = ti.DeprecatedAt.UTC().Format(time.RFC3339)
			}
		}
	}

	// Include tax_id / tax_id_type when present. Authorization has already
	// been enforced by the Authorizer before this point, so any caller that
	// reaches here is permitted to see the full view.
	if p.TaxID != "" {
		resp["tax_id"] = p.TaxID
		resp["tax_id_type"] = p.TaxIDType
	}

	return resp
}
