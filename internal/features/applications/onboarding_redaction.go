package applications

import "log/slog"

// String redacts the settings so credentials never reach logs or dumps.
func (OnboardingSettings) String() string { return "[REDACTED]" }

// GoString redacts the settings in %#v formatting.
func (v OnboardingSettings) GoString() string { return v.String() }

// LogValue redacts the settings in slog output.
func (v OnboardingSettings) LogValue() slog.Value { return slog.StringValue(v.String()) }

// MarshalJSON redacts the settings in JSON output.
func (OnboardingSettings) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

// String redacts the service so credentials never reach logs or dumps.
func (*OnboardingService) String() string { return "[REDACTED]" }

// GoString redacts the service in %#v formatting.
func (v *OnboardingService) GoString() string { return v.String() }

// LogValue redacts the service in slog output.
func (v *OnboardingService) LogValue() slog.Value { return slog.StringValue(v.String()) }
