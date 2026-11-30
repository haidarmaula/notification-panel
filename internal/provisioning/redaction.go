package provisioning

import (
	"encoding/json"
	"log/slog"
)

const redactedValue = "[REDACTED]"

// String redacts the stage request so credentials never reach logs or dumps.
func (StageRequest) String() string { return redactedValue }

// GoString redacts the stage request in %#v formatting.
func (StageRequest) GoString() string { return redactedValue }

// LogValue redacts the stage request in slog output.
func (StageRequest) LogValue() slog.Value {
	return slog.StringValue(redactedValue)
}

// MarshalJSON preserves the credential-bearing stage wire payload. Callers
// must treat its output as secret and must not log it.
func (request StageRequest) MarshalJSON() ([]byte, error) {
	type stageRequestWire StageRequest
	return json.Marshal(stageRequestWire(request))
}

// String redacts the policy so credential material never reaches logs.
func (Policy) String() string { return redactedValue }

// GoString redacts the policy in %#v formatting.
func (Policy) GoString() string { return redactedValue }

// LogValue redacts the policy in slog output.
func (Policy) LogValue() slog.Value {
	return slog.StringValue(redactedValue)
}

// MarshalJSON redacts the policy in JSON output.
func (Policy) MarshalJSON() ([]byte, error) {
	return json.Marshal(redactedValue)
}
