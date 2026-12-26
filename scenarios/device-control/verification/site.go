package verification

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"time"
)

const (
	PreflightPath     = Path + "/preflight"
	SiteBindingHeader = "X-Verification-Site-Binding"
	OwnerHeader       = "X-Verification-Owner"
	MaxSiteGrant      = 1024
	maxSiteLifetime   = 24 * time.Hour
)

type Preflight struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

func (p Preflight) Valid() bool {
	switch p.Status {
	case Ready:
		return p.Reason == "site_authorized"
	case Busy:
		return p.Reason == "capacity_busy" || p.Reason == "origin_busy"
	case Unavailable:
		return p.Reason == "worker_unavailable" || p.Reason == "website_unreachable"
	case "denied":
		return p.Reason == "target_not_approved" || p.Reason == "site_grant_required" || p.Reason == "request_blocked"
	default:
		return false
	}
}

// OwnerFor derives a verification-only partition from the private checkout
// binding. The buyer proof and its digest stay with checkout. Only a verified
// service principal may present the opaque partition to the worker.
func OwnerFor(buyerProofDigest string) (string, error) {
	if !sha256Hex.MatchString(buyerProofDigest) {
		return "", errors.New("invalid verification owner")
	}
	return Digest([]byte("website-verification-owner/v1\x00" + buyerProofDigest)), nil
}

// SiteBinding commits the public grant to exactly one buyer partition and
// input. A published grant cannot be used as a report retrieval credential.
func SiteBinding(buyerProofDigest string, input Input) (string, error) {
	owner, err := OwnerFor(buyerProofDigest)
	if err != nil {
		return "", errSiteGrant
	}
	return BindingForOwner(owner, input)
}

func ValidOwner(owner string) bool { return sha256Hex.MatchString(owner) }

func BindingForOwner(owner string, input Input) (string, error) {
	if !ValidOwner(owner) || input.Fixture() || input.Validate() != nil {
		return "", errSiteGrant
	}
	return Digest([]byte("website-verification/v1\x00" + owner + "\x00" + input.Fingerprint())), nil
}

type SiteGrant struct {
	Version     int       `json:"version"`
	Binding     string    `json:"binding"`
	InputSHA256 string    `json:"input_sha256"`
	ExpiresAt   time.Time `json:"expires_at"`
}

var errSiteGrant = errors.New("website requires a current grant for the exact buyer and check")

func SiteGrantFor(binding string, input Input, expiresAt time.Time) (SiteGrant, error) {
	g := SiteGrant{1, binding, input.Fingerprint(), expiresAt.UTC()}
	if !g.ValidFor(binding, input, time.Now()) {
		return SiteGrant{}, errSiteGrant
	}
	return g, nil
}

func (g SiteGrant) Path() string {
	if !sha256Hex.MatchString(g.Binding) {
		return ""
	}
	return "/.well-known/vrooli-website-verification/" + g.Binding + ".json"
}

// The site must authorize the entire execution window. Refuse permanent
// grants and dates too close to expiry for a complete bounded run.
func (g SiteGrant) ValidFor(binding string, input Input, at time.Time) bool {
	return g.Version == 1 && sha256Hex.MatchString(binding) && g.Binding == binding &&
		!input.Fixture() && input.Validate() == nil && g.InputSHA256 == input.Fingerprint() &&
		!at.IsZero() && g.ExpiresAt.After(at.Add(MaxExecution)) && !g.ExpiresAt.After(at.Add(maxSiteLifetime))
}

// ParseSiteGrant rejects aliases, duplicate fields and trailing JSON. The file
// comes from an untrusted site. Never reflect its bytes to the caller.
func ParseSiteGrant(raw []byte, binding string, input Input, now time.Time) (SiteGrant, error) {
	if len(raw) > MaxSiteGrant {
		return SiteGrant{}, errSiteGrant
	}
	var g SiteGrant
	d := json.NewDecoder(bytes.NewReader(raw))
	err := readObject(d, func(field string) error {
		switch field {
		case "version":
			return d.Decode(&g.Version)
		case "binding":
			return readText(d, &g.Binding)
		case "input_sha256":
			return readText(d, &g.InputSHA256)
		case "expires_at":
			return d.Decode(&g.ExpiresAt)
		default:
			return errSiteGrant
		}
	})
	if err != nil || d.Decode(new(any)) != io.EOF || !g.ValidFor(binding, input, now) {
		return SiteGrant{}, errSiteGrant
	}
	return g, nil
}
