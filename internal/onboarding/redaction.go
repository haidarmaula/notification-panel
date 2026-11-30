package onboarding

import "log/slog"

// String redacts the claim so target material never reaches logs or dumps.
func (CohortTargetClaim) String() string { return "[REDACTED]" }

// GoString redacts the claim in %#v formatting.
func (v CohortTargetClaim) GoString() string { return v.String() }

// LogValue redacts the claim in slog output.
func (v CohortTargetClaim) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalJSON redacts the claim in JSON output.
func (CohortTargetClaim) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

// String redacts the request so service-account material never reaches logs.
func (FCMRequest) String() string { return "[REDACTED]" }

// GoString redacts the request in %#v formatting.
func (v FCMRequest) GoString() string { return v.String() }

// LogValue redacts the request in slog output.
func (v FCMRequest) LogValue() slog.Value { return slog.StringValue(v.String()) }

// String redacts the policy so credential material never reaches logs.
func (ServerPolicy) String() string { return "[REDACTED]" }

// GoString redacts the policy in %#v formatting.
func (v ServerPolicy) GoString() string { return v.String() }

// LogValue redacts the policy in slog output.
func (v ServerPolicy) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalJSON redacts the policy in JSON output.
func (ServerPolicy) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

// String redacts the verifier policy so credential material never reaches logs.
func (VerifierPolicy) String() string { return "[REDACTED]" }

// GoString redacts the verifier policy in %#v formatting.
func (v VerifierPolicy) GoString() string { return v.String() }

// LogValue redacts the verifier policy in slog output.
func (v VerifierPolicy) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalJSON redacts the verifier policy in JSON output.
func (VerifierPolicy) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }
