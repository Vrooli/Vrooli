// Package inferencecapability defines the non-local inference authority request
// that Agent Manager may freeze into a run. A Request is policy intent only;
// it is not a grant and cannot authorize a Gateway call by itself.
package inferencecapability

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

type Source string

const (
	SourceOwnKey        Source = "own-key"
	SourceVrooliCredits Source = "vrooli-credits"
)

type PrivacyClass string

const (
	PrivacyPublic       PrivacyClass = "public"
	PrivacyInternal     PrivacyClass = "internal"
	PrivacyConfidential PrivacyClass = "confidential"
	PrivacySecret       PrivacyClass = "secret"
)

var rolePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
var providerAccountIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var privacyConsentReferencePattern = regexp.MustCompile(`^privacy-consent:[A-Za-z0-9_-]{1,128}$`)

// Request is the operator's requested non-local inference policy. Local
// inference is the default and needs no Request. ConsentRef is an opaque
// source-specific consent reference; ProviderAccountRef is an opaque owner reference, never a credential or proof
// that the referenced authority remains active. For own-key Gateway routes it
// names a connection ID using the `provider-account:<id>` form. AI Gateway
// resolves that ID against the verified run owner through Integration Hub;
// callers never choose a Credential Authority identity directly.
type Request struct {
	Source             Source         `json:"source"`
	ProviderAccountRef string         `json:"providerAccountRef,omitempty"`
	Roles              []string       `json:"roles"`
	PrivacyClasses     []PrivacyClass `json:"privacyClasses"`
	ConsentRef         string         `json:"consentRef"`
	MaxSpendMicros     int64          `json:"maxSpendMicros"`
}

func (r Request) Clone() Request {
	clone := r
	clone.Roles = append([]string(nil), r.Roles...)
	clone.PrivacyClasses = append([]PrivacyClass(nil), r.PrivacyClasses...)
	return clone
}

func (r Request) Validate() error {
	switch r.Source {
	case SourceOwnKey:
		const prefix = "provider-account:"
		if !strings.HasPrefix(r.ProviderAccountRef, prefix) || !providerAccountIDPattern.MatchString(strings.TrimPrefix(r.ProviderAccountRef, prefix)) {
			return errors.New("own-key inference requires a provider-account reference to a Hub connection ID")
		}
	case SourceVrooliCredits:
		if strings.TrimSpace(r.ProviderAccountRef) != "" {
			return errors.New("vrooli-credits inference must derive its account from verified run authority")
		}
	default:
		return fmt.Errorf("unsupported non-local inference source %q", r.Source)
	}
	if !privacyConsentReferencePattern.MatchString(r.ConsentRef) {
		return errors.New("inference requires a privacy-consent reference that Gateway can resolve")
	}
	if r.MaxSpendMicros <= 0 {
		return errors.New("inference requires a positive maximum spend in micros")
	}
	if len(r.Roles) == 0 || len(r.Roles) > 64 {
		return errors.New("inference requires between 1 and 64 exact Gateway roles")
	}
	roles := make(map[string]struct{}, len(r.Roles))
	for _, role := range r.Roles {
		if role != strings.TrimSpace(role) || !rolePattern.MatchString(role) {
			return fmt.Errorf("invalid exact Gateway role %q", role)
		}
		if _, duplicate := roles[role]; duplicate {
			return fmt.Errorf("duplicate Gateway role %q", role)
		}
		roles[role] = struct{}{}
	}
	if len(r.PrivacyClasses) == 0 || len(r.PrivacyClasses) > 4 {
		return errors.New("inference requires an explicit allowlist of privacy classes")
	}
	classes := make(map[PrivacyClass]struct{}, len(r.PrivacyClasses))
	for _, class := range r.PrivacyClasses {
		switch class {
		case PrivacyPublic, PrivacyInternal, PrivacyConfidential, PrivacySecret:
		default:
			return fmt.Errorf("unsupported inference privacy class %q", class)
		}
		if _, duplicate := classes[class]; duplicate {
			return fmt.Errorf("duplicate inference privacy class %q", class)
		}
		classes[class] = struct{}{}
	}
	return nil
}

// Within reports whether child requests a subset of the parent's authority.
// It compares exact source, account, consent, role, privacy, and spend bounds.
func Within(parent, child *Request) bool {
	if child == nil {
		return true
	}
	if parent == nil || parent.Validate() != nil || child.Validate() != nil {
		return false
	}
	if parent.Source != child.Source || parent.ProviderAccountRef != child.ProviderAccountRef ||
		parent.ConsentRef != child.ConsentRef || child.MaxSpendMicros > parent.MaxSpendMicros {
		return false
	}
	roles := make(map[string]struct{}, len(parent.Roles))
	for _, role := range parent.Roles {
		roles[role] = struct{}{}
	}
	for _, role := range child.Roles {
		if _, ok := roles[role]; !ok {
			return false
		}
	}
	classes := make(map[PrivacyClass]struct{}, len(parent.PrivacyClasses))
	for _, class := range parent.PrivacyClasses {
		classes[class] = struct{}{}
	}
	for _, class := range child.PrivacyClasses {
		if _, ok := classes[class]; !ok {
			return false
		}
	}
	return true
}

// Canonicalize sorts policy allowlists before they are digested or persisted.
func (r Request) Canonicalize() Request {
	clone := r.Clone()
	sort.Strings(clone.Roles)
	sort.Slice(clone.PrivacyClasses, func(i, j int) bool { return clone.PrivacyClasses[i] < clone.PrivacyClasses[j] })
	return clone
}
