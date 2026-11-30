package applications

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"hello/internal/audit"
	"hello/internal/authz"
	"hello/internal/database/sqlc"
	"hello/internal/fcm"
	"hello/internal/onboarding"
	"hello/internal/provisioning"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	fingerprintKeyBytes         = 32
	minFingerprintDistinctBytes = 8
	maxOnboardingProfiles       = 100
	maxProfileNameBytes         = 128
	maxProfilePlatforms         = 2
	maxApplicationIdentifiers   = 100
	maxIdentifierBytes          = 255
	maxListedApprovals          = 100
	maxServiceAccountBytes      = 64 * 1024
	maxRecentVerifications      = 5
	operationReplayWindow       = 24 * time.Hour
	maxCohortInstallations      = 10
)

var (
	// ErrOnboardingUnavailable reports missing or invalid protected startup dependencies.
	ErrOnboardingUnavailable = errors.New("application onboarding unavailable")
	// ErrOnboardingConflict reports a state or precondition conflict.
	ErrOnboardingConflict = errors.New("application onboarding state conflict")
	// ErrOnboardingRateLimited reports an exceeded onboarding rate budget.
	ErrOnboardingRateLimited = errors.New("application onboarding rate limit exceeded")
)

// CredentialStager is an authenticated, scoped connection to the host provisioner.
// Its implementation must never persist credential bodies in an operation queue.
type CredentialStager interface {
	Stage(context.Context, provisioning.StageRequest) (provisioning.StageResult, error)
}

// OnboardingProfile is an operator-approved enrollment template. Application
// identifiers are allowlisted independently of a caller's Firebase credential.
type OnboardingProfile struct {
	Profile                onboarding.Profile
	ApplicationIdentifiers map[onboarding.Platform][]string
	StagingAppID           string
	StagingProject         string
}

// OnboardingSettings is fixed at startup, never selected by an HTTP request.
type OnboardingSettings struct {
	FingerprintKey        []byte
	FingerprintKeyVersion int32
	Profiles              []OnboardingProfile
	Stager                CredentialStager
}

// OnboardingService owns staff-authorized setup intent. It never changes the
// application lifecycle or releases provider dispatch using its runtime login.
type OnboardingService struct {
	base     *Service
	settings OnboardingSettings
}

// NewOnboardingService validates the protected startup dependencies and
// returns a service, or ErrOnboardingUnavailable when any is missing.
func NewOnboardingService(q sqlc.Querier, db Transactor, settings OnboardingSettings) (*OnboardingService, error) {
	if q == nil || db == nil || settings.Stager == nil ||
		len(settings.FingerprintKey) != fingerprintKeyBytes ||
		settings.FingerprintKeyVersion <= 0 ||
		len(settings.Profiles) > maxOnboardingProfiles {
		return nil, ErrOnboardingUnavailable
	}
	// A key with too few distinct bytes is low-entropy even at the right length.
	distinct := map[byte]bool{}
	for _, b := range settings.FingerprintKey {
		distinct[b] = true
	}
	if len(distinct) < minFingerprintDistinctBytes {
		return nil, ErrOnboardingUnavailable
	}
	settings.FingerprintKey = append([]byte(nil), settings.FingerprintKey...)
	profiles := make([]OnboardingProfile, 0, len(settings.Profiles))
	seen := map[string]bool{}
	for _, profile := range settings.Profiles {
		if err := validateOnboardingProfile(profile); err != nil {
			return nil, err
		}
		id, _ := onboardingID(profile.Profile.ID)
		if seen[id.String()] {
			return nil, ErrOnboardingUnavailable
		}
		seen[id.String()] = true
		profiles = append(profiles, copyOnboardingProfile(profile))
	}
	sort.Slice(profiles, func(i, j int) bool { return profiles[i].Profile.ID < profiles[j].Profile.ID })
	settings.Profiles = profiles
	return &OnboardingService{base: NewService(q, db), settings: settings}, nil
}

// validateOnboardingProfile checks one operator-approved profile against the
// startup bounds: canonical IDs, bounded names, distinct supported platforms
// and allowlisted application identifiers.
func validateOnboardingProfile(profile OnboardingProfile) error {
	id, err := onboardingID(profile.Profile.ID)
	if err != nil || id.String() != profile.Profile.ID {
		return ErrOnboardingUnavailable
	}
	name := profile.Profile.Name
	if strings.TrimSpace(name) == "" || len(name) > maxProfileNameBytes ||
		!utf8.ValidString(name) || strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ErrOnboardingUnavailable
	}
	if len(profile.Profile.Platforms) == 0 || len(profile.Profile.Platforms) > maxProfilePlatforms {
		return ErrOnboardingUnavailable
	}
	if profile.StagingAppID != "" {
		if _, err := onboardingID(profile.StagingAppID); err != nil || profile.StagingProject == "" {
			return ErrOnboardingUnavailable
		}
	}
	seenPlatforms := map[onboarding.Platform]bool{}
	for _, platform := range profile.Profile.Platforms {
		if (platform != onboarding.PlatformAndroid && platform != onboarding.PlatformIOS) || seenPlatforms[platform] {
			return ErrOnboardingUnavailable
		}
		seenPlatforms[platform] = true
		if err := validateApplicationIdentifiers(profile.ApplicationIdentifiers[platform]); err != nil {
			return err
		}
	}
	if len(profile.ApplicationIdentifiers) != len(seenPlatforms) {
		return ErrOnboardingUnavailable
	}
	return nil
}

func validateApplicationIdentifiers(identifiers []string) error {
	if len(identifiers) < 1 || len(identifiers) > maxApplicationIdentifiers {
		return ErrOnboardingUnavailable
	}
	seen := map[string]bool{}
	for _, identifier := range identifiers {
		if len(identifier) < 1 || len(identifier) > maxIdentifierBytes ||
			!utf8.ValidString(identifier) || strings.IndexFunc(identifier, unicode.IsControl) >= 0 || seen[identifier] {
			return ErrOnboardingUnavailable
		}
		seen[identifier] = true
	}
	return nil
}

// copyOnboardingProfile deep-copies a profile so startup settings stay
// immutable even if the caller mutates its slices afterwards.
func copyOnboardingProfile(profile OnboardingProfile) OnboardingProfile {
	copied := profile
	copied.ApplicationIdentifiers = make(map[onboarding.Platform][]string, len(profile.ApplicationIdentifiers))
	copied.Profile.Platforms = append([]onboarding.Platform(nil), profile.Profile.Platforms...)
	for platform, ids := range profile.ApplicationIdentifiers {
		copied.ApplicationIdentifiers[platform] = append([]string(nil), ids...)
	}
	return copied
}

