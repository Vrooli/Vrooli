package verification

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func workerEnv(deadline time.Time) environment.MapReader {
	return environment.MapReader{
		contract.WorkerSlotsEnv:   "1",
		contract.WorkerDrainAtEnv: deadline.UTC().Format(time.RFC3339Nano),
	}
}

func TestWorkerLeaseBoundaries(t *testing.T) { // [REQ:DVC-P0-030]
	start := time.Date(2027, 1, 1, 0, 0, 0, 12, time.UTC)
	last := start.Add(58 * time.Minute)
	pinned := map[string]any{"verification_require_lease": true, "verification_local_slots": 2.0}
	local := map[string]any{"verification_require_lease": false, "verification_local_slots": 1.0}
	none := environment.MapReader{}
	if policyFor(none, nil, start).slots(start) != 2 || policyFor(none, local, start).slots(start) != 1 ||
		policyFor(none, pinned, start).slots(start) != 0 || policyFor(workerEnv(last), map[string]any{}, start).slots(start) != 0 {
		t.Fatal("unexpected local or pinned deployment policy")
	}
	p := policyFor(workerEnv(last), pinned, start)
	if p.slots(last.Add(-1)) != 1 || p.slots(last) != 0 || p.slots(last.Add(1)) != 0 {
		t.Fatal("the exact 120-second drain boundary must close admission")
	}
	for _, env := range []environment.MapReader{
		{contract.WorkerSlotsEnv: "1"},
		{contract.WorkerDrainAtEnv: last.Format(time.RFC3339Nano)},
		{contract.WorkerSlotsEnv: "", contract.WorkerDrainAtEnv: ""},
		{contract.WorkerSlotsEnv: "2", contract.WorkerDrainAtEnv: last.Format(time.RFC3339Nano)},
		{contract.WorkerSlotsEnv: "1", contract.WorkerDrainAtEnv: "2027-01-01T00:20:00+00:00"},
		{contract.WorkerSlotsEnv: "1", contract.WorkerDrainAtEnv: "2027-01-01T0:20:00Z"},
		{contract.WorkerSlotsEnv: "1", contract.WorkerDrainAtEnv: "2027-01-01T00:20:00.0000000001Z"},
		workerEnv(start.Add(-time.Minute)), workerEnv(start), workerEnv(last.Add(1)),
	} {
		if policyFor(env, local, start).slots(start) != 0 {
			t.Fatal("invalid lease fell back to local capacity")
		}
	}
}

func TestWorkerLeaseDrainAndSharedAdmission(t *testing.T) {
	s, db := fixtureService(t)
	other, _ := fixtureService(t)
	s.policy = policyFor(workerEnv(time.Now().Add(time.Minute)), nil, time.Now())
	s.origins = []string{"https://example.com"}
	s.provisioned = func() bool { return true }
	s.connect = func(context.Context, contract.Input) (*broker, error) {
		t.Fatal("drained probe contacted the website")
		return nil, nil
	}
	// Model a separate workspace pool in the same process. Admission is
	// physically shared even when neither pool can see the other's rows.
	secondary := s
	secondary.pool = other.pool
	secondary.execute = func(context.Context, contract.Input, *contract.Report, source) map[string][]byte {
		t.Fatal("second workspace acquired the occupied worker")
		return nil
	}
	second := router(secondary)
	body := []byte(`{"url":"fixture://healthy","profile":"quick"}`)
	var first http.Handler
	launches := 0
	s.execute = func(_ context.Context, _ contract.Input, r *contract.Report, _ source) map[string][]byte {
		launches++
		assertCapacity(t, second, "busy", 1, 0)
		if call(second, "POST", contract.Path, "another", body).Code != 429 ||
			call(first, "POST", contract.Path, "accepted", body).Code != 202 {
			t.Fatal("occupied worker failed to throttle or recover the in-flight claim")
		}
		// Advance the deadline as the accepted job finishes. No timer race.
		s.policy.cutoff = time.Now()
		r.Status = contract.Passed
		return map[string][]byte{"desktop": []byte("fixture image")}
	}
	first = router(s)
	assertCapacity(t, first, "ready", 1, 1)
	result := call(first, "POST", contract.Path, "accepted", body)
	assertCapacity(t, first, "unavailable", 0, 0)
	assertCapacity(t, second, "unavailable", 0, 0)
	site := []byte(`{"url":"https://example.com/release","profile":"quick"}`)
	binding, _ := contract.SiteBinding(contract.Digest([]byte("buyer")), contract.Input{URL: "https://example.com/release", Profile: "quick"})
	probe := boundCall(first, "POST", contract.PreflightPath, "", site, binding)
	var preflight contract.Preflight
	if probe.Code != 200 || json.Unmarshal(probe.Body.Bytes(), &preflight) != nil ||
		preflight.Status != contract.Unavailable || preflight.Reason != "worker_unavailable" {
		t.Fatalf("drained preflight %d %s", probe.Code, probe.Body)
	}
	if boundCall(first, "POST", contract.Path, "hosted", site, binding).Code != 503 ||
		call(first, "POST", contract.Path, "fresh", body).Code != 503 {
		t.Fatal("drained worker admitted new work")
	}
	replay := call(first, "POST", contract.Path, "accepted", body)
	image := call(first, "GET", result.Header().Get("Location")+"/evidence/desktop", "", nil)
	var count int
	if result.Code != 200 || replay.Code != 200 || replay.Body.String() != result.Body.String() ||
		image.Code != 200 || image.Body.String() != "fixture image" || launches != 1 ||
		db.QueryRow("SELECT count(*) FROM device_verifications").Scan(&count) != nil || count != 1 {
		t.Fatal("drain lost an accepted receipt or created an extra job")
	}
}
