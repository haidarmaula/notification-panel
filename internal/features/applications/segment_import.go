package applications

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"hello/internal/audit"
	"hello/internal/authz"
	"hello/internal/database/sqlc"
	"hello/internal/httprequest"
	"hello/pkg/response"

	"github.com/jackc/pgx/v5/pgtype"
)

const maxSegmentImportIDs = 1000

var errSegmentImportChanged = errors.New("segment import matches changed; run the preview again")

type segmentImportPreview struct {
	Matched    []string `json:"matched"`
	Duplicates []string `json:"duplicates"`
	NotFound   []string `json:"not_found"`
}

type segmentMemberSnapshot struct {
	SegmentID int64 `json:"segment_id"`
	UserID    int64 `json:"user_id"`
}

func validSegmentImportIDs(ids []string, unique bool) bool {
	if len(ids) > maxSegmentImportIDs {
		return false
	}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if strings.TrimSpace(id) == "" || strings.ContainsRune(id, 0) || utf8.RuneCountInString(id) > 100 {
			return false
		}
		if unique && seen[id] {
			return false
		}
		if unique {
			seen[id] = true
		}
	}
	return true
}

func categorizeSegmentImport(ids, found []string) segmentImportPreview {
	matches := make(map[string]bool, len(found))
	for _, id := range found {
		matches[id] = true
	}
	result := segmentImportPreview{Matched: []string{}, Duplicates: []string{}, NotFound: []string{}}
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		switch {
		case seen[id]:
			result.Duplicates = append(result.Duplicates, id)
		case matches[id]:
			result.Matched = append(result.Matched, id)
		default:
			result.NotFound = append(result.NotFound, id)
		}
		seen[id] = true
	}
	return result
}

func requireSegmentImportPermissions(ctx context.Context, q sqlc.Querier, id pgtype.UUID) error {
	authority := authz.NewApplicationAuthorizer(q)
	if _, err := authority.RequireApplication(ctx, id, authz.UsersRead); err != nil {
		return err
	}
	_, err := authority.RequireApplication(ctx, id, authz.MembersWrite)
	return err
}

func (s *Service) previewSegmentImport(ctx context.Context, id pgtype.UUID, ids []string) (segmentImportPreview, error) {
	authority := authz.NewApplicationAuthorizer(s.q)
	scope, err := authority.RequireApplication(ctx, id, authz.SegmentsWrite)
	if err != nil {
		return segmentImportPreview{}, err
	}
	if err := requireSegmentImportPermissions(ctx, s.q, id); err != nil {
		return segmentImportPreview{}, err
	}
	found, err := s.q.FindScopedSegmentImportUsers(ctx, sqlc.FindScopedSegmentImportUsersParams{ApplicationID: scope.ApplicationID, ExternalIds: ids})
	if err != nil {
		return segmentImportPreview{}, err
	}
	return categorizeSegmentImport(ids, found), nil
}

func writeSegmentImportMembers(ctx context.Context, q *sqlc.Queries, app sqlc.Application, segmentID int64, ids []string) error {
	members, err := q.CreateScopedSegmentImportedMembers(ctx, sqlc.CreateScopedSegmentImportedMembersParams{
		ApplicationID: app.ID, SegmentID: segmentID, ExternalIds: ids,
	})
	if err != nil {
		return err
	}
	if len(members) != len(ids) {
		return errSegmentImportChanged
	}
	for _, member := range members {
		snapshot := segmentMemberSnapshot{SegmentID: segmentID, UserID: member.UserID}
		if err := logChange(ctx, q, app, audit.ACTION_SEGMENT_MEMBER_ADD, audit.ENTITY_TYPE_SEGMENT_MEMBER, member.ID, nil, snapshot); err != nil {
			return err
		}
	}
	return nil
}

// PreviewSegmentImport resolves external IDs in the selected application without saving members.
func (h *Handler) PreviewSegmentImport(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if _, err := query(r); err != nil {
		writeError(w, err)
		return
	}
	var input struct {
		ExternalIDs []string `json:"external_ids"`
	}
	if !httprequest.DecodeStrictJSONObject(w, r, &input, httprequest.SegmentImportJSONLimit, "external_ids") {
		return
	}
	if len(input.ExternalIDs) == 0 || !validSegmentImportIDs(input.ExternalIDs, false) {
		badBody(w)
		return
	}
	preview, err := h.service.previewSegmentImport(r.Context(), id, input.ExternalIDs)
	if err != nil {
		writeError(w, err)
		return
	}
	response.JSON(w, http.StatusOK, preview, "success")
}
