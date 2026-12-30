package bundle

import "testing"

func TestCleanupRefusesAmbiguousArgumentsBeforeDispatch(t *testing.T) {
	for _, args := range [][]string{{"--dry-run"}, {"--scenario"}, {"--scenario", " "}, {"--scenario", "--json"}, {"--keep"}, {"--keep", "0"}, {"--keep", "bad"}, {"--clean-vps"}} {
		if err := runCleanup(nil, args); err == nil {
			t.Errorf("cleanup accepted %v", args)
		}
	}
}