// acceptsCredential reports whether staging-pinned profiles restrict this
// credential. When any profile pins a staging project, only credentials
// matching that profile's app, project and staging environment are accepted;
// with no pinned profile, credentials are unrestricted.
func (s *OnboardingService) acceptsCredential(appID, profileID pgtype.UUID, environment onboarding.Environment, project string) bool {
	restricted := false
	approved := s.appProfile(appID)
	for _, profile := range s.settings.Profiles {
		if profile.StagingProject == "" {
			continue
		}
		restricted = true
		if profileID.Valid && profile.Profile.ID == profileID.String() &&
			(approved == "" || approved == profile.Profile.ID) &&
			(profile.StagingAppID == "" || profile.StagingAppID == appID.String()) &&
			environment == onboarding.EnvironmentStaging && project == profile.StagingProject {
			return true
		}
	}
	return !restricted
}

func (s *OnboardingService) appProfile(appID pgtype.UUID) string {
	for _, profile := range s.settings.Profiles {
		if profile.StagingAppID != "" && profile.StagingAppID == appID.String() {
			return profile.Profile.ID
		}
	}
	return ""
}

// onboardingID parses a canonical lowercase UUID; non-canonical forms are
// rejected so idempotency keys and ETags compare byte-for-byte.
func onboardingID(value string) (pgtype.UUID, error) {
	var id pgtype.UUID
	if len(value) != 36 || value != strings.ToLower(value) ||
		id.Scan(value) != nil || !id.Valid || id.Bytes == [16]byte{} || id.String() != value {
		return id, ErrInvalidID
	}
	return id, nil
}
func optionalOnboardingID(id pgtype.UUID) *string {
	if !id.Valid {
		return nil
	}
	value := id.String()
	return &value
}
func onboardingTime(value pgtype.Timestamptz) *string {
	if !value.Valid {
		return nil
	}
	s := value.Time.UTC().Format(time.RFC3339Nano)
	return &s
}
func operationView(op sqlc.ApplicationOnboardingOperation) onboarding.Operation {
	result := onboarding.Operation{
		ID:          op.ID.String(),
		Kind:        onboarding.OperationKind(op.Kind),
		State:       onboarding.OperationState(op.State),
		CreatedAt:   op.CreatedAt.Time.UTC().Format(time.RFC3339Nano),
		CompletedAt: onboardingTime(op.CompletedAt),
	}
	if op.FailureCode.Valid {
		result.FailureCode = &op.FailureCode.String
	}
	if op.ResultingRevision.Valid {
		value := strconv.FormatInt(op.ResultingRevision.Int64, 10)
		result.ResultingRevision = &value
	}
	return result
}
func setupView(row sqlc.GetApplicationOnboardingRow) onboarding.Readiness {
	result := onboarding.Readiness{
		ApplicationID:            row.PublicID.String(),
		ApplicationStatus:        onboarding.ApplicationStatus(row.ApplicationStatus),
		DispatchMode:             onboarding.DispatchMode(row.DispatchMode),
		Revision:                 strconv.FormatInt(row.Revision, 10),
		CurrentConfigurationID:   optionalOnboardingID(row.CurrentConfigurationID),
		CandidateConfigurationID: optionalOnboardingID(row.CandidateConfigurationID),
		EnrollmentProfileID:      optionalOnboardingID(row.EnrollmentProfileID),
		CohortID:                 optionalOnboardingID(row.CohortID),
		Checks:                   []onboarding.ReadinessCheck{},
		Blockers:                 []string{},
		NextActions:              []string{},
	}
	result.ChecksConfigurationID = result.CandidateConfigurationID
	if result.ChecksConfigurationID == nil {
		result.ChecksConfigurationID = result.CurrentConfigurationID
	}
	if row.Environment.Valid {
		v := onboarding.Environment(row.Environment.String)
		result.Environment = &v
	}
	if !row.CandidateConfigurationID.Valid && !row.CurrentConfigurationID.Valid {
		result.Blockers = append(result.Blockers, "FCM_NOT_CONFIGURED")
		result.NextActions = append(result.NextActions, "CONFIGURE_FCM")
	}
	if !row.EnrollmentProfileID.Valid {
		result.Blockers = append(result.Blockers, "ENROLLMENT_NOT_CONFIGURED")
		result.NextActions = append(result.NextActions, "CONFIGURE_ENROLLMENT")
	}
	if row.DispatchMode == "HELD" {
		result.Blockers = append(result.Blockers, "DISPATCH_APPROVAL_REQUIRED")
	}
	if row.ApplicationStatus == "PROVISIONING" {
		result.Blockers = append(result.Blockers, "RUNTIME_PENDING")
		result.NextActions = append(result.NextActions, "PREPARE_RUNTIME")
	}
	if !row.Greenfield && !row.CurrentConfigurationID.Valid {
		result.Blockers = append(result.Blockers, "LEGACY_ADOPTION_REQUIRED")
		result.NextActions = append(result.NextActions, "REVIEW_EXISTING_CONFIGURATION")
	}
	return result
}

func (s *OnboardingService) managed(ctx context.Context, id pgtype.UUID) (sqlc.GetApplicationOnboardingRow, error) {
	if _, err := s.base.require(ctx, authz.ApplicationsManage); err != nil {
		return sqlc.GetApplicationOnboardingRow{}, err
	}
	if err := validID(id); err != nil {
		return sqlc.GetApplicationOnboardingRow{}, err
	}
	row, err := s.base.q.GetApplicationOnboarding(ctx, id)
	return row, appError(err)
}

// Readiness returns the onboarding readiness snapshot for a managed application.
func (s *OnboardingService) Readiness(ctx context.Context, id pgtype.UUID) (onboarding.Readiness, error) {
	row, err := s.managed(ctx, id)
	if err != nil {
		return onboarding.Readiness{}, err
	}
	result := setupView(row)
	config := row.CandidateConfigurationID
	if !config.Valid {
		config = row.CurrentConfigurationID
	}
	if config.Valid {
		if err := s.appendProviderChecks(ctx, row, config, &result); err != nil {
			return result, err
		}
	}
	appendMissingChecks(&result)
	op, err := s.base.q.GetLastApplicationOnboardingOperation(ctx, row.ApplicationID)
	if err == nil {
		view := operationView(op)
		result.LastOperation = &view
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return result, err
	}
	return result, nil
}

