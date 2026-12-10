package installation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"hello/internal/database/sqlc"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/require"
)

type kaiappsWJXStore struct {
	identityFixture
	provisioned sqlc.ProvisionKaiappsIdentityParams
}

func (s *kaiappsWJXStore) ProvisionKaiappsIdentity(_ context.Context, p sqlc.ProvisionKaiappsIdentityParams) (int64, error) {
	s.provisioned = p
	return 42, nil
}

func TestKaiappsWJXRequiresSignedUsernameAndAppCheck(t *testing.T) {
	ctx := t.Context()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	firebaseKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	const firebaseApp = "1:123:android:abcd"
	check, err := newFirebaseAppCheck(appCheckConfig{ProjectNumber: "123", AndroidAppID: firebaseApp})
	require.NoError(t, err)
	check.keys.Keys = []jose.JSONWebKey{{KeyID: "fixture", Key: &firebaseKey.PublicKey}}
	check.refreshAfter = time.Now().Add(time.Hour)
	expires := time.Now().Add(time.Minute)
	appToken := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
		Issuer: appCheckHost + "/123", Subject: firebaseApp,
		Audience: jwt.ClaimStrings{"projects/123"}, ExpiresAt: jwt.NewNumericDate(expires),
	})
	appToken.Header["kid"] = "fixture"
	attestation, err := appToken.SignedString(firebaseKey)
	require.NoError(t, err)
	project := pgtype.UUID{Bytes: [16]byte{1}, Valid: true}
	store := &kaiappsWJXStore{identityFixture: identityFixture{app: sqlc.Application{ID: 9, Status: "ACTIVE"}}}
	authority, err := NewMobileAuthority(store, map[pgtype.UUID]MobilePolicy{project: {
		Issuer: "kai", Audience: "hello", Purpose: "mobile", Namespace: "kai-apps-staging-pilot",
		VerificationKey: pub, Origin: check, KaiappsWJX: true,
	}})
	require.NoError(t, err)
	signed := func(username any) string {
		t.Helper()
		claims := jwt.MapClaims{"iss": "kai", "aud": "hello", "purpose": "mobile", "sub": "new-subject", "exp": expires.Unix()}
		if username != nil {
			claims["wjx"] = username
		}
		raw, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(private)
		require.NoError(t, err)
		return raw
	}

	_, err = authority.AuthenticateSession(ctx, project, signed("00123"))
	require.ErrorIs(t, err, ErrMobileCredential)
	_, err = authority.AuthenticateAppCheckSession(ctx, project, signed("00123"), "invalid", "ANDROID")
	require.ErrorIs(t, err, ErrMobileOrigin)
	for _, invalid := range []any{nil, 123, " 00123"} {
		_, err = authority.AuthenticateAppCheckSession(ctx, project, signed(invalid), attestation, "ANDROID")
		require.ErrorIs(t, err, ErrMobileCredential)
	}
	require.Empty(t, store.provisioned.Subject)

	session, err := authority.AuthenticateAppCheckSession(ctx, project, signed("00123"), attestation, "ANDROID")
	require.NoError(t, err)
	require.EqualValues(t, 42, session.Principal().UserID)
	require.Equal(t, "new-subject", store.provisioned.Subject)
	require.Equal(t, "00123", store.provisioned.ExternalID)
	require.Equal(t, pgtype.Text{String: "00123", Valid: true}, session.externalID)
}
