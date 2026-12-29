package desktopcomponent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOnlyAPackageThatStartedMayBeOffered(t *testing.T) {
	entry := Entry{SHA256: strings.Repeat("a", 64)}
	for _, test := range []struct {
		name  string
		check *StartCheck
		want  string
	}{
		{"started", &StartCheck{SHA256: entry.SHA256, Started: true}, ""},
		{"did not start", &StartCheck{SHA256: entry.SHA256, Reason: "it has no database driver"}, "it has no database driver"},
		{"another package", &StartCheck{SHA256: strings.Repeat("b", 64), Started: true}, "another package"},
		{"never tried", nil, "nobody has seen"},
	} {
		t.Run(test.name, func(t *testing.T) {
			stage := t.TempDir()
			if test.check != nil {
				raw, err := json.Marshal(test.check)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(stage, StartCheckFile), raw, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err := RequireStarted(stage, entry)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Errorf("err = %v, want %q", err, test.want)
			}
		})
	}
}
