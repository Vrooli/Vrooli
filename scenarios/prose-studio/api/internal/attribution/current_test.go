package attribution

import (
	"strings"
	"testing"
)

func TestRevisionRechecksCurrentSourceAndDraft(t *testing.T) {
	const correct = "The checkout service recovered 12% of interrupted orders [1]."
	const wrong = "The checkout service recovered 72% of interrupted orders [1]."
	const notes = "[1] The checkout service recovered 12% of interrupted orders. The billing service recovered 72% of pending charges. https://example.org"
	for _, tt := range []struct {
		text, source string
		want         string
	}{
		{correct, notes, ""}, {wrong, notes, "figures"}, {correct, strings.Replace(notes, "12%", "17%", 1), "figures"},
		{correct, "[2] Incorrect numbering", "consecutively"},
		{correct, "[1] https://example.org/12", "figures"},
		{correct, "[1] first\n[1] second", "consecutively"},
		{correct, "Private memo", ""},
		{"a[7] = v", "", ""},
		{strings.Replace(correct, "[1]", "[4]", 1), notes, "outside"},
	} {
		got := Current(tt.text, tt.source)
		if tt.want == "" && len(got) == 0 {
			continue
		}
		if tt.want == "" || len(got) != 1 || !strings.Contains(got[0].Reason, tt.want) {
			t.Errorf("%q %q: %+v", tt.text, tt.source, got)
		}
	}
}

func TestStudyInferenceNeedsMoreThanWording(t *testing.T) {
	for _, tt := range []struct {
		text string
		ok   bool
	}{
		{"If there is no significant difference between the two methods, it suggests that the diversity of perspectives in current training data may provide enough consensus to meet accuracy requirements", false},
		{"The difference was not statistically significant and therefore both methods are equivalent", false},
		{"No significant difference between the two methods was observed", true},
		{"A nonsignificant difference alone cannot establish equivalence", true},
	} {
		got := GroundDraft(tt.text, []string{tt.text})
		if checks := Current(tt.text, ""); (len(checks) == 0) != tt.ok {
			t.Fatalf("current inference: %+v", checks)
		}
		if len(got) != 1 || got[0].Supported != tt.ok {
			t.Errorf("%s: %+v", tt.text, got)
		}
	}
}

func TestCheckPositionsInRepeatedText(t *testing.T) {
	const statement = "The report covered 72% of claims [1]"
	got := Current("📦.  "+statement+".\n"+statement+".", "[1] The report covered 12% of claims.")
	if len(got) != 2 || got[0].Offset != 5 || got[1].Offset != 7+len(statement) {
		t.Fatal(got)
	}
}
