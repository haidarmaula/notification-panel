package auth

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hello/internal/token"
)

func TestAuthHandlersRequireJSONMediaType(t *testing.T) {
	for _, endpoint := range []struct {
		name string
		body string
		hit  func(*AuthHandler, http.ResponseWriter, *http.Request)
	}{
		{name: "login", body: `{"email":"staff@example.invalid","password":"secret"}`, hit: (*AuthHandler).Login},
		{name: "refresh", body: `{"refresh_token":"secret"}`, hit: (*AuthHandler).RefreshToken},
		{name: "logout", body: `{"refresh_token":"secret"}`, hit: (*AuthHandler).Logout},
	} {
		for _, header := range []struct {
			name  string
			apply func(http.Header)
		}{
			{name: "missing", apply: func(http.Header) {}},
			{name: "wrong media type", apply: func(h http.Header) { h.Set("Content-Type", "text/plain") }},
			{name: "duplicate media type", apply: func(h http.Header) {
				h.Add("Content-Type", "application/json")
				h.Add("Content-Type", "application/json")
			}},
			{name: "compressed body", apply: func(h http.Header) {
				h.Set("Content-Type", "application/json")
				h.Set("Content-Encoding", "gzip")
			}},
		} {
			t.Run(endpoint.name+"/"+header.name, func(t *testing.T) {
				handler := NewAuthHandler(nil)
				req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(endpoint.body))
				header.apply(req.Header)
				w := httptest.NewRecorder()

				endpoint.hit(handler, w, req)

				if w.Code != http.StatusUnsupportedMediaType {
					t.Fatalf("status = %d, want %d; body=%s", w.Code, http.StatusUnsupportedMediaType, w.Body.String())
				}
				if strings.Contains(w.Body.String(), "secret") || strings.Contains(w.Body.String(), "password") {
					t.Fatalf("response exposed request data: %s", w.Body.String())
				}
			})
		}
	}
}

func TestCredentialResponse(t *testing.T) {
	for _, tc := range []struct {
		name       string
		data       *LoginResponse
		err        error
		wantStatus int
		wantBody   string
		wantAbsent string
	}{
		{name: "success", data: &LoginResponse{AccessToken: "access", RefreshToken: "refresh"}, wantStatus: http.StatusOK},
		{name: "invalid credentials", err: ErrInvalidCredentials, wantStatus: http.StatusUnauthorized, wantBody: "invalid email or password"},
		{name: "invalid token", err: token.ErrInvalidToken, wantStatus: http.StatusUnauthorized},
		{name: "wrapped domain error", err: fmt.Errorf("login: %w", ErrInvalidCredentials), wantStatus: http.StatusUnauthorized, wantBody: "invalid email or password"},
		{name: "unknown error", err: errors.New("database unavailable"), wantStatus: http.StatusInternalServerError, wantBody: "internal server error", wantAbsent: "database unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			credentialResponse(w, tc.data, tc.err)
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tc.wantStatus, w.Body.String())
			}
			if got := w.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q, want no-store", got)
			}
			if tc.wantBody != "" && !strings.Contains(w.Body.String(), tc.wantBody) {
				t.Fatalf("body = %s, want containing %q", w.Body.String(), tc.wantBody)
			}
			if tc.wantAbsent != "" && strings.Contains(w.Body.String(), tc.wantAbsent) {
				t.Fatalf("unknown error leaked detail: %s", w.Body.String())
			}
		})
	}
}
