// Package jobcase defines the exact, expiring service scope for a reviewed
// Bridge job. It grants neither general dispatch nor access to a node's files.
// The authenticator owns issuing the scope. This package only describes it.
package jobcase

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	Prefix                = "vrooli-bridge:case:v1:"
	Inventory             = "host inventory"
	Validate              = "scenario-to-desktop validate-artifact"
	QualifyWindows        = "scenario-to-desktop evidence qualify-windows"
	Bundle                = "evidence-bundle.tar.gz"
	QualificationBundle   = "windows-evidence-qualification.tar.gz"
	Receipt               = "evidence-receipt.json"
	MaxBundleBytes        = 256 << 10
	MaxQualificationBytes = 256 << 10
	QualificationSchema   = "windows-evidence-qualification/v1"
	MaxInventoryBytes     = 1 << 20
	MaxRequestAge         = 7 * 24 * time.Hour
	maxTimeoutSeconds     = 900
	Capability            = "reviewed_job"
	CapabilityVersion     = "1"
	ManagedProfile        = "managed_profile"
	InventoryProfile      = "inventory"
)

// AllowsStart is the common controller and worker admission window. A
// stop always remains possible, even after the execution window closes.
func AllowsStart(now, until time.Time, seconds int64) bool {
	left := until.Sub(now)
	return seconds >= 1 && seconds <= maxTimeoutSeconds && left <= MaxRequestAge && left >= time.Duration(seconds)*time.Second
}

// BundleLimit validates the only worker-owned output path and bounds the
// byte budget agreed by both sides of a desktop validation.
func BundleLimit(name, mediaType, flag string, maxBytes int64) (int64, bool) {
	if name != Bundle || mediaType != "application/gzip" || flag != "--evidence-output" || maxBytes <= 0 {
		return 0, false
	}
	return min(maxBytes, MaxBundleBytes), true
}

// QualificationLimit validates the only worker-owned result path for native
// Windows evidence qualification. Raw recordings never cross this boundary.
func QualificationLimit(name, mediaType, flag string, maxBytes int64) (int64, bool) {
	if name != QualificationBundle || mediaType != "application/gzip" || flag != "--qualification-output" || maxBytes <= 0 {
		return 0, false
	}
	return min(maxBytes, MaxQualificationBytes), true
}

// CaseOutputLimit selects the exact reviewed output contract for a verb.
func CaseOutputLimit(verb, name, mediaType, flag string, maxBytes int64) (int64, bool) {
	switch verb {
	case Validate:
		return BundleLimit(name, mediaType, flag, maxBytes)
	case QualifyWindows:
		return QualificationLimit(name, mediaType, flag, maxBytes)
	default:
		return 0, false
	}
}

// KeyDigest binds a review to the actual current paired key. A registry ID
// alone can survive an explicit key replacement for the same computer.
func KeyDigest(public ed25519.PublicKey) string {
	if len(public) != ed25519.PublicKeySize {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(public))
}

// Approval is the non-secret part of a verified service claim carried in
// the signed controller frame. The receiver checks it against local facts.
type Approval struct {
	Subject              string
	RequestID            string
	Scope                string
	EnrollmentGeneration int64
}

// Job contains the reviewed dispatch fields and the expected registry facts.
// Further effects (leases, injected credentials, deployment overrides) are
// deliberately outside v1. The request ID fixes the only permitted attempt.
type Job struct {
	NodeID               string   `json:"node_id"`
	EnrollmentKeyDigest  string   `json:"enrollment_key_digest"`
	EnrollmentGeneration int64    `json:"enrollment_generation"`
	OS                   string   `json:"os"`
	Arch                 string   `json:"arch"`
	RequestID            string   `json:"request_id"`
	Scenario             string   `json:"scenario"`
	Verb                 string   `json:"verb"`
	Args                 []string `json:"args"`
	TimeoutSeconds       int64    `json:"timeout_seconds"`
}

