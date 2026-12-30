package library

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
)

func TestPlanningFailureLogKeepsOnlyDiagnosticCode(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code string
	}{
		{
			name: "refused",
			err: &appinstall.DetailError{
				Sentence: "The app files could not be checked.",
				Detail:   errors.New(`open C:\Users\alice\private.key`),
			},
			code: "app_failure_refused",
		},
		{
			name: "unknown",
			err:  errors.New(`open C:\Users\alice\private.key: access denied`),
			code: "app_failure_unknown",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var log bytes.Buffer
			before := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
			t.Cleanup(func() { slog.SetDefault(before) })

			w := newWorld(t)
			w.offer("nooch", "Vrooli", "", appinstall.UpdateNone, 40)
			p := planner(w)
			p.Packages = failingPackages{err: tc.err}
			_, _ = p.Plan(t.Context(), desktopWish("nooch"))

			out := log.String()
			if !strings.Contains(out, "code="+tc.code) {
				t.Fatalf("log = %q, want code %q", out, tc.code)
			}
			for _, secret := range []string{"alice", "private.key", "nooch", "C:\\Users"} {
				if strings.Contains(out, secret) {
					t.Fatalf("log leaked %q: %q", secret, out)
				}
			}
		})
	}
}
