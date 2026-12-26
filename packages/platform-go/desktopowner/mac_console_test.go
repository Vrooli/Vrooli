package desktopowner

import "testing"

func TestMacConsoleIssue(t *testing.T) {
	for _, tc := range []struct {
		owner, effective int
		want             MacSessionIssue
	}{
		{-1, 501, MacConsoleUnverified},
		{0, 0, MacConsoleUnverified},
		{501, 0, MacConsoleUnverified},
		{0, 501, MacConsoleInactive},
		{502, 501, MacConsoleMismatch},
		{501, 501, ""},
	} {
		got := macConsoleIssue(tc.owner, tc.effective)
		if got != tc.want || (got == "") != (got.Recovery() == "") {
			t.Errorf("console %d, process %d: %q", tc.owner, tc.effective, got)
		}
	}
}
