// Package applications manages the provisioning registry, explicit staff
// grants and the application-scoped business routes (users, segments,
// campaigns, templates, uploads, audit) behind current-DB authority checks.
package applications

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"hello/internal/database/sqlc"

	"github.com/jackc/pgx/v5/pgtype"
)

var (
	// ErrInvalidKey reports an application key outside the allowed pattern.
	ErrInvalidKey = errors.New("invalid application key")
	// ErrInvalidName reports an empty, overlong or control-character name.
	ErrInvalidName = errors.New("invalid application name")
	// ErrInvalidID reports an absent or invalid application UUID.
	ErrInvalidID = errors.New("invalid application id")
	// ErrInvalidStaffID reports an absent or invalid staff identifier.
	ErrInvalidStaffID = errors.New("invalid staff id")
	// ErrInvalidPagination reports page/limit outside the allowed bounds.
	ErrInvalidPagination = errors.New("invalid pagination")
	// ErrKeyExists reports an application key collision.
	ErrKeyExists = errors.New("application key already exists")
	// ErrStaffNotFound reports an absent grant target.
	ErrStaffNotFound = errors.New("staff user not found")
	// ErrStaffInactive reports a deactivated grant target.
	ErrStaffInactive = errors.New("staff user is inactive")
	// ErrGrantNotFound reports an absent staff grant.
	ErrGrantNotFound = errors.New("application grant not found")
	// ErrInvalidPrecondition reports a malformed or conflicting HTTP precondition.
	ErrInvalidPrecondition = errors.New("invalid precondition")
	// ErrPreconditionRequired reports a mutation without a required precondition.
	ErrPreconditionRequired = errors.New("precondition required")
	// ErrPreconditionFailed reports a precondition mismatch against the current revision.
	ErrPreconditionFailed = errors.New("precondition failed")
)
var keyPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{1,61}[a-z0-9]$`)

const (
	maxNotificationTitleBytes = 255
	maxNotificationBodyBytes  = 4096
)

func validNotificationContent(title, body string) bool {
	return utf8.ValidString(title) && utf8.ValidString(body) &&
		strings.TrimSpace(title) != "" && strings.TrimSpace(body) != "" &&
		len(title) <= maxNotificationTitleBytes && len(body) <= maxNotificationBodyBytes &&
		!strings.ContainsRune(title, 0) && !strings.ContainsRune(body, 0)
}

func validateKey(key string) error {
	if !keyPattern.MatchString(key) {
		return ErrInvalidKey
	}
	return nil
}
func cleanName(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", ErrInvalidName
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", ErrInvalidName
		}
	}
	name = strings.TrimSpace(name)
	if len(name) == 0 || len(name) > 128 {
		return "", ErrInvalidName
	}
	return name, nil
}
func pageOffset(page, limit int32) (int32, error) {
	if page < 1 || page > 1000 || limit < 1 || limit > 100 {
		return 0, ErrInvalidPagination
	}
	return (page - 1) * limit, nil
}
func validID(id pgtype.UUID) error {
	if !id.Valid {
		return ErrInvalidID
	}
	return nil
}

// Preconditions model supported HTTP conditions without trusting client revision
// data. Compare exact server-built strong tags after current authority checks.
type Preconditions struct{ IfMatch, IfNoneMatch string }

func validStrongTag(tag string) bool {
	if len(tag) < 3 || tag[0] != '"' || tag[len(tag)-1] != '"' {
		return false
	}
	for _, b := range []byte(tag[1 : len(tag)-1]) {
		if b < 0x21 || b > 0x7e || b == '"' {
			return false
		}
	}
	return true
}
func (c Preconditions) validate(allowCreate bool) error {
	if c.IfMatch == "" && c.IfNoneMatch == "" {
		return ErrPreconditionRequired
	}
	if c.IfMatch != "" && c.IfNoneMatch != "" {
		return ErrInvalidPrecondition
	}
	if c.IfNoneMatch != "" {
		if !allowCreate || c.IfNoneMatch != "*" {
			return ErrInvalidPrecondition
		}
		return nil
	}
	if !validStrongTag(c.IfMatch) {
		return ErrInvalidPrecondition
	}
	return nil
}

// ApplicationETag builds the strong concurrency tag for an application row.
func ApplicationETag(app sqlc.Application) string {
	return fmt.Sprintf(`"app:%s:%d"`, app.PublicID.String(), app.Revision)
}

// GrantETag builds the strong concurrency tag for a grant under a verified application.
func GrantETag(app sqlc.Application, g sqlc.ApplicationStaffGrant) string {
	return GrantETagForID(app.PublicID, g)
}

// GrantResult carries a grant and whether it was newly created.
type GrantResult struct {
	Grant   sqlc.ApplicationStaffGrant
	Created bool
}

// GrantETagForID formats a verified route's public app UUID and returned grant.
// It is a concurrency token, not proof of membership or operation permission.
func GrantETagForID(id pgtype.UUID, g sqlc.ApplicationStaffGrant) string {
	return fmt.Sprintf(`"grant:%s:%d:%d"`, id.String(), g.StaffID, g.Revision)
}
