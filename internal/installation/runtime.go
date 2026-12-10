package installation

import (
	"bytes"
	"encoding/json"
	"hello/internal/jsonobject"
	"io"

	"github.com/jackc/pgx/v5/pgtype"
)

// RuntimeStore supplies current mobile identities and persistent origin replay protection.
type RuntimeStore interface {
	MobileIdentityStore
	OriginUseStore
}

// Runtime holds installation services and immutable server-selected provider routes.
type Runtime struct {
	Authority *MobileAuthority
	Lifecycle *Lifecycle
	receipts  map[pgtype.UUID]ReceiptPolicy
	routes    map[pgtype.UUID]map[[2]string]Route
}

type policyFile struct {
	CurrentKeyVersion int32  `json:"current_key_version"`
	FingerprintKey    []byte `json:"fingerprint_key"`
	EncryptionKeys    []struct {
		Version int32  `json:"version"`
		Key     []byte `json:"key"`
	} `json:"encryption_keys"`
	Projects []struct {
		AppCheck        *appCheckConfig `json:"app_check"`
		KaiappsWJX      bool            `json:"kaiapps_wjx"`
		Receipts        *receiptConfig  `json:"receipts"`
		AppID           string          `json:"app_id"`
		Issuer          string          `json:"issuer"`
		Audience        string          `json:"audience"`
		Purpose         string          `json:"purpose"`
		Namespace       string          `json:"namespace"`
		VerificationKey []byte          `json:"verification_key"`
		OriginIssuer    string          `json:"origin_issuer"`
		OriginAudience  string          `json:"origin_audience"`
		OriginKey       []byte          `json:"origin_key"`
		Routes          []struct {
			Platform          string `json:"platform"`
			AddressType       string `json:"address_type"`
			ProviderNamespace string `json:"provider_namespace"`
			ProviderRouteKey  string `json:"provider_route_key"`
		} `json:"routes"`
	} `json:"projects"`
}

// LoadRuntime validates a bounded JSON policy file and constructs the installation services.
// It rejects unknown fields and duplicate projects, encryption-key versions or routes.
// The caller owns source.
func LoadRuntime(source io.Reader, store RuntimeStore, db Transactor) (*Runtime, error) {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(source, limit+1))
	if err != nil || len(data) > limit || !jsonobject.UniqueLowercaseFields(data) {
		return nil, ErrConfiguration
	}
	var file policyFile
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&file); err != nil {
		return nil, ErrConfiguration
	}
	if err := decoder.Decode(new(any)); err != io.EOF || len(file.Projects) == 0 {
		return nil, ErrConfiguration
	}
	keys := make(map[int32][]byte, len(file.EncryptionKeys))
	for _, key := range file.EncryptionKeys {
		if _, exists := keys[key.Version]; exists {
			return nil, ErrConfiguration
		}
		keys[key.Version] = key.Key
	}
	protector, err := NewProtector(file.CurrentKeyVersion, keys, file.FingerprintKey)
	if err != nil {
		return nil, err
	}
	lifecycle, err := NewLifecycle(db, protector)
	if err != nil {
		return nil, err
	}
	policies := make(map[pgtype.UUID]MobilePolicy, len(file.Projects))
	routes := make(map[pgtype.UUID]map[[2]string]Route, len(file.Projects))
	receipts := make(map[pgtype.UUID]ReceiptPolicy)
	for _, project := range file.Projects {
		var id pgtype.UUID
		if err := id.Scan(project.AppID); err != nil || !id.Valid || id.String() != project.AppID || bytes.Equal(project.VerificationKey, project.OriginKey) {
			return nil, ErrConfiguration
		}
		if _, exists := policies[id]; exists || len(project.Routes) == 0 {
			return nil, ErrConfiguration
		}
		if project.Receipts != nil {
			policy, err := project.Receipts.policy(project.VerificationKey, project.OriginKey)
			if err != nil {
				return nil, err
			}
			receipts[id] = policy
		}
		var origin OriginVerifier
		if project.AppCheck != nil {
			origin, err = newFirebaseAppCheck(*project.AppCheck)
		} else {
			origin, err = NewSignedOrigin(store, project.OriginIssuer, project.OriginAudience, project.OriginKey)
		}
		if err != nil {
			return nil, err
		}
		policies[id] = MobilePolicy{Issuer: project.Issuer, Audience: project.Audience, Purpose: project.Purpose, Namespace: project.Namespace, VerificationKey: project.VerificationKey, Origin: origin, KaiappsWJX: project.KaiappsWJX}
		routes[id] = make(map[[2]string]Route, len(project.Routes))
		for _, route := range project.Routes {
			pair := [2]string{route.Platform, route.AddressType}
			if check, ok := origin.(*firebaseAppCheck); ok && check.appID(route.Platform) == "" {
				return nil, ErrConfiguration
			}
			if _, exists := routes[id][pair]; exists || !validIdentityText(route.ProviderNamespace) || !validIdentityText(route.ProviderRouteKey) ||
				(route.Platform != "ANDROID" && route.Platform != "IOS") || (route.AddressType != FCMFID && route.AddressType != FCMRegistrationToken) {
				return nil, ErrConfiguration
			}
			routes[id][pair] = Route{Namespace: route.ProviderNamespace, Key: route.ProviderRouteKey, Platform: route.Platform, AddressType: route.AddressType}
		}
	}
	authority, err := NewMobileAuthority(store, policies)
	if err != nil {
		return nil, err
	}
	return &Runtime{Authority: authority, Lifecycle: lifecycle, routes: routes, receipts: receipts}, nil
}

// RequiresAppCheck reports whether the project opted into Firebase app attestation.
func (r *Runtime) RequiresAppCheck(project pgtype.UUID) bool {
	_, ok := r.Authority.policies[project].Origin.(*firebaseAppCheck)
	return ok
}

// Route resolves an exact project, platform and address type to server-owned provider policy.
func (r *Runtime) Route(project pgtype.UUID, platform, addressType string) (Route, bool) {
	route, ok := r.routes[project][[2]string{platform, addressType}]
	return route, ok
}

// ValidAddress checks the opaque input budget before consuming an origin assertion.
func ValidAddress(value string) bool {
	return len(value) > 0 && len(value) <= maxAddressBytes
}
