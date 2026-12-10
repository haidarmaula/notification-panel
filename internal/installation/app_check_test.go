package installation

import (
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

func TestAppCheckPinsFirebaseProjectAndPlatform(t *testing.T) {
	config := appCheckConfig{ProjectNumber: "123", AndroidAppID: "1:123:android:abcd", IOSAppID: "1:123:ios:ef01"}
	check, err := newFirebaseAppCheck(config)
	if err != nil {
		t.Fatal(err)
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	check.keys.Keys = []jose.JSONWebKey{{KeyID: "fixture", Key: &key.PublicKey}}
	check.refreshAfter = time.Now().Add(time.Hour)
	for _, test := range []struct {
		name, platform, issuer, audience, subject string
		valid                                     bool
	}{
		{"correct Android", "ANDROID", "123", "projects/123", config.AndroidAppID, true},
		{"correct iOS", "IOS", "123", "projects/123", config.IOSAppID, true},
		{"wrong issuer", "ANDROID", "1234", "projects/123", config.AndroidAppID, false},
		{"wrong audience", "ANDROID", "123", "projects/1234", config.AndroidAppID, false},
		{"wrong platform", "ANDROID", "123", "projects/123", config.IOSAppID, false},
		{"unknown app", "IOS", "123", "projects/123", "1:123:ios:abcd", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			signed := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.RegisteredClaims{
				Issuer: appCheckHost + "/" + test.issuer, Subject: test.subject,
				Audience: jwt.ClaimStrings{test.audience}, ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Minute)),
			})
			signed.Header["kid"] = "fixture"
			raw, err := signed.SignedString(key)
			if err != nil {
				t.Fatal(err)
			}
			err = check.VerifyOrigin(t.Context(), OriginContext{platform: test.platform}, raw)
			if (test.valid && err != nil) || (!test.valid && !errors.Is(err, ErrMobileOrigin)) {
				t.Fatalf("origin verification result = %v, want valid = %v", err, test.valid)
			}
		})
	}
}
