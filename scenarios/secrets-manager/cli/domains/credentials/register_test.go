package credentials

import (
	"strings"
	"testing"
)

func TestReadProvisionValue(t *testing.T) {
	for _, raw := range []string{"", "key\nline\n", strings.Repeat("x", 65536), strings.Repeat("x", 65537)} {
		value, err := readProvisionValue(strings.NewReader(raw))
		if len(raw) == 0 || len(raw) > 65536 {
			if err == nil || value != "" {
				t.Fatal("expected rejection without partial credential")
			}
		} else if err != nil || raw != value {
			t.Fatal("expected exact credential bytes")
		}
	}
}