// appendProviderChecks adds the stored provider checks for the effective
// configuration. A passed check whose expiry or runtime epochs no longer
// match is downgraded to inconclusive, and missing fresh OAuth verification
// becomes an explicit blocker.
func (s *OnboardingService) appendProviderChecks(ctx context.Context, row sqlc.GetApplicationOnboardingRow, config pgtype.UUID, result *onboarding.Readiness) error {
	checks, err := s.base.q.ListApplicationProviderChecks(ctx, sqlc.ListApplicationProviderChecksParams{
		ApplicationID:   row.ApplicationID,
		ConfigurationID: config,
	})
	if err != nil {
		return err
	}
	runtime, err := s.base.q.LockNotificationRuntime(ctx)
	if err != nil {
		return err
	}
	freshOAuth := false
	for _, c := range checks {
		outcome := onboarding.CheckOutcome(c.Outcome)
		fresh := c.ExpiresAt.Time.After(time.Now()) && c.OriginEpoch == runtime.OriginEpoch && c.SourceEpoch == runtime.SourceEpoch
		if outcome == onboarding.CheckPassed && !fresh {
			outcome = onboarding.CheckInconclusive
		}
		if c.Kind == "OAUTH" && outcome == onboarding.CheckPassed {
			freshOAuth = true
		}
		result.Checks = append(result.Checks, onboarding.ReadinessCheck{
			Code:      c.Kind,
			Outcome:   outcome,
			CheckedAt: onboardingTime(c.CheckedAt),
			ExpiresAt: onboardingTime(c.ExpiresAt),
		})
	}
	if freshOAuth {
		return nil
	}
	result.Blockers = append(result.Blockers, "FCM_NOT_VERIFIED")
	available, err := s.base.q.HasApplicationOnboardingVerifier(ctx, row.ApplicationID)
	if err != nil {
		return err
	}
	if available {
		result.NextActions = append(result.NextActions, "VERIFY_FCM")
	} else {
		result.Blockers = append(result.Blockers, "VERIFIER_NOT_CONFIGURED")
		result.NextActions = append(result.NextActions, "CONFIGURE_VERIFIER")
	}
	return nil
}

// appendMissingChecks makes absent evidence explicit; OAuth success cannot
// fill permission or device checks.
func appendMissingChecks(result *onboarding.Readiness) {
	for _, kind := range []string{"LOCAL_FORMAT", "OAUTH", "TARGET_PERMISSION", "DEVICE_DELIVERY"} {
		found := false
		for _, check := range result.Checks {
			if check.Code == kind {
				found = true
				break
			}
		}
		if !found {
			result.Checks = append(result.Checks, onboarding.ReadinessCheck{Code: kind, Outcome: onboarding.CheckNotChecked})
		}
	}
}

// Profiles lists the enrollment profiles available to a managed application.
func (s *OnboardingService) Profiles(ctx context.Context, id pgtype.UUID) ([]onboarding.Profile, error) {
	if _, err := s.managed(ctx, id); err != nil {
		return nil, err
	}
	results := make([]onboarding.Profile, 0, len(s.settings.Profiles))
	appProfile := s.appProfile(id)
	for _, p := range s.settings.Profiles {
		if (p.StagingAppID != "" || appProfile != "") && p.Profile.ID != appProfile {
			continue
		}
		copy := p.Profile
		copy.Platforms = append([]onboarding.Platform(nil), copy.Platforms...)
		results = append(results, copy)
	}
	return results, nil
}

// Approvals lists the consent approvals recorded for a managed application.
func (s *OnboardingService) Approvals(ctx context.Context, id pgtype.UUID) ([]onboarding.Approval, error) {
	row, err := s.managed(ctx, id)
	if err != nil {
		return nil, err
	}
	approvals, err := s.base.q.ListApplicationOnboardingApprovals(ctx, row.ApplicationID)
	if err != nil {
		return nil, err
	}
	if len(approvals) > maxListedApprovals {
		return nil, ErrOnboardingUnavailable
	}
	results := make([]onboarding.Approval, 0, len(approvals))
	for _, a := range approvals {
		status := onboarding.ApprovalStatus("VALID")
		if a.RevokedAt.Valid {
			status = "REVOKED"
		} else if !a.ExpiresAt.Time.After(time.Now()) {
			status = "EXPIRED"
		}
		results = append(results, onboarding.Approval{
			ID:        a.ID.String(),
			Kind:      onboarding.ApprovalKind(a.Kind),
			Status:    status,
			ExpiresAt: a.ExpiresAt.Time.UTC().Format(time.RFC3339Nano),
		})
	}
	return results, nil
}

// Operation returns one onboarding operation's current state.
func (s *OnboardingService) Operation(ctx context.Context, id, operationID pgtype.UUID) (onboarding.Operation, error) {
	row, err := s.managed(ctx, id)
	if err != nil {
		return onboarding.Operation{}, err
	}
	if err := validID(operationID); err != nil {
		return onboarding.Operation{}, err
	}
	operation, err := s.base.q.GetApplicationOnboardingOperation(ctx, sqlc.GetApplicationOnboardingOperationParams{
		ApplicationID: row.ApplicationID,
		ID:            operationID,
	})
	return operationView(operation), appError(err)
}

// fingerprint HMACs the canonical JSON form of value so key ordering cannot
// change the idempotency fingerprint.
func (s *OnboardingService) fingerprint(value any) ([]byte, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	var canonical any
	if json.Unmarshal(data, &canonical) != nil {
		return nil, onboarding.ErrInvalidRequest
	}
	data, err = json.Marshal(canonical)
	if err != nil {
		return nil, err
	}
	hash := hmac.New(sha256.New, s.settings.FingerprintKey)
	_, _ = hash.Write(data)
	return hash.Sum(nil), nil
}
func onboardingCondition(id pgtype.UUID, revision int64, pre OnboardingPreconditions) (pgtype.UUID, error) {
	key, err := onboardingID(pre.IdempotencyKey)
	if err != nil {
		return key, ErrInvalidPrecondition
	}
	if pre.IfMatch == "" {
		return key, ErrPreconditionRequired
	}
	if !validOnboardingETag(pre.IfMatch, id) {
		return key, ErrInvalidPrecondition
	}
	if pre.IfMatch != fmt.Sprintf("\"onboarding:%s:%d\"", id.String(), revision) {
		return key, ErrPreconditionFailed
	}
	return key, nil
}

