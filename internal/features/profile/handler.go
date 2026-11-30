package profile

import (
	"errors"
	"net/http"
	"time"

	"hello/internal/authz"
	"hello/internal/httprequest"
	"hello/internal/stafffields"
	"hello/pkg/response"
)

// ProfileHandler adapts HTTP to ProfileService for the self-service endpoints.
// The acting staff ID always comes from the request context, never the URL.
// Unrecognised errors map to a literal "internal server error" 500.
type ProfileHandler struct {
	service *ProfileService
}

// NewProfileHandler returns a ProfileHandler backed by service, which must be
// non-nil.
func NewProfileHandler(service *ProfileService) *ProfileHandler {
	return &ProfileHandler{service: service}
}

// GetProfile serves GET /api/v1/profile: 401 without a staff identity, 404
// when the account no longer exists, 200 with the profile otherwise.
func (h *ProfileHandler) GetProfile(w http.ResponseWriter, r *http.Request) {
	staffID, ok := GetStaffIDFromContext(r.Context())
	if !ok || staffID == 0 {
		response.JSON(w, http.StatusUnauthorized, nil, "unauthorized")
		return
	}

	profile, err := h.service.GetProfile(r.Context(), staffID)
	if err != nil {
		if errors.Is(err, ErrProfileNotFound) {
			response.JSON(w, http.StatusNotFound, nil, err.Error())
			return
		}
		response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		return
	}

	response.JSON(w, http.StatusOK, toProfileResponse(profile), "success")
}

// UpdateProfile edits the authenticated account’s name or email.
func (h *ProfileHandler) UpdateProfile(w http.ResponseWriter, r *http.Request) {
	staffID, ok := GetStaffIDFromContext(r.Context())
	if !ok || staffID == 0 {
		response.JSON(w, http.StatusUnauthorized, nil, "unauthorized")
		return
	}

	var req UpdateProfileRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}

	if req.Name == "" && req.Email == "" {
		response.JSON(w, http.StatusBadRequest, nil, "at least one field (name or email) must be provided")
		return
	}

	profile, err := h.service.UpdateProfile(r.Context(), UpdateProfileParams{
		ID:    staffID,
		Name:  req.Name,
		Email: req.Email,
	})
	if err != nil {
		if authz.WriteError(w, err) {
			return
		}
		switch {
		case errors.Is(err, stafffields.ErrTextTooLong):
			response.JSON(w, http.StatusBadRequest, nil, err.Error())
		case errors.Is(err, ErrProfileNotFound):
			response.JSON(w, http.StatusNotFound, nil, err.Error())
		case errors.Is(err, ErrEmailAlreadyUsed):
			response.JSON(w, http.StatusConflict, nil, err.Error())
		default:
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		}
		return
	}

	response.JSON(w, http.StatusOK, toProfileResponse(profile), "profile updated")
}

// UpdatePassword verifies the current password and invalidates the account’s sessions after a successful change.
func (h *ProfileHandler) UpdatePassword(w http.ResponseWriter, r *http.Request) {
	staffID, ok := GetStaffIDFromContext(r.Context())
	if !ok || staffID == 0 {
		response.JSON(w, http.StatusUnauthorized, nil, "unauthorized")
		return
	}

	var req UpdatePasswordRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}

	if req.CurrentPassword == "" || req.NewPassword == "" {
		response.JSON(w, http.StatusBadRequest, nil, "current password and new password are required")
		return
	}

	if err := h.service.UpdatePassword(r.Context(), staffID, req.CurrentPassword, req.NewPassword); err != nil {
		if authz.WriteError(w, err) {
			return
		}
		switch {
		case errors.Is(err, ErrPasswordTooLong):
			response.JSON(w, http.StatusBadRequest, nil, err.Error())
		case errors.Is(err, ErrProfileNotFound):
			response.JSON(w, http.StatusNotFound, nil, err.Error())
		case errors.Is(err, ErrInvalidCredentials):
			response.JSON(w, http.StatusUnauthorized, nil, err.Error())
		default:
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		}
		return
	}

	response.JSON(w, http.StatusOK, nil, "password updated successfully")
}

// toProfileResponse maps the domain Profile to its wire shape, formatting
// timestamps as RFC3339 strings. p must be non-nil.
func toProfileResponse(p *Profile) ProfileResponse {
	return ProfileResponse{
		ID:        p.ID,
		RoleID:    p.RoleID,
		RoleName:  p.RoleName,
		Name:      p.Name,
		Email:     p.Email,
		IsActive:  p.IsActive,
		CreatedAt: p.CreatedAt.Format(time.RFC3339),
		UpdatedAt: p.UpdatedAt.Format(time.RFC3339),
	}
}
