package models

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestReviewedOperatorTiming(t *testing.T) {
	digest := strings.Repeat("a", 64)
	s := submission{JobID: "job-1", PlanSHA256: digest, Estimate: "15m", Reclaim: true, Confirmation: "I reviewed the plan and authorize training"}
	before := checksum(encode(s))
	if slices.Contains(s.deferredArgs(nil), "--start-now") {
		t.Fatal("background submission requested immediate slot")
	}
	s.StartNow = true
	if checksum(encode(s)) == before || !slices.Contains(s.deferredArgs(nil), "--start-now") || !slices.Contains(s.deferredArgs(nil), "--defer") {
		t.Fatal("immediate start must be reviewed and queued")
	}
	s.After = "1h"
	w := httptest.NewRecorder()
	dry := func(context.Context, ...string) ([]byte, error) {
		return []byte(`{"job_id":"job-1","plan_sha256":"` + digest + `"}`), nil
	}
	if s.reviewed(w, t.Context(), dry, nil) || w.Code != 422 {
		t.Fatalf("conflicting timing: %d %s", w.Code, w.Body.String())
	}
}

func TestQueueReasonIsForThisJobOnly(t *testing.T) {
	const raw = `{"waiting":[{"id":"model-forge:job-11","reason":"other job"},{"id":"model-forge:job-1","hold":"busyAhead","start":"quiet","reason":"Forecast exceeds budget","command":["private"]}],"running":[{"id":"model-forge:job-2","start":"now"}],"finished":[{"id":"model-forge:job-3","reason":"private"}]}`
	for _, tc := range []struct{ id, state, timing, reason string }{
		{"job-1", "queued", "quiet", "Forecast exceeds budget"},
		{"job-2", "starting", "now", ""},
		{"job-3", "finished", "", ""},
		{"job-4", "unknown", "", ""},
	} {
		q := readQueue([]byte(raw), tc.id)
		if q.State != tc.state || q.Start != tc.timing || q.Reason != tc.reason {
			t.Fatal(q)
		}
	}
	result := object{}
	readQueue([]byte(raw), "job-1").apply(result)
	if result["state"] != "queued" || result["queueHold"] != "busyAhead" || result["queueStart"] != "quiet" || result["reason"] != "Forecast exceeds budget" {
		t.Fatal(result)
	}
}
