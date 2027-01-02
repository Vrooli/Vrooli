package windowsevidence

import (
	"encoding/json"
	"strings"
	"testing"
)

func approvedOwnedPack() Pack {
	pack := validPack()
	for i := range pack.Recordings {
		rec := &pack.Recordings[i]
		rec.CaptureMode = OwnedWindowCaptureMode
		rec.MarkerTimeBasis = OwnedWindowMarkerTimeBasis
		rec.ClipCount = 1
		rec.Continuous = true
		rec.Discontinuities = nil
	}
	return pack
}

func ownedExpectation() OwnerCaptureExpectation {
	return OwnerCaptureExpectation{
		ApprovedTargetSHA256: []string{digest(2), digest(4)},
		InstallerSHA256:      digest(1),
		RollbackSHA256:       digest(5),
	}
}

func TestOwnerCaptureExpectationRequiresApprovedTargetsAndInstaller(t *testing.T) {
	pack := approvedOwnedPack()
	expectation := ownedExpectation()
	if err := expectation.ValidatePack(pack); err != nil {
		t.Fatalf("valid owner pack rejected: %v", err)
	}
	pack.Recordings[0].ClipCount = 2
	pack.Recordings[0].Continuous = false
	pack.Recordings[0].Discontinuities = []Discontinuity{{
		AtMs: 500, GapMs: 10, Reason: "target_switched", FromSHA256: digest(2), ToSHA256: digest(4),
	}}
	if err := expectation.ValidatePack(pack); err != nil {
		t.Fatalf("bound multi-clip owner pack rejected: %v", err)
	}
	for name, mutate := range map[string]func(*Pack){
		"generic desktop capture": func(p *Pack) {
			rec := &p.Recordings[0]
			rec.CaptureMode = ""
			rec.ClipCount = 0
			rec.MarkerTimeBasis = MarkerTimeBasis
			rec.Continuous = true
			rec.Discontinuities = nil
		},
		"unbound application digest": func(p *Pack) {
			rec := &p.Recordings[0]
			rec.Artifacts = []Artifact{
				{Role: "installer", State: "present", SHA256: digest(1), Bytes: 100},
				{Role: "application_executable", State: "present", SHA256: digest(88), Bytes: 100},
				{Role: "saved_work", State: "present", SHA256: digest(10), Bytes: 100},
			}
		},
		"unbound discontinuity digest": func(p *Pack) {
			rec := &p.Recordings[0]
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{
				AtMs: 500, GapMs: 10, Reason: "target_switched", FromSHA256: digest(2), ToSHA256: digest(99),
			}}
		},
		"installer mismatch": func(p *Pack) {
			rec := &p.Recordings[0]
			other := digest(90)
			rec.Release.ArtifactSHA256 = &other
			rec.Artifacts = []Artifact{
				{Role: "installer", State: "present", SHA256: other, Bytes: 100},
				{Role: "application_executable", State: "present", SHA256: digest(2), Bytes: 100},
				{Role: "saved_work", State: "present", SHA256: digest(10), Bytes: 100},
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			changed := approvedOwnedPack()
			mutate(&changed)
			err := expectation.ValidatePack(changed)
			if err == nil {
				t.Fatal("invalid owner capture evidence was accepted")
			}
			if name == "generic desktop capture" && !strings.Contains(err.Error(), "capture_mode") {
				t.Fatalf("generic capture error = %v", err)
			}
			if strings.Contains(name, "unbound") && !strings.Contains(err.Error(), "absent from approved") {
				t.Fatalf("%s error = %v", name, err)
			}
		})
	}
}

func TestOwnerHostKindRequiresOwnedWindowProofOffline(t *testing.T) {
	pack := approvedOwnedPack()
	pack.HostKind = HostKindOwnerLaptop
	raw, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := DecodePack(raw); err != nil {
		t.Fatalf("valid owner host pack rejected: %v", err)
	}
	generic := approvedOwnedPack()
	generic.HostKind = HostKindOwnerLaptop
	generic.Recordings[0].CaptureMode = ""
	generic.Recordings[0].ClipCount = 0
	generic.Recordings[0].MarkerTimeBasis = MarkerTimeBasis
	raw, _ = json.Marshal(generic)
	if _, err := DecodePack(raw); err == nil || !strings.Contains(err.Error(), "capture_mode") {
		t.Fatalf("owner host generic desktop error = %v", err)
	}
	unbound := approvedOwnedPack()
	unbound.HostKind = HostKindOwnerLaptop
	unbound.Subject, unbound.CaseSHA256 = "", ""
	raw, _ = json.Marshal(unbound)
	if _, err := DecodePack(raw); err == nil || !strings.Contains(err.Error(), "subject") {
		t.Fatalf("unbound owner host pack error = %v", err)
	}
	unknown := approvedOwnedPack()
	unknown.HostKind = "imaginary_vm"
	raw, _ = json.Marshal(unknown)
	if _, err := DecodePack(raw); err == nil || !strings.Contains(err.Error(), "host_kind") {
		t.Fatalf("unknown host kind error = %v", err)
	}
}

func TestOwnedWindowClipMetadataMustBindEveryClip(t *testing.T) {
	for name, mutate := range map[string]func(*Recording){
		"partial extra clip": func(rec *Recording) {
			rec.ClipCount = 3
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{
				AtMs: 500, GapMs: 10, Reason: "target_switched", FromSHA256: digest(2), ToSHA256: digest(4),
			}}
		},
		"extraneous discontinuity": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{
				{AtMs: 500, GapMs: 10, Reason: "target_switched", FromSHA256: digest(2), ToSHA256: digest(4)},
				{AtMs: 900, GapMs: 10, Reason: "target_switched", FromSHA256: digest(4), ToSHA256: digest(2)},
			}
		},
		"switch to same digest": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{
				AtMs: 500, GapMs: 10, Reason: "target_switched", FromSHA256: digest(2), ToSHA256: digest(2),
			}}
		},
		"restart changes digest": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{
				AtMs: 500, GapMs: 10, Reason: "capture_restarted", FromSHA256: digest(2), ToSHA256: digest(4),
			}}
		},
		"missing captured digest": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{
				AtMs: 500, GapMs: 10, Reason: "target_switched", FromSHA256: digest(2),
			}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			pack := approvedOwnedPack()
			mutate(&pack.Recordings[0])
			raw, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodePack(raw); err == nil {
				t.Fatal("unbound owned-window clip metadata was accepted")
			}
		})
	}
}
