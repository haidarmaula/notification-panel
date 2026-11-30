// Package response writes the canonical JSON envelope shared by every HTTP
// handler: {"success": bool, "message": string (omitted when empty),
// "data": any (omitted when nil)}. Success is derived from the status code
// and always present. The package is stateless and concurrency-safe.
package response

import (
	"encoding/json"
	"net/http"
)

// APIResponse is the canonical JSON envelope. Message and Data are omitted
// when empty/nil; Success is always serialized so clients can branch on it.
type APIResponse struct {
	// Success is derived from the HTTP status (status < 400), not set by callers.
	Success bool `json:"success"`

	// Message is an optional human-readable note, not a machine-parseable code.
	Message string `json:"message,omitempty"`

	// Data is the response payload; any JSON-serializable value is accepted.
	Data any `json:"data,omitempty"`
}

// JSON writes the canonical response envelope. It encodes the payload before
// committing headers so an invalid payload can return a generic JSON 500.
// A transport failure after commit aborts the response with http.ErrAbortHandler.
func JSON(w http.ResponseWriter, status int, data any, message string) {
	header := w.Header()
	header.Set("Content-Type", "application/json")
	if status == http.StatusNoContent || status == http.StatusNotModified || status/100 == 1 {
		w.WriteHeader(status)
		return
	}

	body, err := json.Marshal(APIResponse{
		Success: status < 400,
		Message: message,
		Data:    data,
	})
	if err != nil {
		status = http.StatusInternalServerError
		body = []byte(`{"success":false,"message":"internal server error"}`)
		header.Del("Content-Length")
		header.Del("ETag")
		header.Del("Location")
		header.Set("Cache-Control", "no-store")
	}
	w.WriteHeader(status)
	body = append(body, '\n')
	if n, err := w.Write(body); err != nil || n != len(body) {
		panic(http.ErrAbortHandler)
	}
}
