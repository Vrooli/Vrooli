package channel

import (
	"bytes"

	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
)

// The first native Mac companion returned this same failure for every
// unavailable session. The paired agent can check console ownership, but
// only the GUI process can verify Quartz and grant readiness. Retire this
// adapter once the original 0.1.0 companion is no longer supported.
func refineMacReadiness(ready *desktopv1.DesktopReadiness, console func() desktopowner.MacSessionIssue) bool {
	if ready.GetState() != desktopv1.ReadinessState_READINESS_STATE_NO_SESSION ||
		ready.GetCompanionVersion() != "0.1.0" || ready.GetReasonCode() != "no_aqua_session" ||
		ready.GetRecovery() != "log_in_to_the_approved_gui_user" {
		return false
	}
	issue := console()
	if issue == "" {
		issue = desktopowner.MacSessionUnverified
	}
	ready.ReasonCode, ready.Recovery = string(issue), issue.Recovery()
	return true
}

// Keep the web viewer's GetReadiness and Bridge's inspection in agreement.
// Preserve any newer response, unknown fields, and the caller's byte bound.
func refineMacReadinessJSON(body []byte, limit int, console func() desktopowner.MacSessionIssue) []byte {
	var ready desktopv1.DesktopReadiness
	if !bytes.Contains(body, []byte("no_aqua_session")) || protojson.Unmarshal(body, &ready) != nil || !refineMacReadiness(&ready, console) {
		return body
	}
	out, err := protojson.Marshal(&ready)
	if err != nil || len(out) > limit {
		return body
	}
	return out
}
