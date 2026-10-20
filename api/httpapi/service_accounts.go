package httpapi

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/service"
)

// createServiceAccountRequest is the body for POST /entities/service-accounts.
// app_uuid binds the account to an app and owner_uuid names its owner (a user
// or legal entity); both are optional, and the owner defaults to the acting
// profile's ownership subject.
type createServiceAccountRequest struct {
	Label     string  `json:"label"`
	AppUUID   *string `json:"app_uuid"`
	OwnerUUID *string `json:"owner_uuid"`
}

// parseOptionalUUID parses an optional body uuid field. A nil or null value is
// absent; a present value that is not a UUID is a stateless 400 naming field.
func parseOptionalUUID(field string, value *string) (*uuid.UUID, error) {
	if value == nil {
		return nil, nil
	}
	id, err := apiresp.ParseUUIDParam(field, *value)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// createServiceAccount handles POST /entities/service-accounts. The acting
// profile must be held by a user and authorized to create service accounts in
// the owner (see service.ServiceAccountService.Create).
func (h *handlers) createServiceAccount(w http.ResponseWriter, r *http.Request) {
	var req createServiceAccountRequest
	if !apiresp.DecodeJSON(w, r, &req) {
		return
	}

	// Stateless checks (blank label, malformed uuids) run before the service's
	// authorization so an unauthorized caller sees the 400, not a 403
	// (401 -> 400 -> 403 -> 404).
	if strings.TrimSpace(req.Label) == "" {
		apiresp.WriteError(w, r, apiresp.InvalidInput(apiresp.FieldError{
			Field:   "label",
			Code:    "service_accounts.label_required",
			Message: "label is required",
		}))
		return
	}
	appUUID, err := parseOptionalUUID("app_uuid", req.AppUUID)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}
	ownerUUID, err := parseOptionalUUID("owner_uuid", req.OwnerUUID)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	in := service.CreateServiceAccountInput{Label: req.Label, AppUUID: appUUID, OwnerUUID: ownerUUID}

	// The service manages its own transaction internally via txhelper.Run.
	created, err := h.d.Services.ServiceAccount.Create(r.Context(), h.d.Services.Querier(), in)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	apiresp.WriteJSON(w, http.StatusCreated, map[string]any{
		"uuid":         created.UUID.String(),
		"label":        created.ServiceAccount.Label,
		"profile_uuid": created.ProfileUUID.String(),
	})
}

// getServiceAccount handles GET /entities/service-accounts/{uuid} (admin only).
func (h *handlers) getServiceAccount(w http.ResponseWriter, r *http.Request) {
	entityUUID, err := apiresp.ParseUUIDParam("uuid", chi.URLParam(r, "uuid"))
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	view, err := h.d.Services.ServiceAccount.GetByEntityUUID(r.Context(), h.d.Services.Querier(), entityUUID)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	apiresp.WriteJSON(w, http.StatusOK, entityViewResponse(view))
}

// updateServiceAccountRequest is the body for PUT /entities/service-accounts/{uuid}.
type updateServiceAccountRequest struct {
	Label *string `json:"label"`
}

// updateServiceAccount handles PUT /entities/service-accounts/{uuid} (admin only).
func (h *handlers) updateServiceAccount(w http.ResponseWriter, r *http.Request) {
	entityUUID, err := apiresp.ParseUUIDParam("uuid", chi.URLParam(r, "uuid"))
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	var req updateServiceAccountRequest
	if !apiresp.DecodeJSON(w, r, &req) {
		return
	}

	// Stateless blank-label check on a present label runs before the service's
	// AuthorizeResolve so an unauthorized caller sees the 400, not a 403
	// (401 -> 400 -> 403 -> 404). An absent (null) label stays a no-op.
	if req.Label != nil && strings.TrimSpace(*req.Label) == "" {
		apiresp.WriteError(w, r, apiresp.InvalidInput(apiresp.FieldError{
			Field:   "label",
			Code:    "service_accounts.label_required",
			Message: "label is required",
		}))
		return
	}

	in := service.UpdateServiceAccountInput{Label: req.Label}

	if err := h.d.Services.ServiceAccount.UpdateByEntityUUID(
		r.Context(),
		h.d.Services.Querier(),
		entityUUID,
		in,
	); err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	view, err := h.d.Services.ServiceAccount.GetByEntityUUID(r.Context(), h.d.Services.Querier(), entityUUID)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	apiresp.WriteJSON(w, http.StatusOK, entityViewResponse(view))
}
