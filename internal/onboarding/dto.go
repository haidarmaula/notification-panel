// Package onboarding contains the wire types and strict decoders for application onboarding.
package onboarding

import "encoding/json"

// Environment names the deployment target of an onboarding configuration.
type Environment string

// Deployment environments; values are wire contracts.
const (
	EnvironmentStaging    Environment = "staging"
	EnvironmentProduction Environment = "production"
)

// ApplicationStatus is the provisioning lifecycle state of an application.
type ApplicationStatus string

// Application lifecycle states; values are persisted contracts.
const (
	ApplicationProvisioning ApplicationStatus = "PROVISIONING"
	ApplicationActive       ApplicationStatus = "ACTIVE"
	ApplicationHeld         ApplicationStatus = "HELD"
	ApplicationRetired      ApplicationStatus = "RETIRED"
)

// DispatchMode controls how much delivery traffic an application releases.
type DispatchMode string

// Dispatch release modes; values are wire contracts.
const (
	DispatchHeld  DispatchMode = "HELD"
	DispatchPilot DispatchMode = "PILOT"
	DispatchFull  DispatchMode = "FULL"
)

// CheckOutcome is the result of one readiness check.
type CheckOutcome string

// Readiness check outcomes; values are wire contracts.
const (
	CheckNotChecked   CheckOutcome = "NOT_CHECKED"
	CheckPassed       CheckOutcome = "PASSED"
	CheckFailed       CheckOutcome = "FAILED"
	CheckInconclusive CheckOutcome = "INCONCLUSIVE"
)

// OperationKind identifies one protected onboarding operation.
type OperationKind string

// Onboarding operation kinds; values are wire contracts.
const (
	OperationVerify       OperationKind = "VERIFY"
	OperationActivate     OperationKind = "ACTIVATE"
	OperationPromote      OperationKind = "PROMOTE"
	OperationTestCohort   OperationKind = "TEST_COHORT"
	OperationReleasePilot OperationKind = "RELEASE_PILOT"
	OperationReleaseFull  OperationKind = "RELEASE_FULL"
)

// OperationState is the execution state of an onboarding operation.
type OperationState string

// Operation execution states; values are wire contracts.
const (
	OperationPending    OperationState = "PENDING"
	OperationRunning    OperationState = "RUNNING"
	OperationSucceeded  OperationState = "SUCCEEDED"
	OperationFailed     OperationState = "FAILED"
	OperationSuperseded OperationState = "SUPERSEDED"
)

// Platform names a mobile operating system supported by enrollment.
type Platform string

// Supported mobile platforms; values are wire contracts.
const (
	PlatformAndroid Platform = "ANDROID"
	PlatformIOS     Platform = "IOS"
)

// CandidateState is the verification lifecycle of an FCM credential candidate.
type CandidateState string

// Credential candidate states; values are wire contracts.
const (
	CandidateStored     CandidateState = "STORED"
	CandidateVerifying  CandidateState = "VERIFYING"
	CandidateVerified   CandidateState = "VERIFIED"
	CandidateRejected   CandidateState = "REJECTED"
	CandidateSuperseded CandidateState = "SUPERSEDED"
)

// ApprovalKind identifies the consent review gating a release.
type ApprovalKind string

// Consent approval kinds; values are wire contracts.
const (
	ApprovalTestCohort ApprovalKind = "TEST_COHORT"
	ApprovalPilot      ApprovalKind = "PILOT"
	ApprovalFull       ApprovalKind = "FULL"
)

// ApprovalStatus is the validity of a consent approval.
type ApprovalStatus string

// Consent approval states; values are wire contracts.
const (
	ApprovalValid   ApprovalStatus = "VALID"
	ApprovalExpired ApprovalStatus = "EXPIRED"
	ApprovalRevoked ApprovalStatus = "REVOKED"
)

// ReleaseMode selects the traffic scope of a release operation.
type ReleaseMode string

// Release traffic scopes; values are wire contracts.
const (
	ReleasePilot ReleaseMode = "PILOT"
	ReleaseFull  ReleaseMode = "FULL"
)

