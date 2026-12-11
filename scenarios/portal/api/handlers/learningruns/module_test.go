package learningruns

import (
	"encoding/json"
	"testing"
)

func TestParseVersionAcceptsNumericAndCanonicalDecimalString(t *testing.T) {
	for _, raw := range []string{`3`, `"3"`} {
		got, err := parseVersion(json.RawMessage(raw))
		if err != nil || got != 3 {
			t.Fatalf("parseVersion(%s)=(%d,%v)", raw, got, err)
		}
	}
}

func TestParseVersionRejectsNonCanonicalOrNonInteger(t *testing.T) {
	for _, raw := range []string{`0`, `-1`, `1.0`, `"01"`, `"+1"`, `" 1"`, `"1.0"`, `null`} {
		if got, err := parseVersion(json.RawMessage(raw)); err == nil {
			t.Errorf("parseVersion(%s) accepted %d", raw, got)
		}
	}
}
