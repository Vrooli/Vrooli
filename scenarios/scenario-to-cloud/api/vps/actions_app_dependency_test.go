package vps

import (
	"strings"
	"testing"
	"time"

	"scenario-to-cloud/apphealth"
)

func TestAppDependencyWarning(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want []string
	}{
		"names failing dependencies and the app's reason": {`{"status":"degraded","dependencies":{"sign_in_email":{"connected":false,"error":"smtp: 535"}}}`, []string{"sign_in_email", "smtp: 535"}},
		"silent when every dependency passes":             {`{"status":"healthy","dependencies":{"database":{"connected":true}}}`, nil},
		"says so when the body tells nothing":             {`{"service":"shop"}`, []string{"not observed"}},
	} {
		t.Run(name, func(t *testing.T) {
			got := appDependencyWarning(apphealth.Parse("https://example.com/health", []byte(tc.body), time.Now()))
			if (got == "") != (len(tc.want) == 0) {
				t.Fatalf("warning = %q", got)
			}
			for _, part := range tc.want {
				if !strings.Contains(got, part) {
					t.Errorf("warning = %q, want %q in it", got, part)
				}
			}
		})
	}
}
