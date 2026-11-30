package profile

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hello/internal/middleware"
	"hello/internal/token"
)

func TestProfileJSONHandlersRequireJSONMediaType(t *testing.T) {
	for _, endpoint := range []struct {
		name string
		path string
		hit  func(*ProfileHandler, http.ResponseWriter, *http.Request)
	}{
		{name: "update profile", path: "/api/v1/profile", hit: (*ProfileHandler).UpdateProfile},
		{name: "update password", path: "/api/v1/profile/password", hit: (*ProfileHandler).UpdatePassword},
	} {
		for _, mediaType := range []struct {
			name  string
			value string
		}{
			{name: "missing"},
			{name: "wrong", value: "text/plain"},
		} {
			t.Run(endpoint.name+"/"+mediaType.name, func(t *testing.T) {
				handler := NewProfileHandler(nil)
				req := httptest.NewRequest(http.MethodPatch, endpoint.path, strings.NewReader(`{}`))
				req = req.WithContext(context.WithValue(req.Context(), middleware.UserContextKey, &token.AccessClaims{StaffID: 1}))
				if mediaType.value != "" {
					req.Header.Set("Content-Type", mediaType.value)
				}
				w := httptest.NewRecorder()

				endpoint.hit(handler, w, req)

				if w.Code != http.StatusUnsupportedMediaType {
					t.Fatalf("status = %d, want %d; body=%s", w.Code, http.StatusUnsupportedMediaType, w.Body.String())
				}
				if strings.Contains(w.Body.String(), "internal server error") {
					t.Fatalf("request reached service: %s", w.Body.String())
				}
			})
		}
	}
}

func TestGetStaffIDFromContext(t *testing.T) {
	for _, tc := range []struct {
		name   string
		ctx    context.Context
		wantID int64
		wantOK bool
	}{
		{name: "valid claims", ctx: context.WithValue(context.Background(), middleware.UserContextKey, &token.AccessClaims{StaffID: 7}), wantID: 7, wantOK: true},
		{name: "missing key", ctx: context.Background()},
		{name: "wrong type", ctx: context.WithValue(context.Background(), middleware.UserContextKey, "not claims")},
		{name: "nil claims", ctx: context.WithValue(context.Background(), middleware.UserContextKey, (*token.AccessClaims)(nil))},
		{name: "zero staff ID", ctx: context.WithValue(context.Background(), middleware.UserContextKey, &token.AccessClaims{StaffID: 0}), wantID: 0, wantOK: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, ok := GetStaffIDFromContext(tc.ctx)
			if id != tc.wantID || ok != tc.wantOK {
				t.Fatalf("GetStaffIDFromContext = (%d, %v), want (%d, %v)", id, ok, tc.wantID, tc.wantOK)
			}
		})
	}
}

func TestToProfileResponseFormatsTimestamps(t *testing.T) {
	stamp := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := toProfileResponse(&Profile{ID: 1, RoleID: 2, RoleName: "ADMIN", Name: "Staff", Email: "staff@example.invalid", IsActive: true, CreatedAt: stamp, UpdatedAt: stamp})
	if got.CreatedAt != stamp.Format(time.RFC3339) || got.UpdatedAt != stamp.Format(time.RFC3339) {
		t.Fatalf("timestamps = (%q, %q), want RFC3339 %q", got.CreatedAt, got.UpdatedAt, stamp.Format(time.RFC3339))
	}
	if got.ID != 1 || got.RoleID != 2 || got.RoleName != "ADMIN" || got.Name != "Staff" || got.Email != "staff@example.invalid" || !got.IsActive {
		t.Fatalf("identity fields not copied: %+v", got)
	}
}

func TestRegisterRoutesPaths(t *testing.T) {
	m := &ProfileModule{handler: NewProfileHandler(nil)}
	mux := http.NewServeMux()
	m.RegisterRoutes(mux)
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{method: http.MethodGet, path: "/api/v1/profile", want: http.StatusUnauthorized},
		{method: http.MethodPatch, path: "/api/v1/profile", want: http.StatusUnauthorized},
		{method: http.MethodPatch, path: "/api/v1/profile/password", want: http.StatusUnauthorized},
		{method: http.MethodPost, path: "/api/v1/profile", want: http.StatusMethodNotAllowed},
		{method: http.MethodGet, path: "/api/v1/profile/password", want: http.StatusMethodNotAllowed},
		{method: http.MethodGet, path: "/api/v1/other", want: http.StatusNotFound},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d; body=%s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}
