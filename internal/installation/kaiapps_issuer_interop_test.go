//go:build issuerinterop

package installation

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

type kaiappsIdentities map[string]int64

func (m kaiappsIdentities) GetApplicationByPublicID(_ context.Context, id pgtype.UUID) (sqlc.Application, error) {
	return sqlc.Application{ID: 1, PublicID: id, Status: "ACTIVE"}, nil
}

func (m kaiappsIdentities) ResolveMobileIdentity(_ context.Context, scope sqlc.ResolveMobileIdentityParams) (int64, error) {
	if scope.ApplicationID != 1 || scope.IdentityNamespace != "kai-staging" || m[scope.Subject] == 0 {
		return 0, pgx.ErrNoRows
	}
	return m[scope.Subject], nil
}

type kaiappsNonces map[[32]byte]bool

func (seen kaiappsNonces) ConsumeMobileOrigin(_ context.Context, nonce sqlc.ConsumeMobileOriginParams) (int64, error) {
	key := [32]byte(nonce.NonceDigest)
	if seen[key] {
		return 0, nil
	}
	seen[key] = true
	return 1, nil
}

func TestKaiappsLaravelIssuer(t *testing.T) {
	php := os.Getenv("HELLO_ISSUER_PHP")
	if php == "" {
		php = "php"
	}
	cmd := exec.CommandContext(t.Context(), php, "testdata/kaiapps_issuer_fixture.php",
		"../../integrations/kaiapps/laravel/HelloMobileIssuer.php")
	raw, err := cmd.Output()
	require.NoError(t, err)

	type credentials struct{ Token, Origin string }
	var fixture struct {
		Keys    struct{ Mobile, Origin []byte }
		A       credentials `json:"account_a"`
		B       credentials `json:"account_b"`
		Refresh credentials
	}
	require.NoError(t, json.Unmarshal(raw, &fixture))
	require.Empty(t, fixture.Refresh.Origin)

	var project pgtype.UUID
	require.NoError(t, project.Scan("01234567-89ab-cdef-0123-456789abcdef"))
	origin, err := NewSignedOrigin(kaiappsNonces{}, "kai-origin", "hello-origin-kai-staging", fixture.Keys.Origin)
	require.NoError(t, err)
	authority, err := NewMobileAuthority(kaiappsIdentities{"kai-user-a": 11, "kai-user-b": 22},
		map[pgtype.UUID]MobilePolicy{
			project: {
				Issuer: "kai-mobile", Audience: "hello-mobile-kai-staging", Purpose: "hello_mobile_installation",
				Namespace: "kai-staging", VerificationKey: fixture.Keys.Mobile, Origin: origin,
			},
		})
	require.NoError(t, err)

	_, err = authority.AuthenticateEnrollment(t.Context(), project, fixture.A.Token, fixture.B.Origin)
	require.ErrorIs(t, err, ErrMobileOrigin)
	_, err = authority.AuthenticateEnrollment(t.Context(), project, fixture.Refresh.Token, fixture.A.Origin)
	require.ErrorIs(t, err, ErrMobileOrigin)
	for _, account := range []struct {
		credentials
		userID int64
	}{{fixture.A, 11}, {fixture.B, 22}} {
		principal, err := authority.AuthenticateEnrollment(t.Context(), project, account.Token, account.Origin)
		require.NoError(t, err)
		require.Equal(t, account.userID, principal.UserID)
		_, err = authority.AuthenticateEnrollment(t.Context(), project, account.Token, account.Origin)
		require.ErrorIs(t, err, ErrMobileOrigin)
	}
	principal, err := authority.Authenticate(t.Context(), project, fixture.Refresh.Token)
	require.NoError(t, err)
	require.EqualValues(t, 11, principal.UserID)
}
