package auth

import (
	"errors"
	"net/http"

	"hello/internal/httprequest"
	"hello/internal/token"
	"hello/pkg/response"
)

// Handler serves the staff credential exchange endpoints.
type Handler struct{ service *Service }

// NewAuthHandler returns a Handler backed by service.
func NewAuthHandler(service *Service) *Handler { return &Handler{service: service} }

// Login authenticates a staff credential pair and returns a fresh token pair.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	pair, err := h.service.Login(r.Context(), req.Email, req.Password)
	credentialResponse(w, pair, err)
}

// RefreshToken rotates a refresh credential and returns the successor pair.
func (h *Handler) RefreshToken(w http.ResponseWriter, r *http.Request) {
	var req RefreshTokenRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	pair, err := h.service.RefreshToken(r.Context(), req.RefreshToken)
	credentialResponse(w, pair, err)
}

// Logout revokes the session family represented by the refresh credential.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	var req RefreshTokenRequest
	if !httprequest.DecodeJSONWithMediaType(w, r, &req, httprequest.DefaultJSONLimit) {
		return
	}
	credentialResponse(w, nil, h.service.Logout(r.Context(), req.RefreshToken))
}

func credentialResponse(w http.ResponseWriter, data *LoginResponse, err error) {
	w.Header().Set("Cache-Control", "no-store")
	switch {
	case err == nil:
		response.JSON(w, http.StatusOK, data, "success")
	case errors.Is(err, ErrInvalidCredentials), errors.Is(err, token.ErrInvalidToken):
		response.JSON(w, http.StatusUnauthorized, nil, err.Error())
	default:
		response.JSON(w, http.StatusInternalServerError, nil, "internal server error")
	}
}
