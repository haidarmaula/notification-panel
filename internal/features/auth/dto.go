// Package auth handles staff login, refresh rotation and current-family logout.
package auth

// LoginRequest carries the staff credentials submitted to the login endpoint.
type LoginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// LoginResponse returns the minted access and refresh token pair.
type LoginResponse struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
}

// RefreshTokenRequest carries the refresh credential submitted to refresh or logout.
type RefreshTokenRequest struct {
	RefreshToken string `json:"refresh_token"`
}

// RefreshTokenResponse returns both successors. Clients must atomically replace their pair.
type RefreshTokenResponse = LoginResponse
