package phone

import (
	"testing"
	"time"
)

// TestResolveSinceDefaultsToTheDocumentedWindow pins the regression that made
// the documented `vrooli-mail phone wait-code --account <id> --timeout 60`
// invocation fail: the manifest advertises `since` as optional with a
// "default last 15 minutes", but the handler demanded a timestamp.
func TestResolveSinceDefaultsToTheDocumentedWindow(t *testing.T) {
	now := time.Date(2026, time.December, 31, 15, 30, 0, 0, time.UTC)

	got, err := resolveSince("", now)
	if err != nil {
		t.Fatalf("absent since: unexpected error %v", err)
	}
	if want := now.Add(-15 * time.Minute).Unix(); got != want {
		t.Fatalf("absent since = %d, want %d", got, want)
	}

	got, err = resolveSince("   ", now)
	if err != nil || got != now.Add(-15*time.Minute).Unix() {
		t.Fatalf("blank since = %d (err %v), want the default window", got, err)
	}

	got, err = resolveSince("0", now)
	if err != nil || got != 0 {
		t.Fatalf("explicit zero = %d (err %v), want 0", got, err)
	}

	got, err = resolveSince("1798747000", now)
	if err != nil || got != 1798747000 {
		t.Fatalf("explicit value = %d (err %v), want 1798747000", got, err)
	}

	for _, bad := range []string{"-1", "yesterday", "1.5"} {
		if _, err := resolveSince(bad, now); err == nil {
			t.Fatalf("since=%q: expected an error", bad)
		}
	}
}
