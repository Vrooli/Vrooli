package memberflow

import (
	"strings"
	"testing"
)

func TestDR1SharedTopicPrefixValidationPreservesAllCallers(t *testing.T) {
	valid := "memory/notes/*"
	for _, tc := range []struct {
		name  string
		build func(string) Topics
	}{
		{"intake", func(prefix string) Topics { return Topics{Intake: []IntakeEntry{{Prefix: prefix}}} }},
		{"required_read", func(prefix string) Topics { return Topics{RequiredRead: []RequiredReadEntry{{Prefix: prefix}}} }},
		{"evidence_consumed", func(prefix string) Topics { return Topics{EvidenceConsumed: []EvidenceConsumedEntry{{Prefix: prefix}}} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if errs := tc.build(valid).ValidateAll(); len(errs) != 0 {
				t.Fatalf("valid prefix %q rejected: %v", valid, errs)
			}
			for _, prefix := range []string{"", "bad*prefix"} {
				errs := tc.build(prefix).ValidateAll()
				if len(errs) != 1 {
					t.Fatalf("prefix %q produced %d errors, want one: %v", prefix, len(errs), errs)
				}
				if prefix == "" && !strings.Contains(errs[0].Error(), "prefix is required") {
					t.Fatalf("empty prefix returned wrong error: %v", errs[0])
				}
				if prefix != "" && !strings.Contains(errs[0].Error(), "is malformed") {
					t.Fatalf("malformed prefix returned wrong error: %v", errs[0])
				}
			}
		})
	}
}

func TestDR1SeededFaultRejectsMalformedTopicPrefix(t *testing.T) {
	errs := (Topics{Intake: []IntakeEntry{{Prefix: "bad*prefix"}}}).ValidateAll()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "is malformed") {
		t.Fatalf("malformed prefix must be rejected by the shared validator: %v", errs)
	}
}
