package applications

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestCategorizeSegmentImport(t *testing.T) {
	got := categorizeSegmentImport(
		[]string{"001", "missing", "peer", "001", "missing", "PEER", "001"},
		[]string{"peer", "001"},
	)
	want := segmentImportPreview{
		Matched:    []string{"001", "peer"},
		Duplicates: []string{"001", "missing", "001"},
		NotFound:   []string{"missing", "PEER"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("categorizeSegmentImport() = %+v, want %+v", got, want)
	}
}

func TestValidSegmentImportIDs(t *testing.T) {
	for _, tt := range []struct {
		name   string
		ids    []string
		unique bool
		valid  bool
	}{
		{"preserves leading zeros", []string{"001", "1"}, true, true},
		{"allows duplicates in preview", []string{"001", "001"}, false, true},
		{"rejects duplicates on create", []string{"001", "001"}, true, false},
		{"rejects blanks", []string{" \t"}, false, false},
		{"rejects NUL", []string{"a\x00"}, false, false},
		{"accepts 100 characters", []string{strings.Repeat("界", 100)}, false, true},
		{"rejects 101 characters", []string{strings.Repeat("界", 101)}, false, false},
		{"rejects too many rows", make([]string, maxSegmentImportIDs+1), false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := validSegmentImportIDs(tt.ids, tt.unique); got != tt.valid {
				t.Fatalf("validSegmentImportIDs() = %t, want %t", got, tt.valid)
			}
		})
	}
}

func TestSegmentImportRejectsInvalidRequestsBeforeResolvingUsers(t *testing.T) {
	var h Handler
	for _, tt := range []struct {
		name    string
		method  string
		body    string
		handler http.HandlerFunc
	}{
		{"empty preview", http.MethodPost, `{"external_ids":[]}`, h.PreviewSegmentImport},
		{"invalid preview ID", http.MethodPost, `{"external_ids":[42]}`, h.PreviewSegmentImport},
		{"duplicate confirmed ID", http.MethodPost, `{"name":"A","external_ids":["001","001"]}`, h.WriteSegment},
		{"import in update", http.MethodPut, `{"name":"A","external_ids":["001"]}`, h.WriteSegment},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequest(tt.method, "/", strings.NewReader(tt.body))
			r.Header.Set("Content-Type", "application/json")
			r.SetPathValue("app_id", "11111111-1111-4111-8111-111111111111")
			r.SetPathValue("segment_id", "1")
			w := httptest.NewRecorder()
			tt.handler(w, r)
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid request body") {
				t.Fatalf("got %d %s, want invalid request body", w.Code, w.Body.String())
			}
		})
	}
}
