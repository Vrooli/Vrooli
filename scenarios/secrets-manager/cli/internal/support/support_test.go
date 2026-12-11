package support

import (
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

func TestParseOutputFlags(t *testing.T) {
	for _, tc := range []struct {
		name string
		args []string
		json bool
		err  string
	}{
		{"default", nil, false, ""},
		{"switch", []string{"--json"}, true, ""},
		{"format alias", []string{"--format", " JSON "}, true, ""},
		{"alias with disabled switch", []string{"--format=json", "--json=false"}, true, ""},
		{"empty format", []string{"--format="}, false, ""},
		{"unsupported format", []string{"--format=yaml"}, false, "unsupported output format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fs := NewFlagSet("fixture")
			jsonOutput := cliutil.JSONFlag(fs)
			err := ParseFlags(fs, append([]string{"resource"}, tc.args...))
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("parse error = %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil || *jsonOutput != tc.json || !slices.Equal(fs.Args(), []string{"resource"}) {
				t.Fatalf("parse yielded json=%t, args=%v, err=%v", *jsonOutput, fs.Args(), err)
			}
		})
	}
}
