package access

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/tunnel-manager/v1/access"
)

func TestAuditReportSaysWhatIsOpenAndWhatOnlyWouldBe(t *testing.T) {
	report := auditReport(&accessv1.AuditAccessResponse{
		OpenCount: 1, NotKnownCount: 1, WouldOpenCount: 1,
		Findings: []*accessv1.AddressFinding{
			{Hostname: "a.example.com", Published: true, InManifest: true, State: accessv1.SignInState_SIGN_IN_STATE_OPEN, Detail: "Why.",
				Setup: &accessv1.SetupSignal{Application: &accessv1.AccessApplication{Name: "demo", Policies: []string{"Lets past without signing in, unlogged: everyone."}}}},
			{Hostname: "b.example.com", Published: true, State: accessv1.SignInState_SIGN_IN_STATE_NOT_KNOWN},
			{Hostname: "c.example.com", InManifest: true, State: accessv1.SignInState_SIGN_IN_STATE_OPEN},
			{Hostname: "d.example.com", Published: true, InManifest: true, State: accessv1.SignInState_SIGN_IN_STATE_ASKS,
				PublicPath: &accessv1.OutsideCheck{Path: "/public/", State: accessv1.SignInState_SIGN_IN_STATE_ASKS}},
		},
	})
	text := strings.Join(append(report.Summary, report.Results...), "\n")
	require.Contains(t, text, "1 open to everyone, 0 open to some, 1 not known, 0 ask")
	require.Contains(t, text, "Switched off, and open if switched on: 1")
	require.Contains(t, text, "a.example.com — Open to everyone. Why.")
	require.Contains(t, text, "- Lets past without signing in, unlogged: everyone.")
	require.Contains(t, text, "Covered by no Access application")
	require.Contains(t, text, "b.example.com (on the tunnel without a route) — Not known")
	require.Contains(t, text, "c.example.com (switched off) — Would be open to everyone")
	require.Contains(t, text, "/public should be open and asks for the sign-in")
}
