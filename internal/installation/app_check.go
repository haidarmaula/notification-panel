package installation

import (
	"context"
	"crypto/rsa"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sync"
	"time"

	"hello/internal/token"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/golang-jwt/jwt/v5"
)

const appCheckHost = "https://firebaseappcheck.googleapis.com"

var firebaseProjectNumber = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
var firebaseAppSuffix = regexp.MustCompile(`^[a-f0-9]+$`)

type appCheckConfig struct {
	ProjectNumber string `json:"project_number"`
	AndroidAppID  string `json:"android_app_id"`
	IOSAppID      string `json:"ios_app_id"`
}

type firebaseAppCheck struct {
	config       appCheckConfig
	client       *http.Client
	mu           sync.Mutex
	keys         jose.JSONWebKeySet
	refreshAfter time.Time
}

func newFirebaseAppCheck(config appCheckConfig) (*firebaseAppCheck, error) {
	valid := func(id, platform string) bool {
		prefix := "1:" + config.ProjectNumber + ":" + platform + ":"
		return id == "" || (len(id) > len(prefix) && id[:len(prefix)] == prefix && firebaseAppSuffix.MatchString(id[len(prefix):]))
	}
	if !firebaseProjectNumber.MatchString(config.ProjectNumber) || (config.AndroidAppID == "" && config.IOSAppID == "") ||
		!valid(config.AndroidAppID, "android") || !valid(config.IOSAppID, "ios") {
		return nil, ErrConfiguration
	}
	return &firebaseAppCheck{config: config, client: &http.Client{
		Timeout:       operationTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (v *firebaseAppCheck) appID(platform string) string {
	switch platform {
	case "ANDROID":
		return v.config.AndroidAppID
	case "IOS":
		return v.config.IOSAppID
	default:
		return ""
	}
}

func (v *firebaseAppCheck) VerifyOrigin(ctx context.Context, binding OriginContext, evidence string) error {
	appID := v.appID(binding.platform)
	if appID == "" || !token.HasUniqueJWTFields(evidence) {
		return ErrMobileOrigin
	}
	claims := new(jwt.RegisteredClaims)
	_, err := jwt.ParseWithClaims(evidence, claims, func(t *jwt.Token) (any, error) {
		kid, ok := t.Header["kid"].(string)
		if !ok || kid == "" || t.Header["typ"] != "JWT" || claims.Subject != appID {
			return nil, ErrMobileOrigin
		}
		return v.key(ctx, kid)
	}, jwt.WithValidMethods([]string{"RS256"}), jwt.WithExpirationRequired(), jwt.WithIssuedAt(),
		jwt.WithIssuer(appCheckHost+"/"+v.config.ProjectNumber), jwt.WithAudience("projects/"+v.config.ProjectNumber),
		jwt.WithStrictDecoding())
	if err != nil {
		return ErrMobileOrigin
	}
	return nil
}

func (v *firebaseAppCheck) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if time.Now().After(v.refreshAfter) {
		v.keys = jose.JSONWebKeySet{}
		// Back off even on an upstream failure so an untrusted kid cannot force a fetch per request.
		v.refreshAfter = time.Now().Add(time.Minute)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, appCheckHost+"/v1/jwks", nil)
		if err != nil {
			return nil, err
		}
		res, err := v.client.Do(req)
		if err != nil {
			return nil, err
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			return nil, ErrMobileOrigin
		}
		if err := json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&v.keys); err != nil {
			v.keys = jose.JSONWebKeySet{}
			return nil, err
		}
		v.refreshAfter = time.Now().Add(time.Hour)
	}
	keys := v.keys.Key(kid)
	if len(keys) == 1 {
		key, ok := keys[0].Key.(*rsa.PublicKey)
		if ok && key.N.BitLen() >= 2048 {
			return key, nil
		}
	}
	return nil, ErrMobileOrigin
}
