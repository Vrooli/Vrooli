package attribution

import (
	"reflect"
	"strings"
	"testing"
)

func TestCitationNumbersOrderAndGroups(t *testing.T) {
	text := "One [2, 3] two [2,3] three [1][2] and missing [7]."
	want := []int{2, 3, 2, 3, 1, 2, 7}
	if got := CitationNumbers(text); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestStripCitationsPreservesOtherText(t *testing.T) {
	for _, tt := range []struct{ in, want string }{
		{"Cost 12% [2, 3].", "Cost 12% ."},
		{"[1][2] claim", " claim"},
		{"Keep `[1]` and [2](https://example.org) and m[1,2].", "Keep `[1]` and [2](https://example.org) and m[1,2]."},
		{"[2, ] stays malformed text", " stays malformed text"},
	} {
		if got := StripCitations(tt.in); got != tt.want {
			t.Errorf("%q: got %q want %q", tt.in, got, tt.want)
		}
	}
}

func TestNonCitationsIgnored(t *testing.T) {
	const text = "The report covered 72% of claims [1](https://example.org) `[1]` and a[1] plus m[1, 2]."
	if got := CitationNumbers(text); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
	if got := Current(text, "[1] The report covered 12% of claims."); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestGroupedCitationsChecked(t *testing.T) {
	const notes = "[1] The checkout service recovered 12% of interrupted orders.\n[2] The billing service recovered 72% of pending charges."
	for _, tt := range []struct {
		name, text, source, want string
	}{
		{"out of range", "The checkout service recovered 12% of interrupted orders [2, 3].", notes, "outside"},
		{"second source checked", "The checkout service recovered 12% of interrupted orders [1, 2].", notes, "source [2]"},
		{"malformed trailing", "The checkout service recovered 12% of interrupted orders [1, ].", notes, "Malformed"},
		{"malformed mixed", "The checkout service recovered 12% of interrupted orders [1, x].", notes, "Malformed"},
		{"overflow", "The checkout service recovered 12% of interrupted orders [999999999999999999999999].", notes, "too large"},
		{"repeated", "The checkout service recovered 12% of interrupted orders [1, 1].", notes, "Repeated"},
	} {
		got := Current(tt.text, tt.source)
		if len(got) != 1 || !strings.Contains(got[0].Reason, tt.want) {
			t.Errorf("%s: %+v", tt.name, got)
		}
	}
}

func TestGroupedCitationsSupportedAndOffsets(t *testing.T) {
	const source = "[1] The checkout service recovered 12% of interrupted orders.\n[2] The checkout service recovered 12% of interrupted orders after retries."
	if got := Current("The checkout service recovered 12% of interrupted orders [1, 2].", source); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
	got := Current("📦.  The checkout service recovered 12% of interrupted orders [2, 3].", source)
	if len(got) != 1 || got[0].Offset != 5 {
		t.Fatalf("got %+v", got)
	}
	if findings := GroundDraft("The checkout service recovered 12% of interrupted orders [1, 2].", []string{
		"The checkout service recovered 12% of interrupted orders.",
		"The checkout service recovered 12% of interrupted orders after retries.",
	}); len(findings) != 1 || !findings[0].Supported || !reflect.DeepEqual(findings[0].Citations, []int{1, 2}) {
		t.Fatalf("got %+v", findings)
	}
}

func TestGroundDraftGroupedRequiresEachSource(t *testing.T) {
	findings := GroundDraft("The checkout service recovered 12% [1, 2].", []string{
		"The checkout service recovered 12% of interrupted orders.",
		"The billing service recovered 72% of pending charges.",
	})
	if len(findings) != 1 || findings[0].Supported || !strings.Contains(findings[0].Reason, "source [2]") {
		t.Fatalf("got %+v", findings)
	}
}

func TestGroupedCitationsNotQuantities(t *testing.T) {
	findings := GroundDraft("The checkout service recovered 12% of interrupted orders [1, 2].", []string{
		"The checkout service recovered 12% of interrupted orders.",
		"The checkout service recovered 12% of interrupted orders after retries.",
	})
	if len(findings) != 1 || !findings[0].Supported {
		t.Fatalf("got %+v", findings)
	}
}
