package windowsevidence

import (
	"encoding/json"
	"strings"
	"testing"
)

func ownedPack() Pack {
	pack := validPack()
	rec := &pack.Recordings[0]
	rec.CaptureMode = OwnedWindowCaptureMode
	rec.MarkerTimeBasis = OwnedWindowMarkerTimeBasis
	rec.ClipCount = 1
	rec.Continuous = true
	return pack
}

func TestDecodePackAcceptsOwnedWindowMetadata(t *testing.T) {
	for name, mutate := range map[string]func(*Recording){
		"single clip": func(rec *Recording) {},
		"multi clip labelled": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{
				AtMs: 800, GapMs: 400, Reason: "target_switched",
				FromSHA256: digest(30), ToSHA256: digest(31),
			}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			pack := ownedPack()
			mutate(&pack.Recordings[0])
			raw, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodePack(raw); err != nil {
				t.Fatalf("valid owned-window pack rejected: %v", err)
			}
		})
	}
}

func TestDecodePackRejectsInvalidOwnedWindowMetadata(t *testing.T) {
	for name, mutate := range map[string]func(*Recording){
		"missing clip count": func(rec *Recording) { rec.ClipCount = 0 },
		"legacy non-continuous": func(rec *Recording) {
			rec.CaptureMode = ""
			rec.ClipCount = 0
			rec.MarkerTimeBasis = MarkerTimeBasis
			rec.Continuous = false
		},
		"owned wrong marker basis": func(rec *Recording) { rec.MarkerTimeBasis = MarkerTimeBasis },
		"owned legacy metadata leak": func(rec *Recording) {
			rec.CaptureMode = ""
			rec.ClipCount = 1
			rec.MarkerTimeBasis = MarkerTimeBasis
		},
		"single clip discontinuity": func(rec *Recording) {
			rec.ClipCount = 1
			rec.Continuous = true
			rec.Discontinuities = []Discontinuity{{AtMs: 500, Reason: "target_switched"}}
		},
		"multi clip claims continuous": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = true
		},
		"multi clip without discontinuity": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
		},
		"bad reason": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{AtMs: 500, Reason: "secret/path"}}
		},
		"out of range": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{AtMs: rec.DurationMs, Reason: "target_switched"}}
		},
		"bad digest": func(rec *Recording) {
			rec.ClipCount = 2
			rec.Continuous = false
			rec.Discontinuities = []Discontinuity{{AtMs: 500, Reason: "target_switched", FromSHA256: "C:\\Users\\owner\\setup.exe"}}
		},
		"unsupported capture mode": func(rec *Recording) { rec.CaptureMode = "display" },
		"too many clips":           func(rec *Recording) { rec.ClipCount = 33 },
	} {
		t.Run(name, func(t *testing.T) {
			pack := ownedPack()
			mutate(&pack.Recordings[0])
			raw, err := json.Marshal(pack)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := DecodePack(raw); err == nil {
				t.Fatal("invalid owned-window pack was accepted")
			}
		})
	}
}

func TestOwnedWindowMetadataKeepsStrictJSON(t *testing.T) {
	pack := ownedPack()
	pack.Recordings[0].ClipCount = 2
	pack.Recordings[0].Continuous = false
	pack.Recordings[0].Discontinuities = []Discontinuity{{AtMs: 500, GapMs: 10, Reason: "target_switched"}}
	raw, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	duplicate := strings.Replace(string(raw), `"capture_mode":`, `"capture_mode":"owned_window_only","capture_mode":`, 1)
	if _, err := DecodePack([]byte(duplicate)); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate owned-window field error = %v", err)
	}
}
