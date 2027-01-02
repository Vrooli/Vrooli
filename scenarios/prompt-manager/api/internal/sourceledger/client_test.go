package sourceledger

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestTeamScopeFacetsUsesSemanticVocabularyAndFitsBothBudgets(t *testing.T) {
	facets := TeamScopeFacets("team:director-swarm")
	if len(facets) != 6 {
		t.Fatalf("got %d facets, want 6", len(facets))
	}

	validRetention := map[string]bool{
		"retain": true, "compact": true, "expire-on-resolution": true, "pinned-or-review": true,
	}
	var residency int32
	bySuffix := make(map[string]bool, len(facets))
	for _, facet := range facets {
		if !validRetention[facet.GetRetentionPolicy()] {
			t.Errorf("facet %q has invalid retention policy %q", facet.GetId(), facet.GetRetentionPolicy())
		}
		if facet.GetGuidance() == "" {
			t.Errorf("facet %q has empty guidance", facet.GetId())
		}
		residency += facet.GetResidentBudget()
		bySuffix[facet.GetId()] = true
	}
	if residency != 28 {
		t.Errorf("residency sum = %d, want 28", residency)
	}
	if residency > int32(96/2) {
		t.Errorf("residency sum %d exceeds line capacity %d", residency, 96/2)
	}
	if residency > int32(12000/200) {
		t.Errorf("residency sum %d exceeds character capacity %d", residency, 12000/200)
	}
	for _, suffix := range []string{"standing-lesson", "decision", "episode", "handoff", "thread", "rehearsal"} {
		if !bySuffix["prompt-manager-director-swarm-"+suffix] {
			t.Errorf("missing facet suffix %q", suffix)
		}
	}

	for _, facet := range facets {
		switch facet.GetId() {
		case "prompt-manager-director-swarm-standing-lesson", "prompt-manager-director-swarm-decision":
			if facet.GetCompactionEligible() {
				t.Errorf("facet %q must not be compaction eligible", facet.GetId())
			}
		case "prompt-manager-director-swarm-rehearsal":
			if facet.GetResidentBudget() != 0 {
				t.Errorf("rehearsal resident budget = %d, want 0", facet.GetResidentBudget())
			}
		}
	}
}

func TestValidRetentionPolicyKeepsSecondVocabularyEnsureIdempotent(t *testing.T) {
	for _, value := range []string{"retain", "compact", "expire-on-resolution", "pinned-or-review"} {
		if !validRetentionPolicy(value) {
			t.Errorf("valid retention policy %q rejected", value)
		}
	}
	for _, value := range []string{"", "expire_on_resolution", "pin_or_review"} {
		if validRetentionPolicy(value) {
			t.Errorf("invalid retention policy %q accepted", value)
		}
	}
}

func TestInstallationRoutingRequiresLocalAuthority(t *testing.T) {
	local := &Client{}
	client := &Client{installation: local}
	for _, tc := range []struct {
		name      string
		principal identity.Principal
		scheduled bool
		wantLocal bool
	}{
		{name: "anonymous"},
		{name: "unverified local claim", principal: identity.Principal{Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal}},
		{name: "network operator", principal: identity.Principal{Kind: identity.ActorHuman, Source: identity.SourceUIFailOpen, Verified: true}},
		{name: "verified desktop session", principal: identity.Principal{Kind: identity.ActorHuman, Source: identity.SourcePersonalLocal, Subject: "verified-desktop", Verified: true}, wantLocal: true},
		{name: "scheduled heartbeat", scheduled: true, wantLocal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := identity.WithPrincipal(context.Background(), tc.principal)
			if tc.scheduled {
				ctx = WithScheduledAccess(ctx)
			}
			if got := client.forCaller(ctx) == local; got != tc.wantLocal {
				t.Fatalf("private installation transport = %v, want %v", got, tc.wantLocal)
			}
		})
	}
}

func TestListPageFailureLogsRouteAndRedactedPageContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/vrooli.source_ledger.v1.journal.JournalService/ListEntries" {
			t.Errorf("request path = %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"code":"invalid_argument","message":"request rejected"}`))
	}))
	defer server.Close()

	var logs bytes.Buffer
	previousWriter := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previousWriter)

	const cursor = "private-cursor-value"
	client := NewAt(server.URL)
	_, err := client.ListPage(context.Background(), "team:scenario-qa", cursor, 500)
	if err == nil {
		t.Fatal("ListPage error = nil, want HTTP 400")
	}
	line := logs.String()
	for _, want := range []string{`transport="explicit"`, `endpoint="` + server.URL + `"`,
		`resolved_url="` + server.URL + `/vrooli.source_ledger.v1.journal.JournalService/ListEntries"`,
		`method="POST"`, `http_status=400`, `response_content_type="application/json"`,
		`remote_error="invalid_argument:request rejected"`,
		`scope="team:scenario-qa"`, `limit=500`, `cursor_present=true`,
		`connect_code="invalid_argument"`, `request rejected`} {
		if !strings.Contains(line, want) {
			t.Errorf("diagnostic log missing %q: %s", want, line)
		}
	}
	if strings.Contains(line, cursor) {
		t.Fatalf("diagnostic log exposed raw cursor: %s", line)
	}
}
