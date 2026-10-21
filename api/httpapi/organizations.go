package httpapi

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/moduleforge/core-api/apiresp"
	"github.com/moduleforge/core-api/service"
)

// createOrganizationRequest is the body for POST /entities/organizations.
type createOrganizationRequest struct {
	LegalName          string `json:"legal_name"`
	LegalForm          string `json:"legal_form"`
	Jurisdiction       string `json:"jurisdiction"`
	RegistrationNumber string `json:"registration_number"`
	TaxID              string `json:"tax_id,omitempty"` // optional plaintext; "" means not recorded
}

// createOrganization handles POST /entities/organizations.
func (h *handlers) createOrganization(w http.ResponseWriter, r *http.Request) {
	var req createOrganizationRequest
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

	// legal_form is stateless too: a missing or unrecognized value is a 400
	// before the service authorizes.
	if !service.ValidOrganizationLegalForm(strings.TrimSpace(req.LegalForm)) {
		apiresp.WriteError(w, r, service.OrganizationLegalFormInvalid())
		return
	}

	in := service.CreateOrganizationInput{
		LegalName:          req.LegalName,
		LegalForm:          req.LegalForm,
		Jurisdiction:       req.Jurisdiction,
		RegistrationNumber: req.RegistrationNumber,
		TaxID:              req.TaxID,
	}

	// The service manages its own transaction internally via txhelper.Run.
	org, entityUUID, err := h.d.Services.Organization.Create(r.Context(), h.d.Services.Querier(), in)
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	resp := map[string]any{
		"uuid":                entityUUID.String(),
		"kind":                "organization",
		"legal_name":          org.LegalName,
		"legal_form":          org.LegalForm,
		"jurisdiction":        org.Jurisdiction.String,
		"registration_number": org.RegistrationNumber.String,
	}
	// The creating caller always sees the tax_id they just wrote, if one was supplied.
	if taxID := strings.TrimSpace(req.TaxID); taxID != "" {
		resp["tax_id"] = taxID
		resp["tax_id_type"] = "TIN"
	}
	apiresp.WriteJSON(w, http.StatusCreated, resp)
}

// getOrganization handles GET /entities/organizations/{uuid}.
func (h *handlers) getOrganization(w http.ResponseWriter, r *http.Request) {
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

// updateOrganizationRequest is the body for PUT /entities/organizations/{uuid}.
// TaxID uses three-state semantics: nil (field absent) = unchanged, pointer-to-""
// = clear, non-empty pointer = set.
type updateOrganizationRequest struct {
	LegalName          *string `json:"legal_name"`
	LegalForm          *string `json:"legal_form"`
	Jurisdiction       *string `json:"jurisdiction"`
	RegistrationNumber *string `json:"registration_number"`
	TaxID              *string `json:"tax_id"` // nil = unchanged, "" = clear, else set
}

// updateOrganization handles PUT /entities/organizations/{uuid}.
func (h *handlers) updateOrganization(w http.ResponseWriter, r *http.Request) {
	entityUUID, err := apiresp.ParseUUIDParam("uuid", chi.URLParam(r, "uuid"))
	if err != nil {
		apiresp.WriteError(w, r, err)
		return
	}

	var req updateOrganizationRequest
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

	if req.LegalForm != nil && !service.ValidOrganizationLegalForm(strings.TrimSpace(*req.LegalForm)) {
		apiresp.WriteError(w, r, service.OrganizationLegalFormInvalid())
		return
	}

	in := service.UpdateOrganizationInput{
		LegalName:          req.LegalName,
		LegalForm:          req.LegalForm,
		Jurisdiction:       req.Jurisdiction,
		RegistrationNumber: req.RegistrationNumber,
		TaxID:              req.TaxID,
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
