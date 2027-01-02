package main

import (
	"testing"

	"compute-manager/internal/accounts"
	"compute-manager/internal/provider"
)

// The helpers decide only by data, never by a provider's name. A bare run takes
// the first catalogue row; an unknown id is refused.
func TestProviderRowComesFromTheCatalogue(t *testing.T) {
	first := accounts.Catalogue()[0].ID
	if row, ok := providerRow(""); !ok || row.ID != first {
		t.Fatalf("bare run: %+v %v", row.ID, ok)
	}
	if row, ok := providerRow(first); !ok || row.ID != first {
		t.Fatalf("named run: %+v %v", row.ID, ok)
	}
	if _, ok := providerRow("this-is-not-a-provider"); ok {
		t.Fatal("an unknown provider was accepted")
	}
}

func TestConfirmVarNamesTheProvider(t *testing.T) {
	if got := confirmVar("small-host"); got != "COMPUTE_MANAGER_LIVE_SMALL-HOST" {
		t.Fatalf("confirmVar = %q", got)
	}
}

func TestYesAndPresenceAreReadable(t *testing.T) {
	tr, fa := true, false
	for _, tc := range []struct {
		in   *bool
		want string
	}{{nil, "unknown"}, {&tr, "yes"}, {&fa, "no"}} {
		if got := yes(tc.in); got != tc.want {
			t.Errorf("yes(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got := presence(""); got != "(none)" {
		t.Errorf("presence empty = %q", got)
	}
	if got := presence("acct"); got != "(present)" {
		t.Errorf("presence set = %q", got)
	}
}

func TestDistinctRegionsCountsEachOnce(t *testing.T) {
	offers := []provider.Offer{{Region: "a"}, {Region: "a"}, {Region: "b"}, {Region: ""}}
	if got := distinctRegions(offers); got != 3 {
		t.Fatalf("distinctRegions = %d, want 3", got)
	}
}