var (
	identifier       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	digest           = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	windowsPath      = regexp.MustCompile(`^[A-Za-z]:/[\p{L}\p{M}0-9 _./-]+\.[Ee][Xx][Ee]$`)
	windowsZipPath   = regexp.MustCompile(`^[A-Za-z]:/[\p{L}\p{M}0-9 _./-]+\.[Zz][Ii][Pp]$`)
	scenarioID       = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	qualificationRun = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)
	deviceName       = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[1-9]|lpt[1-9])$`)
	ErrInvalid       = errors.New("invalid Bridge case")
)

// A reviewed Windows path must name the same ordinary file from either
// platform. Windows resolves trailing dots, spaces and device names specially.
func validWindowsFile(value string, pattern *regexp.Regexp) bool {
	if len(value) > 1024 || !pattern.MatchString(value) || path.Clean(value) != value {
		return false
	}
	for _, part := range strings.Split(value[3:], "/") {
		stem, _, _ := strings.Cut(part, ".")
		if strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || deviceName.MatchString(strings.TrimRight(stem, " ")) {
			return false
		}
	}
	return true
}

func validWindowsExecutable(value string) bool { return validWindowsFile(value, windowsPath) }
func validWindowsZip(value string) bool        { return validWindowsFile(value, windowsZipPath) }

// Qualification is the reviewed input for verifying one completed local
// Windows lifecycle evidence pack. It never starts capture or chooses output.
type Qualification struct {
	Scenario   string `json:"scenario"`
	RunID      string `json:"run_id"`
	PackDigest string `json:"pack_digest"`
}

// Qualification accepts exactly the local pack path, its expected digest and
// the scenario/run identity recorded in that pack.
func (j Job) Qualification() (Qualification, error) {
	if j.Scenario != "scenario-to-desktop" || j.Verb != QualifyWindows || j.Arch != "amd64" || len(j.Args) != 8 {
		return Qualification{}, ErrInvalid
	}
	flags := make(map[string]string)
	for i := 0; i < len(j.Args); i += 2 {
		key, value := j.Args[i], j.Args[i+1]
		if _, ok := flags[key]; ok {
			return Qualification{}, ErrInvalid
		}
		switch key {
		case "--pack":
			if !validWindowsZip(value) {
				return Qualification{}, ErrInvalid
			}
		case "--pack-digest":
			if !digest.MatchString(value) {
				return Qualification{}, ErrInvalid
			}
		case "--scenario":
			if !scenarioID.MatchString(value) {
				return Qualification{}, ErrInvalid
			}
		case "--run-id":
			if !qualificationRun.MatchString(value) {
				return Qualification{}, ErrInvalid
			}
		default:
			return Qualification{}, ErrInvalid
		}
		flags[key] = value
	}
	if flags["--pack"] == "" || flags["--pack-digest"] == "" || flags["--scenario"] == "" || flags["--run-id"] == "" {
		return Qualification{}, ErrInvalid
	}
	return Qualification{Scenario: flags["--scenario"], RunID: flags["--run-id"], PackDigest: flags["--pack-digest"]}, nil
}

// Validation is the expected identity in the desktop validator's evidence.
type Validation struct {
	Scenario string `json:"scenario"`
	Journey  string `json:"journey"`
	Profile  string `json:"profile"`
	Digest   string `json:"digest"`
}

// Desktop accepts only the existing validator's inputs. The agent supplies
// the output path. A Windows path uses forward slashes in typed Bridge argv.
func (j Job) Desktop() (Validation, error) {
	if j.Scenario != "scenario-to-desktop" || j.Verb != Validate || len(j.Args) != 8 && len(j.Args) != 10 {
		return Validation{}, ErrInvalid
	}
	flags := make(map[string]string)
	for i := 0; i < len(j.Args); i += 2 {
		key, value := j.Args[i], j.Args[i+1]
		if _, ok := flags[key]; ok {
			return Validation{}, ErrInvalid
		}
		switch key {
		case "--artifact":
			if !validWindowsExecutable(value) {
				return Validation{}, ErrInvalid
			}
		case "--artifact-digest":
			if !digest.MatchString(value) {
				return Validation{}, ErrInvalid
			}
		case "--scenario", "--journey", "--profile":
			if !identifier.MatchString(value) {
				return Validation{}, ErrInvalid
			}
		default:
			return Validation{}, ErrInvalid
		}
		flags[key] = value
	}
	if flags["--artifact"] == "" || flags["--artifact-digest"] == "" || flags["--scenario"] == "" || flags["--journey"] == "" {
		return Validation{}, ErrInvalid
	}
	if flags["--profile"] == "" {
		flags["--profile"] = "normal"
	} else if flags["--profile"] != "normal" {
		return Validation{}, ErrInvalid
	}
	return Validation{Scenario: flags["--scenario"], Journey: flags["--journey"], Profile: flags["--profile"], Digest: flags["--artifact-digest"]}, nil
}

// IsInventory matches the whole read-only command shared by reviewed
// requests and the installed inventory worker.
func (j Job) IsInventory() bool {
	return j.Scenario == "vrooli" && j.Verb == Inventory && len(j.Args) == 1 && j.Args[0] == "--json" &&
		j.TimeoutSeconds >= 1 && j.TimeoutSeconds <= maxTimeoutSeconds
}

// Scope builds a non-secret approval identifier. A matching string supplied
// in a request confers no authority. Only verified service claims count.
func (j Job) Scope(subject string, until time.Time) (string, error) {
	if !identifier.MatchString(subject) || !identifier.MatchString(j.NodeID) || !identifier.MatchString(j.RequestID) ||
		!digest.MatchString(j.EnrollmentKeyDigest) || j.EnrollmentGeneration < 0 ||
		j.OS != "windows" || (j.Arch != "amd64" && j.Arch != "arm64") || j.TimeoutSeconds < 1 || j.TimeoutSeconds > maxTimeoutSeconds || until.Unix() <= 0 {
		return "", ErrInvalid
	}
	if !j.IsInventory() {
		switch j.Verb {
		case Validate:
			if _, err := j.Desktop(); err != nil {
				return "", err
			}
		case QualifyWindows:
			if _, err := j.Qualification(); err != nil {
				return "", err
			}
		default:
			return "", ErrInvalid
		}
	}
	payload, err := json.Marshal(struct {
		Subject string `json:"subject"`
		Until   int64  `json:"until"`
		Job     Job    `json:"job"`
	}{subject, until.Unix(), j})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s%d:%x", Prefix, until.Unix(), sha256.Sum256(payload)), nil
}

// Check binds the platform, paired identity and full typed input to a single
// service request. No string supplied by the caller conveys a grant.
func (j Job) Check(subject, scope string) (time.Time, error) {
	until, err := Deadline(scope)
	if err != nil {
		return time.Time{}, err
	}
	wanted, err := j.Scope(subject, until)
	if err != nil || wanted != scope {
		return time.Time{}, ErrInvalid
	}
	return until, nil
}

// Deadline recognizes the v1 shape. The holder must also match the exact
// scope recomputed from the verified subject and the actual job.
func Deadline(scope string) (time.Time, error) {
	rest, ok := strings.CutPrefix(scope, Prefix)
	seconds, sum, found := strings.Cut(rest, ":")
	if !ok || !found || len(sum) != 64 {
		return time.Time{}, ErrInvalid
	}
	unix, err := strconv.ParseInt(seconds, 10, 64)
	if err != nil || unix <= 0 || strconv.FormatInt(unix, 10) != seconds {
		return time.Time{}, ErrInvalid
	}
	if _, err = hex.DecodeString(sum); err != nil {
		return time.Time{}, ErrInvalid
	}
	return time.Unix(unix, 0).UTC(), nil
}
