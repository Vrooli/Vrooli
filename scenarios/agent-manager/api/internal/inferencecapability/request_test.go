package inferencecapability

import (
	"strings"
	"testing"
)

func validRequest() Request {
	return Request{
		Source: SourceOwnKey, ProviderAccountRef: "provider-account:openrouter-main",
		Roles:          []string{"browser.navigate", "device.plan"},
		PrivacyClasses: []PrivacyClass{PrivacyPublic, PrivacyConfidential},
		ConsentRef:     "privacy-consent:grant_1", MaxSpendMicros: 250_000,
	}
}

func TestRequestRequiresCompleteSourceBoundPolicy(t *testing.T) {
	if err := validRequest().Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	for _, tc := range []struct {
		name string
		edit func(*Request)
		want string
	}{
		{"local is not a remote grant", func(r *Request) { r.Source = "local" }, "unsupported non-local inference source"},
		{"own key needs account reference", func(r *Request) { r.ProviderAccountRef = "" }, "provider-account reference"},
		{"own key account reference is a Hub connection ID", func(r *Request) { r.ProviderAccountRef = "provider-account:bad/id" }, "Hub connection ID"},
		{"credits derive account from run", func(r *Request) { r.Source = SourceVrooliCredits }, "derive its account from verified run authority"},
		{"credits may not pin a provider account", func(r *Request) { r.Source = SourceVrooliCredits; r.ProviderAccountRef = "billing:acct" }, "derive its account from verified run authority"},
		{"consent required", func(r *Request) { r.ConsentRef = "" }, "privacy-consent reference"},
		{"consent uses a Gateway-resolvable reference", func(r *Request) { r.ConsentRef = "consent:computer-use" }, "privacy-consent reference"},
		{"consent reference rejects whitespace", func(r *Request) { r.ConsentRef = "privacy-consent:grant 1" }, "privacy-consent reference"},
		{"spend ceiling required", func(r *Request) { r.MaxSpendMicros = 0 }, "positive maximum spend"},
		{"exact roles required", func(r *Request) { r.Roles = []string{"browser.*"} }, "invalid exact Gateway role"},
		{"duplicate roles refused", func(r *Request) { r.Roles = []string{"browser.navigate", "browser.navigate"} }, "duplicate Gateway role"},
		{"privacy scope required", func(r *Request) { r.PrivacyClasses = nil }, "explicit allowlist of privacy classes"},
		{"unknown privacy class refused", func(r *Request) { r.PrivacyClasses = []PrivacyClass{"top-secret"} }, "unsupported inference privacy class"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			request := validRequest()
			tc.edit(&request)
			if err := request.Validate(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Validate() error = %v, want substring %q", err, tc.want)
			}
		})
	}
}

func TestRequestNarrowingAndClone(t *testing.T) {
	parent := validRequest()
	if !Within(nil, nil) || !Within(&parent, nil) {
		t.Fatal("an absent child request may retain or narrow authority")
	}
	if Within(nil, &parent) {
		t.Fatal("a child cannot introduce non-local inference authority")
	}
	child := Request{
		Source: parent.Source, ProviderAccountRef: parent.ProviderAccountRef,
		Roles: []string{"browser.navigate"}, PrivacyClasses: []PrivacyClass{PrivacyPublic},
		ConsentRef: parent.ConsentRef, MaxSpendMicros: 100_000,
	}
	if !Within(&parent, &child) {
		t.Fatal("a narrower role, privacy, and spend request should fit its parent")
	}
	child.Roles = append(child.Roles, "device.act")
	if Within(&parent, &child) {
		t.Fatal("a child must not add an unapproved Gateway role")
	}
	child.Roles = []string{"browser.navigate"}
	child.MaxSpendMicros = parent.MaxSpendMicros + 1
	if Within(&parent, &child) {
		t.Fatal("a child must not increase the spend ceiling")
	}
	clone := parent.Clone()
	clone.Roles[0] = "mutated.role"
	clone.PrivacyClasses[0] = PrivacySecret
	if parent.Roles[0] == clone.Roles[0] || parent.PrivacyClasses[0] == clone.PrivacyClasses[0] {
		t.Fatal("clone shares mutable policy slices")
	}
}

func TestRequestCanonicalizeSortsAllowListsWithoutMutatingInput(t *testing.T) {
	request := validRequest()
	request.Roles = []string{"device.plan", "browser.navigate"}
	request.PrivacyClasses = []PrivacyClass{PrivacyPublic, PrivacyConfidential}
	canonical := request.Canonicalize()
	if canonical.Roles[0] != "browser.navigate" || canonical.Roles[1] != "device.plan" ||
		canonical.PrivacyClasses[0] != PrivacyConfidential || canonical.PrivacyClasses[1] != PrivacyPublic {
		t.Fatalf("allow lists are not canonical: %+v", canonical)
	}
	if request.Roles[0] != "device.plan" || request.PrivacyClasses[0] != PrivacyPublic {
		t.Fatal("canonicalization mutated the caller's request")
	}
}
