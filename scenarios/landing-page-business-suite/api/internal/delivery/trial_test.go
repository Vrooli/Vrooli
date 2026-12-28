package delivery

import (
	"fmt"
	"testing"
	"time"
)

func TestTrialStopsAndRepairsOnlyOriginalGroup(t *testing.T) {
	var trial trialRecord
	req := TrialRequest{Action: "start", Compatibility: "compatible"}
	if err := trial.change(req, "1.0.0", TrialOffer{ID: 10, Version: "1.1.0"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	visit := func(n int, event string, id int64) bool {
		t.Helper()
		o, err := trial.visit(TrialVisit{Token: fmt.Sprintf("%064x", n), Event: event, Version: "1.0.0", ArtifactID: id}, now)
		return err == nil && o != nil
	}
	for i := 1; i <= 10; i++ {
		if !visit(i, "offer", 0) || !visit(i, "offer", 0) || !visit(i, "applying", 10) {
			t.Fatalf("failed to admit %d", i)
		}
	}
	if visit(11, "offer", 0) || visit(11, "download", 10) || visit(11, "opened", 10) {
		t.Fatal("outsider entered trial")
	}
	if !visit(1, "failed", 10) || visit(2, "download", 10) || visit(2, "offer", 0) {
		t.Fatal("crash did not stop offers")
	}
	if s := trial.summary(1); s.State != "stopped" || s.Admitted != 10 || s.Failed != 1 {
		t.Fatal(s)
	}
	req.Action = "repair"
	req.ExpectedID = 10
	if trial.change(req, "1.0.0", TrialOffer{ID: 11, Version: "1.1.0"}) == nil {
		t.Fatal("unsafe replacement accepted")
	}
	if err := trial.change(req, "1.0.0", TrialOffer{ID: 11, Version: "1.1.1"}); err != nil {
		t.Fatal(err)
	}
	if visit(11, "offer", 0) || visit(1, "failed", 10) {
		t.Fatal("stale outcome or new member accepted")
	}
	for i := 1; i <= 10; i++ {
		if !visit(i, "offer", 0) || !visit(i, "applying", 11) || !visit(i, "opened", 11) || !visit(i, "opened", 11) {
			t.Fatal("repair failed", i)
		}
	}
	if s := trial.summary(1); s.Opened != 10 || s.State != "ready" || s.Failed != 0 {
		t.Fatal(s)
	}
}
func TestTrialMissingLaunchAndCompatibility(t *testing.T) {
	var trial trialRecord
	req := TrialRequest{Action: "start"}
	next := TrialOffer{ID: 1, Version: "1.10.0"}
	if trial.change(req, "1.9.0", next) == nil {
		t.Fatal("missing compatibility accepted")
	}
	req.Compatibility = "compatible"
	if err := trial.change(req, "1.9.0", next); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	v := TrialVisit{Token: fmt.Sprintf("%064x", 1), Event: "offer", Version: "1.9.0"}
	if offer, _ := trial.visit(v, now); offer == nil {
		t.Fatal("no offer")
	}
	v.Event = "applying"
	v.ArtifactID = 1
	if _, err := trial.visit(v, now); err != nil {
		t.Fatal(err)
	}
	trial.visit(v, now.Add(time.Minute))
	trial.expire(now.Add(launchDeadline))
	if trial.summary(1).State != "stopped" {
		t.Fatal("missing launch accepted")
	}
	req.Action = "repair"
	req.ExpectedID = 1
	if err := trial.change(req, "1.9.0", TrialOffer{ID: 2, Version: "1.10.1"}); err != nil {
		t.Fatal(err)
	}
	v.Token = fmt.Sprintf("%064x", 2)
	v.Event = "offer"
	if o, _ := trial.visit(v, now); o != nil {
		t.Fatal("repair expanded the cohort")
	}
}

func TestTrialKeepsFirstStopUntilRepair(t *testing.T) {
	for _, cause := range []string{"launch_timeout", "owner", "launch_failed"} {
		t.Run(cause, func(t *testing.T) {
			now := time.Now()
			r := trialRecord{Offer: TrialOffer{ID: 10, Version: "1.1.0"}, Members: map[string]trialMember{"expiry": {State: "applying", Deadline: now}}}
			stop := TrialRequest{Action: "stop", ExpectedID: 10}
			if cause == "owner" {
				if err := r.change(stop, "1.0.0", TrialOffer{}); err != nil {
					t.Fatal(err)
				}
			}
			if cause == "launch_failed" {
				r.stop(cause, "An installation failed to start.")
			}
			r.expire(now)
			if err := r.change(stop, "1.0.0", TrialOffer{}); err != nil {
				t.Fatal(err)
			}
			if s := r.summary(4); s.StopCause != cause || s.Failed != 1 || s.State != "stopped" {
				t.Fatal(s)
			}
			if err := r.change(TrialRequest{Action: "repair", ExpectedID: 10, Compatibility: "compatible"}, "1.0.0", TrialOffer{ID: 11, Version: "1.1.1"}); err != nil {
				t.Fatal(err)
			}
			if s := r.summary(4); s.StopCause != "" || s.Reason != "" || s.State != "testing" || s.Admitted != 1 {
				t.Fatal(s)
			}
		})
	}
}

func TestTrialCandidateMatchesMutation(t *testing.T) {
	for _, tc := range []struct {
		version, state string
		eligible       bool
	}{
		{"", "none", false}, {"1.2.1-beta", "none", false}, {"1.2.0", "none", false}, {"1.10.0", "none", true},
		{"1.10.0", "testing", false}, {"1.10.0", "ready", false}, {"1.3.0", "stopped", false}, {"1.3.1", "stopped", true},
	} {
		var trial trialRecord
		action := "start"
		if tc.state != "none" {
			trial.Offer = TrialOffer{ID: 1, Version: "1.3.0"}
			if tc.state == "ready" {
				trial.Repair = true
				trial.Members = map[string]trialMember{"member": {State: "opened"}}
			}
			if tc.state == "stopped" {
				trial.stop("owner", "Stopped.")
				action = "repair"
			}
		}
		reason, err := trial.checkVersion("1.2.0", tc.version)
		write := trial.change(TrialRequest{Action: action, ExpectedID: trial.Offer.ID, Compatibility: "compatible"}, "1.2.0", TrialOffer{ID: 2, Version: tc.version})
		if (err == nil) != tc.eligible || (reason == "") != tc.eligible || (write == nil) != tc.eligible {
			t.Errorf("%+v: %q, %v, write %v", tc, reason, err, write)
		}
	}
}

func TestStablePromotionRequiresTheSameGroupAndFile(t *testing.T) {
	trial := trialRecord{Offer: TrialOffer{ID: 42, Version: "1.2.0", SHA512: "tested"}, Members: map[string]trialMember{"one": {State: "offered"}}}
	if !trial.canPromote(43, "1.3.0", "other") || trial.canPromote(42, "1.2.0", "tested") {
		t.Fatal("wrong policy before an installation begins")
	}
	for _, state := range []string{"applying", "failed", "unknown", "opened"} {
		trial.Members["one"] = trialMember{State: state}
		if trial.canPromote(43, "1.3.0", "other") || trial.canPromote(42, "1.2.0", "tested") {
			t.Fatalf("bypassed incomplete first ten in %s", state)
		}
	}
	trial.Repair = true
	if !trial.canPromote(44, "1.2.0", "tested") {
		t.Fatal("identical restaging rejected")
	}
	if !trial.canPromote(42, "1.2.0", "tested") || trial.canPromote(43, "1.2.0", "other") || trial.canPromote(42, "1.2.1", "tested") || trial.canPromote(43, "1.3.0", "other") {
		t.Fatal("approval must bind to the exact repair")
	}
	trial.stop("owner", "paused")
	if trial.canPromote(42, "1.2.0", "tested") || trial.canPromote(43, "1.3.0", "other") {
		t.Fatal("owner stop bypassed")
	}
}