// onboardingMutation carries the locked state every onboarding write shares:
// transaction queries, the managed application, the acting staff session and
// epoch, and the locked onboarding setup row.
type onboardingMutation struct {
	q       *sqlc.Queries
	app     sqlc.Application
	session staffWriteSession
	epoch   pgtype.UUID
	setup   sqlc.ApplicationOnboarding
}

func (s *OnboardingService) mutate(ctx context.Context, id pgtype.UUID, fn func(context.Context, onboardingMutation) error) error {
	if _, err := s.base.require(ctx, authz.ApplicationsManage); err != nil {
		return err
	}
	if err := validID(id); err != nil {
		return err
	}
	return s.base.writeAsStaff(ctx, func(ctx context.Context, q *sqlc.Queries, session staffWriteSession, epoch pgtype.UUID) error {
		if _, err := q.LockNotificationRuntime(ctx); err != nil {
			return err
		}
		app, err := lockManagedProject(ctx, q, id, session, epoch, 0)
		if err != nil {
			return err
		}
		setup, err := q.LockApplicationOnboarding(ctx, app.ID)
		if err != nil {
			return err
		}
		if app.Status == "RETIRED" {
			return ErrOnboardingConflict
		}
		return fn(ctx, onboardingMutation{q: q, app: app, session: session, epoch: epoch, setup: setup})
	})
}

