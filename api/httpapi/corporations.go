package httpapi

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/service"
)

// TODO(organization-service-and-http): rename this file, the /corporations
// routes, the request types and the "ein" field to their organization forms,
// and add legal_form and registration_number.

// createCorporationRequest is the body for POST /entities/corporations.
type createCorporationRequest struct {
	LegalName    string `json:"legal_name"`
	Jurisdiction string `json:"jurisdiction"`
	EIN          string `json:"ein,omitempty"` // optional plaintext; "" means not recorded
}

// createCorporation handles POST /entities/corporations (admin only).
func (h *handlers) createCorporation(w http.ResponseWriter, r *http.Request) {
	var req createCorporationRequest
	if !apiresp.DecodeJSON(w, r, &req) {
		return
	}

	// Stateless blank-name check runs before the service's AuthorizeType so an
	// unauthorized caller sees the 400, not a 403 (401 -> 400 -> 403 -> 404).
	if strings.TrimSpace(req.LegalName) == "" {
		apiresp.WriteError(w, r, apiresp.InvalidInput(apiresp.FieldError{
			Field:   "legal_name",
			Code:    "organizations.legal_name_required",
			Message: "legal_name is required",
		}))
		return
	}

	in := service.CreateOrganizationInput{
		LegalName:    req.LegalName,
		Jurisdiction: req.Jurisdiction,
		TaxID:        req.EIN,
	}

	// The service manages its own transaction internally via txhelper.Run.
	org, entityUUID, err := h.d.Services.Organization.Create(r.Context(), h.d.Services.Querier(), in)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	resp := map[string]any{
		"uuid":         entityUUID.String(),
		"kind":         "organization",
		"legal_name":   org.LegalName,
		"jurisdiction": org.Jurisdiction.String,
	}
	// Admin callers always see the tax_id they just wrote, if one was supplied.
	if req.EIN != "" {
		resp["tax_id"] = req.EIN
		resp["tax_id_type"] = "EIN"
	}
	apiresp.WriteJSON(w, http.StatusCreated, resp)
}

// getCorporation handles GET /entities/corporations/{uuid}.
func (h *handlers) getCorporation(w http.ResponseWriter, r *http.Request) {
	entityUUID, err := apiresp.ParseUUIDParam("uuid", chi.URLParam(r, "uuid"))
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	view, err := h.d.Services.Organization.GetByEntityUUID(r.Context(), h.d.Services.Querier(), entityUUID)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	apiresp.WriteJSON(w, http.StatusOK, entityViewResponse(view))
}

// updateCorporationRequest is the body for PUT /entities/corporations/{uuid}.
// EIN uses three-state semantics: nil (field absent) = unchanged, pointer-to-""
// = clear, non-empty pointer = set.
type updateCorporationRequest struct {
	LegalName    *string `json:"legal_name"`
	Jurisdiction *string `json:"jurisdiction"`
	EIN          *string `json:"ein"` // nil = unchanged, "" = clear, else set
}

// updateCorporation handles PUT /entities/corporations/{uuid} (admin only).
func (h *handlers) updateCorporation(w http.ResponseWriter, r *http.Request) {
	entityUUID, err := apiresp.ParseUUIDParam("uuid", chi.URLParam(r, "uuid"))
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	var req updateCorporationRequest
	if !apiresp.DecodeJSON(w, r, &req) {
		return
	}

	// Stateless blank-name check on a present field runs before the service's
	// AuthorizeResolve so an unauthorized caller sees the 400, not a 403
	// (401 -> 400 -> 403 -> 404). An absent (null) legal_name stays a no-op.
	if req.LegalName != nil && strings.TrimSpace(*req.LegalName) == "" {
		apiresp.WriteError(w, r, apiresp.InvalidInput(apiresp.FieldError{
			Field:   "legal_name",
			Code:    "organizations.legal_name_required",
			Message: "legal_name is required",
		}))
		return
	}

	in := service.UpdateOrganizationInput{
		LegalName:    req.LegalName,
		Jurisdiction: req.Jurisdiction,
		TaxID:        req.EIN,
	}

	if err := h.d.Services.Organization.UpdateByEntityUUID(
		r.Context(),
		h.d.Services.Querier(),
		entityUUID,
		in,
	); err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	view, err := h.d.Services.Organization.GetByEntityUUID(r.Context(), h.d.Services.Querier(), entityUUID)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	apiresp.WriteJSON(w, http.StatusOK, entityViewResponse(view))
}
