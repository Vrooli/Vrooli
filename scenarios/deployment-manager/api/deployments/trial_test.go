package deployments

import (
	"encoding/json"
	ramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	"testing"
)

func TestTrialReceiptCannotClaimAFullRelease(t *testing.T) {
	q := TrialChange{Action: "start", Revision: 3, ArtifactID: 4, Version: "1.2"}
	good := Trial{Revision: 3, State: "testing", ArtifactID: 4, Version: "1.2", Limit: 10}
	for _, field := range []string{"", "revision", "artifact_id", "version", "state", "limit", "opened", "admitted"} {
		t.Run("mismatch_"+field, func(t *testing.T) {
			data, _ := json.Marshal(good)
			var obj map[string]any
			json.Unmarshal(data, &obj)
			if field != "" {
				obj[field] = 11
			}
			data, _ = json.Marshal(map[string]any{"data": obj})
			_, err := trialReceipt(data, q)
			if (err == nil) != (field == "") {
				t.Fatalf("receipt %s was classified incorrectly: %v", data, err)
			}
		})
	}
	good.State = "ready"
	data, _ := json.Marshal(good)
	if _, err := trialReceipt(data, TrialChange{}); err == nil {
		t.Fatal("zero opens reported as ready")
	}
}

func TestTrialRejectsImpossibleCounts(t *testing.T) {
	trial := Trial{Revision: 1, State: "stopped", ArtifactID: 1, Version: "1", Limit: 10, Admitted: 10, Opened: int(^uint(0) >> 1), Failed: 1}
	body, err := json.Marshal(trial)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = trialReceipt(body, TrialChange{}); err == nil {
		t.Fatal("overflowing opens counted as valid")
	}
}

func TestStopCauseRequiresAConsistentReceipt(t *testing.T) {
	s := Trial{State: "stopped", Revision: 1, ArtifactID: 2, Version: "1.1", StableVersion: "1.0", Admitted: 2, Limit: 10}
	for _, c := range []struct {
		cause  string
		failed int
		ok     bool
	}{
		{"", 0, true}, {"owner", 0, true}, {"launch_timeout", 0, false}, {"launch_failed", 1, true}, {"unknown", 1, false},
	} {
		s.StopCause, s.Failed = c.cause, c.failed
		b, _ := json.Marshal(s)
		if _, err := trialReceipt(b, TrialChange{}); (err == nil) != c.ok {
			t.Fatal(c, err)
		}
	}
}

func TestCandidateBoundToOwnerAndStoppedGroup(t *testing.T) {
	q := TrialChange{Version: "1.5.0"}
	trial := Trial{State: "stopped", Version: "1.4.0", StableVersion: "1.3.0", Revision: 8, ArtifactID: 21, Limit: 10, Candidate: &TrialCandidate{Version: q.Version, Eligible: true}}
	body, _ := json.Marshal(trial)
	if _, err := trialReceipt(body, q); err != nil || !trial.CanStart(q.Version, 8, 21) {
		t.Fatal(err)
	}
	if trial.CanStart(q.Version, 9, 21) || trial.CanStart(q.Version, 8, 22) || trial.CanStart("1.5.1", 8, 21) {
		t.Fatal("changed decision accepted")
	}
	if _, err := trialReceipt(body, TrialChange{Version: "1.5.1"}); err == nil {
		t.Fatal("unrelated candidate reported")
	}
	trial.State = "testing"
	body, _ = json.Marshal(trial)
	if _, err := trialReceipt(body, q); err == nil {
		t.Fatal("active trial replaced")
	}
	trial.Candidate = nil
	body, _ = json.Marshal(trial)
	if _, err := trialReceipt(body, q); err != nil || trial.CanStart(q.Version, 8, 21) {
		t.Fatal("missing comparison must preserve status only")
	}
}

func TestWiderAudienceRequiresCurrentTrialResult(t *testing.T) {
	q := ramp.ShopRequest{Audience: "everyone", Predecessor: 4, Version: "1.2.3"}
	result := Trial{State: "ready", Revision: 4, Version: q.Version, ArtifactID: 99, Admitted: 10, Opened: 10, Limit: 10}
	if !result.AllowsAudience(q) {
		t.Fatal("matching approval refused")
	}
	for _, change := range []func(*ramp.ShopRequest){
		func(r *ramp.ShopRequest) { r.Audience = "" },
		func(r *ramp.ShopRequest) { r.Predecessor = 0 },
		func(r *ramp.ShopRequest) { r.Predecessor++ },
		func(r *ramp.ShopRequest) { r.Version = "1.2.4" },
	} {
		stale := q
		change(&stale)
		if result.AllowsAudience(stale) {
			t.Fatal("accepted stale or implicit approval", stale)
		}
	}
	result.State = "testing"
	result.Opened--
	if result.AllowsAudience(q) {
		t.Fatal("unfinished trial accepted")
	}
	result.State = "stopped"
	result.Reason = "Stopped"
	if result.AllowsAudience(q) {
		t.Fatal("stopped trial accepted")
	}
}