// Readiness is the onboarding snapshot of one application.
type Readiness struct {
	ApplicationID            string            `json:"application_id"`
	ApplicationStatus        ApplicationStatus `json:"application_status"`
	DispatchMode             DispatchMode      `json:"dispatch_mode"`
	Revision                 string            `json:"revision"`
	Environment              *Environment      `json:"environment"`
	CurrentConfigurationID   *string           `json:"current_configuration_id"`
	CandidateConfigurationID *string           `json:"candidate_configuration_id"`
	EnrollmentProfileID      *string           `json:"enrollment_profile_id"`
	CohortID                 *string           `json:"cohort_id"`
	ChecksConfigurationID    *string           `json:"checks_configuration_id"`
	Checks                   []ReadinessCheck  `json:"checks"`
	Blockers                 []string          `json:"blockers"`
	NextActions              []string          `json:"next_actions"`
	LastOperation            *Operation        `json:"last_operation"`
}

// ReadinessCheck is one evaluated readiness condition.
type ReadinessCheck struct {
	Code      string       `json:"code"`
	Outcome   CheckOutcome `json:"outcome"`
	CheckedAt *string      `json:"checked_at"`
	ExpiresAt *string      `json:"expires_at"`
}

// Operation is the wire view of one onboarding operation.
type Operation struct {
	ID                string         `json:"id"`
	Kind              OperationKind  `json:"kind"`
	State             OperationState `json:"state"`
	CreatedAt         string         `json:"created_at"`
	CompletedAt       *string        `json:"completed_at"`
	FailureCode       *string        `json:"failure_code"`
	ResultingRevision *string        `json:"resulting_revision"`
}

// Profile is an enrollment profile offered to an application.
type Profile struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Platforms []Platform `json:"platforms"`
}

// Candidate is the redacted wire view of an FCM credential candidate.
type Candidate struct {
	ID                  string         `json:"id"`
	State               CandidateState `json:"state"`
	TargetProjectID     string         `json:"target_project_id"`
	ServiceAccountEmail string         `json:"service_account_email"`
	Revision            string         `json:"revision"`
}

// Approval is the wire view of a consent review.
type Approval struct {
	ID        string         `json:"id"`
	Kind      ApprovalKind   `json:"kind"`
	Status    ApprovalStatus `json:"status"`
	ExpiresAt string         `json:"expires_at"`
}

// FCMRequest is a write-only request. ServiceAccount is never part of a response DTO.
type FCMRequest struct {
	Environment     Environment     `json:"environment"`
	TargetProjectID string          `json:"target_project_id"`
	ServiceAccount  json.RawMessage `json:"service_account"`
}

// EnrollmentRequest configures the enrollment profile and platforms.
type EnrollmentRequest struct {
	ProfileID string               `json:"profile_id"`
	Platforms []EnrollmentPlatform `json:"platforms"`
}

// EnrollmentPlatform binds one platform to its application identifier.
type EnrollmentPlatform struct {
	Platform              Platform `json:"platform"`
	ApplicationIdentifier string   `json:"application_identifier"`
}

// VerifyRequest asks for credential verification of a configuration.
type VerifyRequest struct {
	ConfigurationID    string  `json:"configuration_id"`
	TestInstallationID *string `json:"test_installation_id,omitempty"`
}

// ConfigurationRequest selects a configuration by ID.
type ConfigurationRequest struct {
	ConfigurationID string `json:"configuration_id"`
}

// TestCohortRequest imports an externally reviewed test cohort.
type TestCohortRequest struct {
	InstallationIDs []string `json:"installation_ids"`
	Reason          string   `json:"reason"`
	EvidenceID      string   `json:"evidence_id"`
}

// ReleaseRequest releases traffic under a consent approval.
type ReleaseRequest struct {
	Mode       ReleaseMode `json:"mode"`
	CohortID   string      `json:"cohort_id"`
	EvidenceID string      `json:"evidence_id"`
}

// HoldRequest places dispatch on hold with a reason.
type HoldRequest struct {
	Reason string `json:"reason"`
}
