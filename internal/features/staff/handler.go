package staff

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"hello/internal/authz"
	"hello/internal/httprequest"
	"hello/internal/stafffields"
	"hello/pkg/response"
)

// Servicer is the service contract the handler depends on — the only
// handler-side interface in the codebase, kept as a testability seam. It
// must stay in sync with the concrete Service. Every method receives the
// request context carrying the acting staff identity.
type Servicer interface {
	// Create provisions a new staff account. See Service.Create for
	// the validation and error semantics.
	Create(ctx context.Context, params CreateStaffParams) (*Staff, error)

	// GetByID loads a single staff user by ID. See Service.GetByID.
	GetByID(ctx context.Context, id int64) (*Staff, error)

	// List returns a page of staff users, optionally filtered by a search
	// keyword. See Service.List.
	List(ctx context.Context, page, limit int32, search string) ([]Staff, int64, error)

	// Update applies a metadata update to an existing staff user. See
	// StaffService.Update.
	Update(ctx context.Context, params UpdateStaffParams) (*Staff, error)

	// UpdateStatus activates or deactivates a staff account. See
	// StaffService.UpdateStatus.
	UpdateStatus(ctx context.Context, id int64, isActive bool) (*Staff, error)

	// UpdatePassword replaces the stored bcrypt hash for a staff account.
	//
	// currentPassword is the acting super-admin's own password, used as a
	// confirmation step; newPassword is the value to set on the target
	// account. Both are required. See Service.UpdatePassword for the
	// re-authentication and password-policy semantics.
	UpdatePassword(ctx context.Context, id int64, currentPassword, newPassword string) error

	// Delete removes a staff account. See Service.Delete for the
	// self-deletion guard.
	Delete(ctx context.Context, id int64) error
}

// Handler adapts HTTP to a Servicer: it parses path/query parameters,
// validates bodies and maps domain errors to status codes. Unrecognised
// errors map to a literal "internal server error" 500. Safe for concurrent
// use.
type Handler struct {
	service Servicer
}

// NewStaffHandler returns a Handler backed by service, which must be non-nil.
func NewStaffHandler(service Servicer) *Handler {
	return &Handler{
		service: service,
	}
}

// Create serves POST /api/v1/staff: 201 with the created account, 400 for
// missing fields or an unresolved role, 403 when the actor lacks authority,
// 409 for a duplicate email. The email pre-check is advisory; the schema
// constraint is authoritative. JSON input is limited to 64 KiB (413).
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	var req CreateStaffRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	if req.Role == "" || req.Name == "" || req.Email == "" || req.Password == "" {
		response.JSON(w, http.StatusBadRequest, nil, "missing required fields")
		return
	}

	staff, err := h.service.Create(r.Context(), CreateStaffParams(req))
	if err != nil {
		if authz.WriteError(w, err) {
			return
		}
		switch {
		case errors.Is(err, ErrEmailAlreadyRegistered):
			response.JSON(w, http.StatusConflict, nil, err.Error())
		case errors.Is(err, ErrInvalidRole), errors.Is(err, ErrPasswordTooLong), errors.Is(err, stafffields.ErrTextTooLong):
			response.JSON(w, http.StatusBadRequest, nil, err.Error())
		case errors.Is(err, ErrForbidden):
			response.JSON(w, http.StatusForbidden, nil, err.Error())
		default:
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		}
		return
	}

	response.JSON(w, http.StatusCreated, toStaffResponse(staff), "staff created")
}

// GetByID serves GET /api/v1/staff/{id}: 200 with the account, 400 for a
// malformed id, 404 when absent.
func (h *Handler) GetByID(w http.ResponseWriter, r *http.Request) {
	id, err := parseInt64FromPath(r, "id")
	if err != nil {
		response.JSON(w, http.StatusBadRequest, nil, "invalid id")
		return
	}
	staff, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		if authz.WriteError(w, err) {
			return
		}
		if errors.Is(err, ErrStaffNotFound) {
			response.JSON(w, http.StatusNotFound, nil, err.Error())
			return
		}
		response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		return
	}
	response.JSON(w, http.StatusOK, toStaffResponse(staff), "success")
}

