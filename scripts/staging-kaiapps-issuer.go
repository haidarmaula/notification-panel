//go:build ignore

// Prepare a staging-only issuer cutover from protected local policy files.
package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"hello/internal/cryptokey"
	"hello/internal/jsonobject"

	"github.com/jackc/pgx/v5/pgtype"
)

//go:embed sql/staging-kaiapps-cutover.sql
var cutoverSQL string

type account struct {
	Subject    string `json:"subject"`
	ExternalID string `json:"external_id"`
	CreateUser bool   `json:"create_user"`
}

type issuerPlan struct {
	AppID           string    `json:"app_id"`
	OriginEpoch     string    `json:"origin_epoch"`
	SourceEpoch     string    `json:"source_epoch"`
	Generation      int64     `json:"generation"`
	VerificationKey []byte    `json:"verification_key"`
	OriginKey       []byte    `json:"origin_key"`
	Accounts        []account `json:"accounts"`
}

func canonicalID(value string) bool {
	var id pgtype.UUID
	return id.Scan(value) == nil && id.Valid && id.Bytes != [16]byte{} && id.String() == value
}

func validText(value string, limit int) bool {
	return value != "" && len(value) <= limit && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}

func parsePlan(data []byte, mappingOnly bool) (issuerPlan, error) {
	var plan issuerPlan
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if !jsonobject.UniqueLowercaseFields(data) || d.Decode(&plan) != nil || d.Decode(new(any)) != io.EOF ||
		!canonicalID(plan.AppID) || !canonicalID(plan.OriginEpoch) || !canonicalID(plan.SourceEpoch) ||
		plan.Generation < 1 {
		return plan, errors.New("invalid reviewed issuer plan")
	}
	if mappingOnly {
		if len(plan.Accounts) == 0 || len(plan.VerificationKey) != 0 || len(plan.OriginKey) != 0 {
			return plan, errors.New("mapping plan requires accounts and no replacement keys")
		}
	} else if !cryptokey.StrongEd25519PublicKey(plan.VerificationKey) ||
		!cryptokey.StrongEd25519PublicKey(plan.OriginKey) || bytes.Equal(plan.VerificationKey, plan.OriginKey) {
		return plan, errors.New("invalid replacement verification keys")
	}
	subjects, externalIDs := map[string]bool{}, map[string]bool{}
	for _, entry := range plan.Accounts {
		if !validText(entry.Subject, 255) || !validText(entry.ExternalID, 100) ||
			subjects[entry.Subject] || externalIDs[entry.ExternalID] {
			return plan, errors.New("invalid or repeated account mapping")
		}
		subjects[entry.Subject], externalIDs[entry.ExternalID] = true, true
	}
	return plan, nil
}

func updateMobilePolicy(data []byte, plan issuerPlan, mappingOnly bool) ([]byte, string, error) {
	var policy map[string]json.RawMessage
	var projects []map[string]json.RawMessage
	if !jsonobject.UniqueLowercaseFields(data) || json.Unmarshal(data, &policy) != nil ||
		json.Unmarshal(policy["projects"], &projects) != nil {
		return nil, "", errors.New("invalid protected mobile policy")
	}
	var namespace string
	for _, project := range projects {
		var id string
		if json.Unmarshal(project["app_id"], &id) != nil || !canonicalID(id) {
			return nil, "", errors.New("invalid mobile project")
		}
		if id != plan.AppID {
			continue
		}
		var current, origin []byte
		if namespace != "" || json.Unmarshal(project["namespace"], &namespace) != nil || !validText(namespace, 255) ||
			json.Unmarshal(project["verification_key"], &current) != nil || !cryptokey.StrongEd25519PublicKey(current) ||
			json.Unmarshal(project["origin_key"], &origin) != nil || !cryptokey.StrongEd25519PublicKey(origin) ||
			bytes.Equal(current, origin) {
			return nil, "", errors.New("expected one mobile project with valid verification keys")
		}
		if !mappingOnly {
			if bytes.Equal(current, plan.VerificationKey) || bytes.Equal(origin, plan.OriginKey) ||
				bytes.Equal(current, plan.OriginKey) || bytes.Equal(origin, plan.VerificationKey) {
				return nil, "", errors.New("expected two new independent verification keys")
			}
			project["verification_key"], _ = json.Marshal(plan.VerificationKey)
			project["origin_key"], _ = json.Marshal(plan.OriginKey)
		}
	}
	if namespace == "" {
		return nil, "", errors.New("target application absent from mobile policy")
	}
	if mappingOnly {
		return data, namespace, nil
	}
	policy["projects"], _ = json.Marshal(projects)
	candidate, err := json.MarshalIndent(policy, "", "  ")
	return append(candidate, '\n'), namespace, err
}

