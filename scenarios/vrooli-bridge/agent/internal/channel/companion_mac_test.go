package channel

import (
	"bytes"
	"testing"

	"github.com/vrooli/platform-go/desktopowner"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

func legacyMacReadiness() *desktopv1.DesktopReadiness {
	return &desktopv1.DesktopReadiness{
		State:            desktopv1.ReadinessState_READINESS_STATE_NO_SESSION,
		CompanionVersion: "0.1.0",
		ReasonCode:       "no_aqua_session",
		Recovery:         "log_in_to_the_approved_gui_user",
	}
}

func TestMacReadinessRefinesOnlyLegacyFailure(t *testing.T) {
	for observed, expected := range map[desktopowner.MacSessionIssue]string{
		desktopowner.MacConsoleInactive:   "mac_console_inactive",
		desktopowner.MacConsoleMismatch:   "mac_console_mismatch",
		desktopowner.MacConsoleUnverified: "mac_console_unverified",
		"":                                "mac_session_unverified",
	} {
		probe := func() desktopowner.MacSessionIssue { return observed }
		direct := legacyMacReadiness()
		body, err := protojson.Marshal(direct)
		if err != nil {
			t.Fatal(err)
		}
		if !refineMacReadiness(direct, probe) || direct.ReasonCode != expected || direct.Recovery == "" {
			t.Fatalf("inspection %v", direct)
		}
		var web desktopv1.DesktopReadiness
		if err := protojson.Unmarshal(refineMacReadinessJSON(body, 1024, probe), &web); err != nil || !proto.Equal(&web, direct) {
			t.Fatalf("viewer %v, inspection %v, error %v", &web, direct, err)
		}
		if web.GetState() != desktopv1.ReadinessState_READINESS_STATE_NO_SESSION || web.GetActiveUser() != "" ||
			web.GetCaptureAllowed() || web.GetInputAllowed() || web.GetHttpsFramesAllowed() {
			t.Fatalf("refinement changed authority: %v", &web)
		}
		if !bytes.Equal(refineMacReadinessJSON(body, 1, probe), body) {
			t.Fatal("expanded the requested byte bound")
		}
	}
}

func TestMacReadinessPreservesNewOrUnrelatedResponses(t *testing.T) {
	dontProbe := func() desktopowner.MacSessionIssue {
		t.Fatal("unexpected console check")
		return ""
	}
	for _, mutate := range []func(*desktopv1.DesktopReadiness){
		func(r *desktopv1.DesktopReadiness) { r.State = desktopv1.ReadinessState_READINESS_STATE_READY },
		func(r *desktopv1.DesktopReadiness) { r.ReasonCode = "screen_locked" },
		func(r *desktopv1.DesktopReadiness) { r.Recovery = "other_action" },
		func(r *desktopv1.DesktopReadiness) { r.CompanionVersion = "0.1.1" },
	} {
		r := legacyMacReadiness()
		mutate(r)
		body, err := protojson.Marshal(r)
		if err != nil || !bytes.Equal(refineMacReadinessJSON(body, 1024, dontProbe), body) {
			t.Fatalf("changed companion response %v, error %v", r, err)
		}
	}
	body := []byte(`{"unknown":"no_aqua_session"}`)
	if !bytes.Equal(refineMacReadinessJSON(body, 1024, dontProbe), body) {
		t.Fatal("discarded unknown fields")
	}
}