// List serves GET /api/v1/staff with optional search by name/email.
// Omitted page/limit use defaults (1, 10); malformed, duplicate,
// non-positive or out-of-range values return 400. TotalPages is ceiling
// division computed here.
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	page, limit, err := getPaginationParams(r)
	if err != nil {
		response.JSON(w, http.StatusBadRequest, nil, ErrInvalidPagination.Error())
		return
	}
	search := r.URL.Query().Get("search")

	items, total, err := h.service.List(r.Context(), page, limit, search)
	if err != nil {
		if authz.WriteError(w, err) {
			return
		}
		if errors.Is(err, ErrInvalidPagination) {
			response.JSON(w, http.StatusBadRequest, nil, ErrInvalidPagination.Error())
			return
		}
		response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		return
	}

	data := make([]Response, len(items))
	for i, item := range items {
		data[i] = toStaffResponse(&item)
	}

	totalPages := int32((total + int64(limit) - 1) / int64(limit))
	resp := ListStaffResponse{
		Data:       data,
		Total:      total,
		Page:       page,
		Limit:      limit,
		TotalPages: totalPages,
	}
	response.JSON(w, http.StatusOK, resp, "success")
}

// Update edits supplied staff fields and returns conflicts for duplicate email or removal of the last active super administrator.
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	id, err := parseInt64FromPath(r, "id")
	if err != nil {
		response.JSON(w, http.StatusBadRequest, nil, "invalid id")
		return
	}
	var req UpdateStaffRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	if req.Role == "" && req.Name == "" && req.Email == "" {
		response.JSON(w, http.StatusBadRequest, nil, "at least one field must be provided")
		return
	}

	staff, err := h.service.Update(r.Context(), UpdateStaffParams{
		ID:    id,
		Role:  req.Role,
		Name:  req.Name,
		Email: req.Email,
	})
	if err != nil {
		if authz.WriteError(w, err) {
			return
		}
		switch {
		case errors.Is(err, ErrStaffNotFound):
			response.JSON(w, http.StatusNotFound, nil, err.Error())
		case errors.Is(err, ErrInvalidRole), errors.Is(err, stafffields.ErrTextTooLong):
			response.JSON(w, http.StatusBadRequest, nil, err.Error())
		case errors.Is(err, ErrEmailAlreadyUsed), errors.Is(err, ErrLastActiveSuperAdmin):
			response.JSON(w, http.StatusConflict, nil, err.Error())
		default:
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		}
		return
	}
	response.JSON(w, http.StatusOK, toStaffResponse(staff), "staff updated")
}

// UpdateStatus requires an explicit boolean and preserves an active super administrator.
func (h *Handler) UpdateStatus(w http.ResponseWriter, r *http.Request) {
	id, err := parseInt64FromPath(r, "id")
	if err != nil {
		response.JSON(w, http.StatusBadRequest, nil, "invalid id")
		return
	}
	var req UpdateStatusRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	if req.IsActive == nil {
		response.JSON(w, http.StatusBadRequest, nil, "is_active is required")
		return
	}
	staff, err := h.service.UpdateStatus(r.Context(), id, *req.IsActive)
	if err != nil {
		if authz.WriteError(w, err) {
			return
		}
		if errors.Is(err, ErrLastActiveSuperAdmin) {
			response.JSON(w, http.StatusConflict, nil, err.Error())
			return
		}
		if errors.Is(err, ErrStaffNotFound) {
			response.JSON(w, http.StatusNotFound, nil, err.Error())
			return
		}
		response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		return
	}
	response.JSON(w, http.StatusOK, toStaffResponse(staff), "status updated")
}