func serverDigest(serverPolicy, mobilePolicy []byte) string {
	server, mobile := sha256.Sum256(serverPolicy), sha256.Sum256(mobilePolicy)
	return fmt.Sprintf("%x", sha256.Sum256(append(server[:], mobile[:]...)))
}

func prepareSQL(plan issuerPlan, namespace, previous, next string, accounts []account) []byte {
	raw, _ := json.Marshal(accounts)
	// Values crossing the SQL boundary are validated UUIDs, hex digests, or hex-encoded UTF-8.
	return fmt.Appendf(nil, "BEGIN;\nSET LOCAL lock_timeout='3s';\n"+
		"SET LOCAL hello.cutover_app='%s';\nSET LOCAL hello.cutover_generation='%d';\n"+
		"SET LOCAL hello.cutover_origin='%s';\nSET LOCAL hello.cutover_source='%s';\n"+
		"SET LOCAL hello.cutover_namespace='%s';\nSET LOCAL hello.cutover_accounts='%s';\n"+
		"SET LOCAL hello.cutover_previous='%s';\nSET LOCAL hello.cutover_next='%s';\n%s\nCOMMIT;\n",
		plan.AppID, plan.Generation, plan.OriginEpoch, plan.SourceEpoch,
		hex.EncodeToString([]byte(namespace)), hex.EncodeToString(raw), previous, next, cutoverSQL)
}

func readInput(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("input could not be read within its size limit")
	}
	return data, nil
}

func prepare(serverPath, mobilePath, planPath, output string, mappingOnly bool) error {
	server, err := readInput(serverPath)
	if err != nil {
		return err
	}
	mobile, err := readInput(mobilePath)
	if err != nil {
		return err
	}
	data, err := readInput(planPath)
	if err != nil {
		return err
	}
	plan, err := parsePlan(data, mappingOnly)
	if err != nil {
		return err
	}
	candidate, namespace, err := updateMobilePolicy(mobile, plan, mappingOnly)
	if err != nil {
		return err
	}
	previous, next := serverDigest(server, mobile), serverDigest(server, candidate)
	if err := os.Mkdir(output, 0o700); err != nil {
		return err
	}
	if mappingOnly {
		return os.WriteFile(filepath.Join(output, "map-accounts.sql"), prepareSQL(plan, namespace, previous, previous, plan.Accounts), 0o600)
	}
	for name, data := range map[string][]byte{
		"mobile-policy.previous.json": mobile,
		"mobile-policy.next.json":     candidate,
		"cutover.sql":                 prepareSQL(plan, namespace, previous, next, plan.Accounts),
		"rollback.sql":                prepareSQL(plan, namespace, next, previous, nil),
	} {
		if err := os.WriteFile(filepath.Join(output, name), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

func main() {
	server := flag.String("server-policy", "", "protected server policy file")
	mobile := flag.String("mobile-policy", "", "protected current mobile policy file")
	plan := flag.String("plan", "", "reviewed issuer and account mapping JSON")
	output := flag.String("out", "", "new private output directory")
	mappingOnly := flag.Bool("map-only", false, "prepare account mappings without changing issuer keys")
	flag.Parse()
	if *server == "" || *mobile == "" || *plan == "" || *output == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := prepare(*server, *mobile, *plan, *output, *mappingOnly); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "Prepare staging issuer cutover:", err)
		os.Exit(1)
	}
	fmt.Println("Prepared private policy candidates and guarded cutover SQL.")
}
