// Package verification defines the agent and commerce contract for anonymous, bounded website checks. Payment and buyer
// delivery belong to LPBS. The browser never receives its service credential.
package verification

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	Path          = "/api/v1/verifications"
	Running       = "running"
	Passed        = "passed"
	Failed        = "failed"
	Unavailable   = "unavailable"
	MaxExecution  = 45 * time.Second
	MaxImage      = 1 << 20
	MaxTextLength = 120
	MaxURLLength  = 2048
)

type Input struct {
	URL         string       `json:"url"`
	Profile     string       `json:"profile"`
	ExpectText  string       `json:"expect_text,omitempty"`
	Interaction *Interaction `json:"interaction,omitempty"`
}

// Interaction identifies one exact accessible button name. Arbitrary script,
// selectors, typing, form submission and privileged browser profiles are absent.
type Interaction struct {
	Click      string `json:"click"`
	ExpectText string `json:"expect_text"`
}

type Report struct {
	SiteGrant          *SiteGrant `json:"site_grant,omitempty"`
	ID                 string     `json:"id"`
	Key                string     `json:"idempotency_key,omitempty"`
	URL                string     `json:"url"`
	Profile            string     `json:"profile"`
	InputSHA256        string     `json:"input_sha256"`
	Status             string     `json:"status"`
	Reason             string     `json:"reason,omitempty"`
	StartedAt          time.Time  `json:"started_at"`
	DurationMS         int64      `json:"duration_ms"`
	EvidenceExpiresAt  time.Time  `json:"evidence_expires_at,omitzero"`
	Checks             []Check    `json:"checks"`
	Evidence           []Evidence `json:"evidence"`
	Browser            string     `json:"browser,omitempty"`
	Requests           int        `json:"requests"`
	ResponseBytes      int64      `json:"response_bytes"`
	ProviderCostMicros int64      `json:"provider_cost_usd_micros"`
}

type Check struct {
	Viewport string `json:"viewport"`
	Name     string `json:"name"`
	Status   string `json:"status"`
	Detail   string `json:"detail"`
}

type Evidence struct {
	Viewport  string `json:"viewport"`
	Path      string `json:"path"`
	SHA256    string `json:"sha256"`
	Bytes     int    `json:"bytes"`
	MediaType string `json:"media_type"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
}

type Viewport struct {
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

func (in Input) Viewports() []Viewport {
	views := []Viewport{{"desktop", 1440, 900}}
	if in.Profile == "standard" {
		views = append(views, Viewport{"mobile", 390, 844})
	}
	return views
}

func (in Input) RequiredChecks() []string {
	checks := []string{"page", "console", "network", "accessibility", "layout"}
	if in.ExpectText != "" {
		checks = append(checks, "expect_text")
	}
	if in.Interaction != nil {
		checks = append(checks, "interaction")
	}
	return checks
}

func Digest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (in Input) Fingerprint() string {
	// Input only contains JSON strings and their optional nested pair.
	body, _ := json.Marshal(in)
	return Digest(body)
}

func (in Input) Fixture() bool {
	return in.URL == "fixture://healthy" || in.URL == "fixture://broken"
}

func validText(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= MaxTextLength && strings.TrimSpace(s) == s &&
		strings.IndexFunc(s, unicode.IsControl) < 0
}

var (
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,159}$`)
	dnsName    = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
)

func ValidKey(key string) bool { return keyPattern.MatchString(key) }

func (in Input) Validate() error {
	if in.Profile != "quick" && in.Profile != "standard" {
		return errors.New("profile must be quick or standard")
	}
	if in.ExpectText != "" && !validText(in.ExpectText) {
		return errors.New("expect_text must be up to 120 printable characters")
	}
	if it := in.Interaction; it != nil && (!validText(it.Click) || !validText(it.ExpectText)) {
		return errors.New("interaction requires click and expect_text of 1 to 120 printable characters")
	}
	if in.Fixture() {
		return nil
	}
	target, err := url.Parse(in.URL)
	if err != nil || len(in.URL) > MaxURLLength || !strings.HasPrefix(in.URL, "https://") ||
		strings.ContainsAny(in.URL, "?#\\") || strings.ContainsAny(target.Path, "\r\n\\\x00") ||
		target.User != nil || len(target.Host) > 253 || !dnsName.MatchString(target.Host) {
		return errors.New("use an approved HTTPS URL without IP, credentials, port, query or fragment")
	}
	for _, suffix := range []string{".local", ".localhost", ".internal", ".lan", ".home", ".arpa", ".onion"} {
		if strings.HasSuffix(target.Host, suffix) {
			return errors.New("local addresses are refused")
		}
	}
	return nil
}