// ConfigureEnrollment stores the enrollment configuration under preconditions.
func (s *OnboardingService) ConfigureEnrollment(ctx context.Context, id pgtype.UUID, input onboarding.EnrollmentRequest, pre OnboardingPreconditions) (onboarding.Readiness, bool, error) {
	if _, err := s.managed(ctx, id); err != nil {
		return onboarding.Readiness{}, false, err
	}
	body, err := json.Marshal(input)
	if err != nil {
		return onboarding.Readiness{}, false, err
	}
	validated, err := onboarding.DecodeEnrollmentRequest(strings.NewReader(string(body)))
	if err != nil {
		return onboarding.Readiness{}, false, err
	}
	var approved *OnboardingProfile
	for i := range s.settings.Profiles {
		if s.settings.Profiles[i].Profile.ID == validated.ProfileID {
			approved = &s.settings.Profiles[i]
			break
		}
	}
	appProfile := s.appProfile(id)
	if approved == nil || ((approved.StagingAppID != "" || appProfile != "") && approved.Profile.ID != appProfile) {
		return onboarding.Readiness{}, false, ErrOnboardingConflict
	}
	for _, p := range validated.Platforms {
		found := false
		for _, identifier := range approved.ApplicationIdentifiers[p.Platform] {
			if identifier == p.ApplicationIdentifier {
				found = true
				break
			}
		}
		if !found {
			return onboarding.Readiness{}, false, ErrOnboardingConflict
		}
	}
	fingerprint, err := s.fingerprint(validated)
	if err != nil {
		return onboarding.Readiness{}, false, err
	}
	var result onboarding.Readiness
	replay := false
	// Replay an identical unexpired request; otherwise configure under preconditions.
	err = s.mutate(ctx, id, func(ctx context.Context, m onboardingMutation) error {
		q, app, session, setup := m.q, m.app, m.session, m.setup
		key, err := onboardingID(pre.IdempotencyKey)
		if err != nil {
			return ErrInvalidPrecondition
		}
		old, err := q.FindApplicationOnboardingRequest(ctx, sqlc.FindApplicationOnboardingRequestParams{
			ApplicationID:  app.ID,
			ActorID:        session.actorID,
			Kind:           "ENROLLMENT",
			IdempotencyKey: key,
		})
		if err == nil {
			replayValid := hmac.Equal(old.RequestFingerprint, fingerprint) &&
				old.FingerprintKeyVersion == s.settings.FingerprintKeyVersion && old.ExpiresAt.Time.After(time.Now())
			if !replayValid {
				return ErrOnboardingConflict
			}
			replay = true
			return json.Unmarshal(old.ResponseData, &result)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err = onboardingCondition(id, setup.Revision, pre); err != nil {
			return err
		}
		if app.Status != "PROVISIONING" || setup.CurrentConfigurationID.Valid {
			return ErrOnboardingConflict
		}
		profile, _ := onboardingID(validated.ProfileID)
		if approved.StagingProject != "" && setup.CandidateConfigurationID.Valid && setup.EnrollmentProfileID != profile {
			return ErrOnboardingConflict
		}
		platforms, _ := json.Marshal(validated.Platforms)
		_, err = q.ConfigureApplicationEnrollment(ctx, sqlc.ConfigureApplicationEnrollmentParams{
			ApplicationID:       app.ID,
			EnrollmentProfileID: profile,
			EnrollmentPlatforms: platforms,
			Revision:            setup.Revision,
		})
		if err != nil {
			return casError(err)
		}
		row, err := q.GetApplicationOnboarding(ctx, id)
		if err != nil {
			return err
		}
		result = setupView(row)
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if err = q.SaveApplicationOnboardingRequest(ctx, sqlc.SaveApplicationOnboardingRequestParams{
			ApplicationID:         app.ID,
			ActorID:               session.actorID,
			Kind:                  "ENROLLMENT",
			IdempotencyKey:        key,
			RequestFingerprint:    fingerprint,
			FingerprintKeyVersion: s.settings.FingerprintKeyVersion,
			ResponseData:          data,
		}); err != nil {
			return err
		}
		return logChange(ctx, q, app, audit.ACTION_APPLICATION_ENROLLMENT_CONFIGURE, audit.ENTITY_TYPE_APPLICATION_ONBOARDING, app.ID, nil,
			map[string]any{"profile_id": profile.String(), "revision": result.Revision})
	})
	return result, replay, err
}

func uploadCandidateView(c sqlc.ApplicationProviderConfiguration, revision int64) onboarding.Candidate {
	return onboarding.Candidate{
		ID:                  c.ID.String(),
		State:               onboarding.CandidateStored,
		TargetProjectID:     c.TargetProjectID,
		ServiceAccountEmail: c.ServiceAccountEmail,
		Revision:            strconv.FormatInt(revision, 10),
	}
}

// StoreFCM stages FCM credentials under preconditions; credential bodies are
// never persisted in the operation queue.
func (s *OnboardingService) StoreFCM(ctx context.Context, id pgtype.UUID, input onboarding.FCMRequest, pre OnboardingPreconditions) (onboarding.Candidate, bool, error) {
	if _, err := s.managed(ctx, id); err != nil {
		return onboarding.Candidate{}, false, err
	}
	var identity struct {
		ClientEmail string `json:"client_email"`
	}
	if json.Unmarshal(input.ServiceAccount, &identity) != nil {
		return onboarding.Candidate{}, false, onboarding.ErrInvalidRequest
	}
	if fcm.ValidateServiceAccount(input.ServiceAccount, input.TargetProjectID, identity.ClientEmail) != nil {
		return onboarding.Candidate{}, false, onboarding.ErrInvalidRequest
	}
	if input.Environment != onboarding.EnvironmentStaging && input.Environment != onboarding.EnvironmentProduction {
		return onboarding.Candidate{}, false, onboarding.ErrInvalidRequest
	}
	var canonicalAccount map[string]string
	if json.Unmarshal(input.ServiceAccount, &canonicalAccount) != nil {
		return onboarding.Candidate{}, false, onboarding.ErrInvalidRequest
	}
	canonicalData, marshalErr := json.Marshal(canonicalAccount)
	input.ServiceAccount = canonicalData
	if marshalErr != nil {
		return onboarding.Candidate{}, false, onboarding.ErrInvalidRequest
	}
	if len(input.ServiceAccount) > maxServiceAccountBytes {
		return onboarding.Candidate{}, false, onboarding.ErrTooLarge
	}
	fingerprint, err := s.fingerprint(input)
	if err != nil {
		return onboarding.Candidate{}, false, err
	}
	var ingestion sqlc.ApplicationOnboardingIngestion
	var result onboarding.Candidate
	replay := false
	// Reserve the ingestion inside the transaction; external publication happens after commit.
	err = s.mutate(ctx, id, func(ctx context.Context, m onboardingMutation) error {
		q, app, session, epoch, setup := m.q, m.app, m.session, m.epoch, m.setup
		if !s.acceptsCredential(id, setup.EnrollmentProfileID, input.Environment, input.TargetProjectID) {
			return ErrOnboardingConflict
		}
		key, err := onboardingID(pre.IdempotencyKey)
		if err != nil {
			return ErrInvalidPrecondition
		}
		old, err := q.FindApplicationFCMIngestion(ctx, sqlc.FindApplicationFCMIngestionParams{
			ApplicationID:  app.ID,
			ActorID:        session.actorID,
			IdempotencyKey: key,
		})
		if err == nil {
			replayValid := old.FingerprintKeyVersion == s.settings.FingerprintKeyVersion &&
				hmac.Equal(old.RequestFingerprint, fingerprint) && old.ExpiresAt.Time.After(time.Now()) && old.State != "ABANDONED"
			if !replayValid {
				return ErrOnboardingConflict
			}
			if old.State == "RESERVED" && (old.SessionID != session.id || old.SessionEpoch != epoch || old.ExpectedRevision != setup.Revision) {
				return ErrOnboardingConflict
			}
			ingestion = old
			if old.State == "COMMITTED" {
				c, err := q.GetApplicationProviderConfiguration(ctx, sqlc.GetApplicationProviderConfigurationParams{
					ApplicationID: app.ID,
					ID:            old.ConfigurationID,
				})
				if err != nil {
					return err
				}
				result = uploadCandidateView(c, old.ExpectedRevision+1)
				replay = true
			}
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err = onboardingCondition(id, setup.Revision, pre); err != nil {
			return err
		}
		if app.Status == "HELD" || setup.Environment.Valid && setup.Environment.String != string(input.Environment) {
			return ErrOnboardingConflict
		}
		actorEpoch, err := q.GetOnboardingActorEpoch(ctx, session.actorID)
		if err != nil {
			return err
		}
		reservationID, err := newOnboardingID()
		if err != nil {
			return err
		}
		configurationID, err := newOnboardingID()
		if err != nil {
			return err
		}
		ingestion, err = q.ReserveApplicationFCMIngestion(ctx, sqlc.ReserveApplicationFCMIngestionParams{
			ID:                    reservationID,
			ApplicationID:         app.ID,
			ActorID:               session.actorID,
			SessionID:             session.id,
			SessionEpoch:          epoch,
			AuthEpoch:             actorEpoch,
			ExpectedRevision:      setup.Revision,
			IdempotencyKey:        key,
			RequestFingerprint:    fingerprint,
			FingerprintKeyVersion: s.settings.FingerprintKeyVersion,
			ConfigurationID:       configurationID,
			Environment:           string(input.Environment),
			TargetProjectID:       input.TargetProjectID,
			ServiceAccountEmail:   identity.ClientEmail,
		})
		return err
	})
	if err != nil || replay {
		return result, replay, err
	}
	// External publication is deliberately outside retryable DB transactions.
	staged, err := s.settings.Stager.Stage(ctx, provisioning.StageRequest{
		AppID:          id.String(),
		ReservationID:  ingestion.ID.String(),
		ConfigID:       ingestion.ConfigurationID.String(),
		Environment:    string(input.Environment),
		TargetProject:  input.TargetProjectID,
		ExpectedEmail:  identity.ClientEmail,
		ServiceAccount: input.ServiceAccount,
	})
	if err != nil {
		return result, false, ErrOnboardingUnavailable
	}
	if !stageResultMatches(staged, ingestion, id, input.Environment) {
		return result, false, ErrOnboardingUnavailable
	}
	// Commit the staged credential in a second transaction; the reservation
	// must still belong to this session and revision.
	err = s.mutate(ctx, id, func(ctx context.Context, m onboardingMutation) error {
		q, app, session, epoch, setup := m.q, m.app, m.session, m.epoch, m.setup
		current, err := q.GetApplicationFCMIngestion(ctx, sqlc.GetApplicationFCMIngestionParams{ApplicationID: app.ID, ID: ingestion.ID})
		if err != nil {
			return err
		}
		ownedBySession := current.ActorID == session.actorID && current.SessionID == session.id &&
			current.SessionEpoch == epoch && current.ExpiresAt.Time.After(time.Now())
		if !ownedBySession {
			return ErrOnboardingConflict
		}
		if current.State == "COMMITTED" {
			c, err := q.GetApplicationProviderConfiguration(ctx, sqlc.GetApplicationProviderConfigurationParams{
				ApplicationID: app.ID,
				ID:            current.ConfigurationID,
			})
			if err != nil {
				return err
			}
			result = uploadCandidateView(c, current.ExpectedRevision+1)
			replay = true
			return nil
		}
		if current.State != "RESERVED" || current.ExpectedRevision != setup.Revision {
			return ErrPreconditionFailed
		}
		c, err := q.CreateApplicationProviderConfiguration(ctx, sqlc.CreateApplicationProviderConfigurationParams{
			ID:                  ingestion.ConfigurationID,
			ApplicationID:       app.ID,
			Environment:         string(input.Environment),
			TargetProjectID:     input.TargetProjectID,
			ServiceAccountEmail: identity.ClientEmail,
			FileReference:       ingestion.ConfigurationID,
			CreatedBy:           session.actorID,
		})
		if err != nil {
			return err
		}
		updated, err := q.SetApplicationOnboardingCandidate(ctx, sqlc.SetApplicationOnboardingCandidateParams{
			ApplicationID:            app.ID,
			Environment:              pgtype.Text{String: string(input.Environment), Valid: true},
			CandidateConfigurationID: c.ID,
			Revision:                 setup.Revision,
		})
		if err != nil {
			return casError(err)
		}
		n, err := q.CompleteApplicationFCMIngestion(ctx, sqlc.CompleteApplicationFCMIngestionParams{ApplicationID: app.ID, ID: ingestion.ID})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrOnboardingConflict
		}
		result = uploadCandidateView(c, updated.Revision)
		return logChange(ctx, q, app, audit.ACTION_APPLICATION_FCM_CONFIGURE, audit.ENTITY_TYPE_APPLICATION_ONBOARDING, app.ID, nil,
			map[string]any{"configuration_id": c.ID.String(), "revision": result.Revision})
	})
	return result, replay, err
}

// queueAdmission carries the shared locked state the per-kind admission
// checks need, so each check reads as one named step instead of a long switch.
type queueAdmission struct {
	m        onboardingMutation
	command  OnboardingCommand
	configID pgtype.UUID
	runtime  sqlc.LockNotificationRuntimeRow
	policy   sqlc.GetApplicationOnboardingRow
}

// admitVerify checks verifier availability, configuration and rate budget.
// A test-installation dry run is deliberately unavailable here: it requires
// the later approved device/cohort execution path.
func (a queueAdmission) admitVerify(ctx context.Context) (pgtype.UUID, error) {
	q, app, setup := a.m.q, a.m.app, a.m.setup
	available, err := q.HasApplicationOnboardingVerifier(ctx, app.ID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if !available {
		return pgtype.UUID{}, ErrOnboardingUnavailable
	}
	if a.configID != setup.CandidateConfigurationID && a.configID != setup.CurrentConfigurationID {
		return pgtype.UUID{}, ErrOnboardingConflict
	}
	n, err := q.CountRecentApplicationFCMVerifications(ctx, app.ID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if n >= maxRecentVerifications {
		return pgtype.UUID{}, ErrOnboardingRateLimited
	}
	if a.command.TestInstallationID == nil {
		return pgtype.UUID{}, nil
	}
	testID, err := onboardingID(*a.command.TestInstallationID)
	if err != nil {
		return pgtype.UUID{}, err
	}
	if _, err = q.FindOnboardingTestInstallation(ctx, sqlc.FindOnboardingTestInstallationParams{
		ApplicationID: app.ID,
		PublicID:      testID,
	}); err != nil {
		return pgtype.UUID{}, appError(err)
	}
	return pgtype.UUID{}, ErrOnboardingUnavailable
}

// admitActivate adopts a greenfield candidate: provisioning only, no current
// configuration yet, with a fresh OAuth pass.
func (a queueAdmission) admitActivate(ctx context.Context) error {
	q, app, setup := a.m.q, a.m.app, a.m.setup
	activateReady := app.Status == "PROVISIONING" && !setup.CurrentConfigurationID.Valid &&
		a.configID == setup.CandidateConfigurationID && setup.EnrollmentProfileID.Valid && setup.Greenfield
	if !activateReady {
		return ErrOnboardingConflict
	}
	if a.runtime.Sealed || a.runtime.MigrationHold {
		return ErrOnboardingUnavailable
	}
	checks, err := q.ListApplicationProviderChecks(ctx, sqlc.ListApplicationProviderChecksParams{
		ApplicationID:   app.ID,
		ConfigurationID: a.configID,
	})
	if err != nil {
		return err
	}
	if !hasFreshOAuthPass(checks, a.runtime) {
		return ErrOnboardingConflict
	}
	return nil
}

// admitPromote swaps an active application's current configuration for its
// verified candidate.
func (a queueAdmission) admitPromote(ctx context.Context) error {
	q, app, setup := a.m.q, a.m.app, a.m.setup
	promoteReady := app.Status == "ACTIVE" && setup.CurrentConfigurationID.Valid &&
		a.configID == setup.CandidateConfigurationID && a.configID != setup.CurrentConfigurationID
	if !promoteReady {
		return ErrOnboardingConflict
	}
	checks, err := q.ListApplicationProviderChecks(ctx, sqlc.ListApplicationProviderChecksParams{
		ApplicationID:   app.ID,
		ConfigurationID: a.configID,
	})
	if err != nil {
		return err
	}
	if !hasFreshOAuthPass(checks, a.runtime) {
		return ErrOnboardingConflict
	}
	return nil
}

// admitRelease validates the consent approval and, for releases, retires a
// dead delegation in the same transaction. Test cohorts return their parsed
// installation list; releases return the cohort bound to the approval.
func (a queueAdmission) admitRelease(ctx context.Context) (approvalID, cohortID pgtype.UUID, installations []pgtype.UUID, err error) {
	q, app, setup := a.m.q, a.m.app, a.m.setup
	installations = make([]pgtype.UUID, 0)
	if app.Status != "ACTIVE" || a.configID != setup.CurrentConfigurationID {
		return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingConflict
	}
	approvalID, err = onboardingID(a.command.EvidenceID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, nil, err
	}
	approval, err := q.GetApplicationOnboardingApproval(ctx, sqlc.GetApplicationOnboardingApprovalParams{
		ApplicationID: app.ID,
		ID:            approvalID,
	})
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, nil, appError(err)
	}
	expectedKind := strings.TrimPrefix(string(a.command.Kind), "RELEASE_")
	approvalMatches := approval.Kind == expectedKind && approval.ConfigurationID == a.configID
	approvalLive := !approval.RevokedAt.Valid && !approval.ConsumedAt.Valid && approval.ExpiresAt.Time.After(time.Now())
	epochsMatch := approval.OriginEpoch == a.runtime.OriginEpoch && approval.SourceEpoch == a.runtime.SourceEpoch
	revisionsMatch := approval.ApplicationRevision == app.Revision && approval.DispatchRevision == a.policy.DispatchRevision
	if !approvalMatches || !approvalLive || !epochsMatch || !revisionsMatch {
		return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingConflict
	}
	if a.command.Kind == onboarding.OperationTestCohort {
		if a.policy.DispatchMode != "HELD" || len(a.command.InstallationIDs) < 1 || len(a.command.InstallationIDs) > maxCohortInstallations {
			return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingConflict
		}
		seen := map[pgtype.UUID]bool{}
		for _, raw := range a.command.InstallationIDs {
			value, err := onboardingID(raw)
			if err != nil || seen[value] {
				return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingConflict
			}
			seen[value] = true
			installations = append(installations, value)
		}
		return approvalID, pgtype.UUID{}, installations, nil
	}
	cohortID, err = onboardingID(a.command.CohortID)
	if err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, nil, err
	}
	if cohortID != setup.CohortID || cohortID != approval.CohortID {
		return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingConflict
	}
	previousMode := "HELD"
	if a.command.Kind == onboarding.OperationReleaseFull {
		previousMode = "PILOT"
	}
	if a.policy.DispatchMode != previousMode || setup.RuntimeGeneration <= 0 {
		return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingConflict
	}
	if a.runtime.Sealed || a.runtime.MigrationHold {
		return pgtype.UUID{}, pgtype.UUID{}, nil, ErrOnboardingUnavailable
	}
	// A live (or not yet bound) operation still owns the mutation slot.
	// Retiring a dead delegation and queuing its replacement commit together.
	if err := q.SupersedeUnusableOnboardingRelease(ctx, sqlc.SupersedeUnusableOnboardingReleaseParams{
		ApplicationID: app.ID, Kind: string(a.command.Kind),
	}); err != nil {
		return pgtype.UUID{}, pgtype.UUID{}, nil, err
	}
	return approvalID, cohortID, installations, nil
}

// Queue admits an onboarding command under preconditions and returns its operation.
func (s *OnboardingService) Queue(ctx context.Context, id pgtype.UUID, command OnboardingCommand, pre OnboardingPreconditions) (onboarding.Operation, bool, error) {
	if _, err := s.managed(ctx, id); err != nil {
		return onboarding.Operation{}, false, err
	}
	fingerprint, err := s.fingerprint(command)
	if err != nil {
		return onboarding.Operation{}, false, err
	}
	var result onboarding.Operation
	replay := false
	// Replay a matching operation within the window; otherwise validate the kind and queue it.
	err = s.mutate(ctx, id, func(ctx context.Context, m onboardingMutation) error {
		q, app, session, epoch, setup := m.q, m.app, m.session, m.epoch, m.setup
		key, err := onboardingID(pre.IdempotencyKey)
		if err != nil {
			return ErrInvalidPrecondition
		}
		old, err := q.FindApplicationOnboardingOperation(ctx, sqlc.FindApplicationOnboardingOperationParams{
			ApplicationID:  app.ID,
			ActorID:        session.actorID,
			Kind:           string(command.Kind),
			IdempotencyKey: key,
		})
		if err == nil {
			replayValid := old.FingerprintKeyVersion == s.settings.FingerprintKeyVersion && hmac.Equal(old.RequestFingerprint, fingerprint)
			if !replayValid {
				return ErrOnboardingConflict
			}
			if old.CreatedAt.Time.Add(operationReplayWindow).Before(time.Now()) {
				return ErrOnboardingConflict
			}
			result = queuedOperationView(old)
			replay = true
			return nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err = onboardingCondition(id, setup.Revision, pre); err != nil {
			return err
		}
		if app.Status == "HELD" {
			return ErrOnboardingConflict
		}
		configID := setup.CurrentConfigurationID
		if command.ConfigurationID != "" {
			configID, err = onboardingID(command.ConfigurationID)
			if err != nil {
				return err
			}
		}
		config, err := q.GetApplicationProviderConfiguration(ctx, sqlc.GetApplicationProviderConfigurationParams{
			ApplicationID: app.ID,
			ID:            configID,
		})
		if err != nil {
			return appError(err)
		}
		if config.State == "SUPERSEDED" {
			return ErrOnboardingConflict
		}
		runtime, err := q.LockNotificationRuntime(ctx)
		if err != nil {
			return err
		}
		policy, err := q.GetApplicationOnboarding(ctx, id)
		if err != nil {
			return err
		}
		if policy.DispatchRevision <= 0 && command.Kind != onboarding.OperationVerify {
			return ErrOnboardingUnavailable
		}
		admission := queueAdmission{m: m, command: command, configID: configID, runtime: runtime, policy: policy}
		var approvalID, cohortID, testID pgtype.UUID
		// pgx encodes nil slices as SQL NULL; non-cohort operations store '{}'.
		installations := make([]pgtype.UUID, 0)
		switch command.Kind {
		case onboarding.OperationVerify:
			testID, err = admission.admitVerify(ctx)
			if err != nil {
				return err
			}
		case onboarding.OperationActivate:
			if err := admission.admitActivate(ctx); err != nil {
				return err
			}
		case onboarding.OperationPromote:
			if err := admission.admitPromote(ctx); err != nil {
				return err
			}
		case onboarding.OperationTestCohort, onboarding.OperationReleasePilot, onboarding.OperationReleaseFull:
			approvalID, cohortID, installations, err = admission.admitRelease(ctx)
			if err != nil {
				return err
			}
		default:
			return onboarding.ErrInvalidRequest
		}
		actorEpoch, err := q.GetOnboardingActorEpoch(ctx, session.actorID)
		if err != nil {
			return err
		}
		revision, err := q.AdvanceApplicationOnboardingRevision(ctx, sqlc.AdvanceApplicationOnboardingRevisionParams{
			ApplicationID: app.ID,
			Revision:      setup.Revision,
		})
		if err != nil {
			return casError(err)
		}
		operationID, err := newOnboardingID()
		if err != nil {
			return err
		}
		operation, err := q.CreateApplicationOnboardingOperation(ctx, sqlc.CreateApplicationOnboardingOperationParams{
			ID:                          operationID,
			ApplicationID:               app.ID,
			Kind:                        string(command.Kind),
			ActorID:                     session.actorID,
			SessionID:                   session.id,
			SessionEpoch:                epoch,
			AuthEpoch:                   actorEpoch,
			IdempotencyKey:              key,
			RequestFingerprint:          fingerprint,
			FingerprintKeyVersion:       s.settings.FingerprintKeyVersion,
			ConfigurationID:             configID,
			ApprovalID:                  approvalID,
			CohortID:                    cohortID,
			TestInstallationID:          testID,
			ExpectedSetupRevision:       revision,
			ExpectedApplicationRevision: app.Revision,
			ExpectedDispatchRevision:    policy.DispatchRevision,
			OriginEpoch:                 runtime.OriginEpoch,
			SourceEpoch:                 runtime.SourceEpoch,
			InstallationIds:             installations,
			Reason:                      command.Reason,
		})
		if err != nil {
			return onboardingDBError(err)
		}
		result = operationView(operation)
		action := audit.ACTION_APPLICATION_FCM_VERIFY
		switch command.Kind {
		case onboarding.OperationActivate:
			action = audit.ACTION_APPLICATION_ENROLLMENT_ACTIVATE
		case onboarding.OperationPromote:
			action = audit.ACTION_APPLICATION_FCM_PROMOTE
		case onboarding.OperationTestCohort:
			action = audit.ACTION_APPLICATION_TEST_COHORT_CONFIGURE
		case onboarding.OperationReleasePilot, onboarding.OperationReleaseFull:
			action = audit.ACTION_APPLICATION_DISPATCH_RELEASE
		}
		return logChange(ctx, q, app, action, audit.ENTITY_TYPE_APPLICATION_ONBOARDING, app.ID, nil,
			map[string]any{"operation_id": operation.ID.String(), "kind": operation.Kind})
	})
	return result, replay, err
}

// Hold places dispatch on hold under preconditions.
func (s *OnboardingService) Hold(ctx context.Context, id pgtype.UUID, input onboarding.HoldRequest, pre OnboardingPreconditions) (onboarding.Readiness, bool, error) {
	if _, err := s.managed(ctx, id); err != nil {
		return onboarding.Readiness{}, false, err
	}
	data, err := json.Marshal(input)
	if err != nil {
		return onboarding.Readiness{}, false, err
	}
	if _, err = onboarding.DecodeHoldRequest(strings.NewReader(string(data))); err != nil {
		return onboarding.Readiness{}, false, err
	}
	fingerprint, err := s.fingerprint(input)
	if err != nil {
		return onboarding.Readiness{}, false, err
	}
	var result onboarding.Readiness
	replay := false
	// Replay an identical unexpired hold; otherwise hold dispatch under preconditions.
	err = s.mutate(ctx, id, func(ctx context.Context, m onboardingMutation) error {
		q, app, session, setup := m.q, m.app, m.session, m.setup
		key, err := onboardingID(pre.IdempotencyKey)
		if err != nil {
			return ErrInvalidPrecondition
		}
		old, err := q.FindApplicationOnboardingRequest(ctx, sqlc.FindApplicationOnboardingRequestParams{
			ApplicationID:  app.ID,
			ActorID:        session.actorID,
			Kind:           "HOLD",
			IdempotencyKey: key,
		})
		if err == nil {
			if old.FingerprintKeyVersion != s.settings.FingerprintKeyVersion || !hmac.Equal(old.RequestFingerprint, fingerprint) || !old.ExpiresAt.Time.After(time.Now()) {
				return ErrOnboardingConflict
			}
			replay = true
			return json.Unmarshal(old.ResponseData, &result)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if _, err = onboardingCondition(id, setup.Revision, pre); err != nil {
			return err
		}
		n, err := q.HoldApplicationOnboardingDispatch(ctx, app.ID)
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrOnboardingConflict
		}
		if err = q.SupersedeApplicationOnboardingMutations(ctx, app.ID); err != nil {
			return err
		}
		if _, err = q.AdvanceApplicationOnboardingRevision(ctx, sqlc.AdvanceApplicationOnboardingRevisionParams{
			ApplicationID: app.ID,
			Revision:      setup.Revision,
		}); err != nil {
			return casError(err)
		}
		row, err := q.GetApplicationOnboarding(ctx, id)
		if err != nil {
			return err
		}
		result = setupView(row)
		payload, err := json.Marshal(result)
		if err != nil {
			return err
		}
		if err = q.SaveApplicationOnboardingRequest(ctx, sqlc.SaveApplicationOnboardingRequestParams{
			ApplicationID:         app.ID,
			ActorID:               session.actorID,
			Kind:                  "HOLD",
			IdempotencyKey:        key,
			RequestFingerprint:    fingerprint,
			FingerprintKeyVersion: s.settings.FingerprintKeyVersion,
			ResponseData:          payload,
		}); err != nil {
			return err
		}
		return logChange(ctx, q, app, audit.ACTION_APPLICATION_DISPATCH_HOLD, audit.ENTITY_TYPE_APPLICATION_ONBOARDING, app.ID, nil,
			map[string]any{"reason": input.Reason, "revision": result.Revision})
	})
	return result, replay, err
}

// stageResultMatches verifies the provisioner echoed the exact reservation
// identity and a bounded payload size.
func stageResultMatches(staged provisioning.StageResult, ingestion sqlc.ApplicationOnboardingIngestion, id pgtype.UUID, environment onboarding.Environment) bool {
	return staged.Reference == ingestion.ConfigurationID.String() &&
		staged.AppID == id.String() &&
		staged.ConfigID == ingestion.ConfigurationID.String() &&
		staged.Environment == string(environment) &&
		staged.Size >= 1 && staged.Size <= maxServiceAccountBytes
}

// hasFreshOAuthPass reports whether a passed OAuth check is still unexpired
// and matches the current runtime epochs.
func hasFreshOAuthPass(checks []sqlc.ApplicationProviderCheck, runtime sqlc.LockNotificationRuntimeRow) bool {
	for _, check := range checks {
		if check.Kind == "OAUTH" && check.Outcome == "PASSED" && check.ExpiresAt.Time.After(time.Now()) &&
			check.OriginEpoch == runtime.OriginEpoch && check.SourceEpoch == runtime.SourceEpoch {
			return true
		}
	}
	return false
}

func onboardingDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrOnboardingConflict
	}
	return err
}

// Submission retries return the original acceptance snapshot; polling the operation
// resource separately exposes later completion and avoids stale setup ETags.
func queuedOperationView(op sqlc.ApplicationOnboardingOperation) onboarding.Operation {
	return onboarding.Operation{
		ID:        op.ID.String(),
		Kind:      onboarding.OperationKind(op.Kind),
		State:     onboarding.OperationPending,
		CreatedAt: op.CreatedAt.Time.UTC().Format(time.RFC3339Nano),
	}
}

func newOnboardingID() (pgtype.UUID, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return pgtype.UUID{}, ErrOnboardingUnavailable
	}
	return pgtype.UUID{Bytes: id, Valid: true}, nil
}
