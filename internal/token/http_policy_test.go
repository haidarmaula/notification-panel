package token_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"hello/internal/features/auth"
	"hello/internal/middleware"
	"hello/internal/token"

	jwt "github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/require"
)

type statusProbe struct{ calls int }

func (p *statusProbe) SessionActive(context.Context, int64, string) (bool, error) {
	p.calls++
	return true, nil
}

func TestStaffHTTPRejectsBeforeLookup(t *testing.T) {
	for _, purpose := range []string{"access", "refresh"} {
		audience := "hello-local-api"
		if purpose == "refresh" {
			audience = "hello-local-refresh"
		}
		for _, variant := range []string{"HS384", "missing exp", "zero identity", "legacy format", "wrong issuer", "wrong audience", "unknown kid", "missing kid", "foreign purpose kid", "remote key URL"} {
			t.Run(purpose+"/"+variant, func(t *testing.T) {
				claims := jwt.MapClaims{"type": purpose, "user_id": 7, "iss": "hello-local-staff", "aud": audience, "exp": time.Now().Add(10 * time.Minute).Unix(), "iat": time.Now().Unix(), "sub": "7", "sid": token.NewFamily().ID.String(), "jti": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}
				var method jwt.SigningMethod = jwt.SigningMethodHS256
				switch variant {
				case "wrong issuer":
					claims["iss"] = "other-fixture"
				case "wrong audience":
					claims["aud"] = "other-fixture"
				case "legacy format":
					delete(claims, "sid")
				case "HS384":
					method = jwt.SigningMethodHS384
				case "missing exp":
					delete(claims, "exp")
				case "zero identity":
					claims["user_id"] = 0
				}
				secret := "fixture-access-key"
				if purpose == "refresh" {
					secret = "fixture-refresh-key"
				}
				candidate := jwt.NewWithClaims(method, claims)
				candidate.Header["kid"] = "dev-" + purpose
				switch variant {
				case "unknown kid":
					candidate.Header["kid"] = "retired-key"
				case "missing kid":
					delete(candidate.Header, "kid")
				case "foreign purpose kid":
					candidate.Header["kid"] = "dev-refresh"
					if purpose == "refresh" {
						candidate.Header["kid"] = "dev-access"
					}
				case "remote key URL":
					candidate.Header["jku"] = "https://example.invalid/jwks"
				}
				signed, err := candidate.SignedString([]byte(secret))
				require.NoError(t, err)
				manager := token.NewTokenManager("fixture-access-key", "fixture-refresh-key")
				w := httptest.NewRecorder()
				if purpose == "access" {
					probe := &statusProbe{}
					guard := middleware.NewJWTMiddleware(manager, probe)
					r := httptest.NewRequest("GET", "/", nil)
					r.Header.Set("Authorization", "Bearer "+signed)
					guard.Use(func(http.ResponseWriter, *http.Request) { t.Fatal("invalid access reached handler") })(w, r)
					require.Zero(t, probe.calls)
				} else {
					// Actual auth route/service, nil database queries: a lookup would panic.
					mux := http.NewServeMux()
					api := middleware.NewAPIKeyMiddleware("fixture-api-key")
					auth.NewAuthModule(nil, manager, api.Use).RegisterRoutes(mux)
					body, err := json.Marshal(map[string]string{"refresh_token": signed})
					require.NoError(t, err)
					r := httptest.NewRequest("POST", "/api/v1/auth/refresh", strings.NewReader(string(body)))
					r.Header.Set("X-API-Key", "fixture-api-key")
					r.Header.Set("Content-Type", "application/json")
					mux.ServeHTTP(w, r)
				}
				require.Equal(t, 401, w.Code)
				require.NotContains(t, w.Body.String(), signed)
				require.NotContains(t, w.Body.String(), "fixture-")
			})
		}
	}
}