// UpdatePassword resets the target password after current-authority and actor password checks.
func (h *Handler) UpdatePassword(w http.ResponseWriter, r *http.Request) {
	id, err := parseInt64FromPath(r, "id")
	if err != nil {
		response.JSON(w, http.StatusBadRequest, nil, "invalid id")
		return
	}
	var req UpdatePasswordRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	if req.CurrentPassword == "" {
		response.JSON(w, http.StatusBadRequest, nil, "current password required")
		return
	}
	if req.Password == "" {
		response.JSON(w, http.StatusBadRequest, nil, "password required")
		return
	}
	if err := h.service.UpdatePassword(r.Context(), id, req.CurrentPassword, req.Password); err != nil {
		if authz.WriteError(w, err) {
			return
		}
		switch {
		case errors.Is(err, ErrStaffNotFound):
			response.JSON(w, http.StatusNotFound, nil, err.Error())
		case errors.Is(err, ErrForbidden), errors.Is(err, ErrInvalidCurrentPassword):
			response.JSON(w, http.StatusForbidden, nil, err.Error())
		case errors.Is(err, ErrPasswordTooShort), errors.Is(err, ErrPasswordTooLong):
			response.JSON(w, http.StatusBadRequest, nil, err.Error())
		default:
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		}
		return
	}
	response.JSON(w, http.StatusOK, nil, "password updated")
}

// Delete serves DELETE /api/v1/staff/{id}: 200 on success, 400 for a
// malformed id, 403 when the actor targets their own account (the service
// enforces the guard to prevent lockout), 404 when absent.
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	id, err := parseInt64FromPath(r, "id")
	if err != nil {
		response.JSON(w, http.StatusBadRequest, nil, "invalid id")
		return
	}
	if err = h.service.Delete(r.Context(), id); err != nil {
		if authz.WriteError(w, err) {
			return
		}
		switch {
		case errors.Is(err, ErrStaffNotFound):
			response.JSON(w, http.StatusNotFound, nil, err.Error())
		case errors.Is(err, ErrCannotDeleteSelf):
			response.JSON(w, http.StatusForbidden, nil, err.Error())
		default:
			response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
		}
		return
	}
	response.JSON(w, http.StatusOK, nil, "staff user deleted")
}

// toStaffResponse maps the domain Staff to its wire shape, formatting
// timestamps as RFC3339 strings. s must be non-nil.
func toStaffResponse(s *Staff) Response {
	return Response{
		ID:        s.ID,
		RoleID:    s.RoleID,
		RoleName:  s.RoleName,
		Name:      s.Name,
		Email:     s.Email,
		IsActive:  s.IsActive,
		CreatedAt: s.CreatedAt.Format(time.RFC3339),
		UpdatedAt: s.UpdatedAt.Format(time.RFC3339),
	}
}

// parseInt64FromPath parses an int64 path parameter; missing or non-numeric
// values error. Negative values pass through — callers map errors to 400.
func parseInt64FromPath(r *http.Request, key string) (int64, error) {
	raw := r.PathValue(key)
	if raw == "" {
		return 0, errors.New("missing id")
	}
	return strconv.ParseInt(raw, 10, 64)
}

// getPaginationParams extracts optional pagination parameters. Omitted values
// use the documented defaults; malformed, duplicate or out-of-range values
// return ErrInvalidPagination.
func getPaginationParams(r *http.Request) (page, limit int32, err error) {
	page = 1
	limit = 10
	query := r.URL.Query()
	if values, ok := query["page"]; ok {
		if len(values) != 1 {
			return 0, 0, ErrInvalidPagination
		}
		value, parseErr := strconv.ParseInt(values[0], 10, 32)
		if parseErr != nil || value < 1 {
			return 0, 0, ErrInvalidPagination
		}
		page = int32(value)
	}
	if values, ok := query["limit"]; ok {
		if len(values) != 1 {
			return 0, 0, ErrInvalidPagination
		}
		value, parseErr := strconv.ParseInt(values[0], 10, 32)
		if parseErr != nil || value < 1 || value > 100 {
			return 0, 0, ErrInvalidPagination
		}
		limit = int32(value)
	}
	if _, err := paginationOffset(page, limit); err != nil {
		return 0, 0, err
	}
	return page, limit, nil
}
