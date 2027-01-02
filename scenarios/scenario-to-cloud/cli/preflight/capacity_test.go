package preflight

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"scenario-to-cloud/cli/internal/transport"
)

func TestCapacityReadsOneExactTarget(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/preflight/capacity" || r.URL.RawQuery != "instance_id=42&offer_id=website-verification" || r.ContentLength != 0 {
			t.Error("capacity command attempted a different operation")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch calls.Add(1) {
		case 1:
			_ = json.NewEncoder(w).Encode(reviewFixture(time.Now().UTC()))
		case 2:
			fmt.Fprint(w, `{"state":"draining","workload":{"offer_id":"website-verification","scenario":"device-control"},"next_action":"Stop admitting checks."}`)
		case 3:
			fmt.Fprint(w, `{"state":"eligible_for_deployment_review","workload":{"offer_id":"other"},"next_action":"Review"}`)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer server.Close()
	client := NewClient(transport.ForBaseURL(server.URL))
	if err := Run(client, []string{"capacity", "website-verification", "42"}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := Run(client, []string{"capacity", "--json", "website-verification", "42"}); err == nil {
			t.Fatal("blocked or unbound review succeeded")
		}
	}
	for _, args := range [][]string{nil, {"website-verification"}, {"website-verification", "42", "43"}, {"website-verification", "42/delete"}, {"website-verification", "42", "--confirm"}} {
		if err := runCapacity(client, args); err == nil {
			t.Fatalf("invalid selection accepted %q", args)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("%d requests", calls.Load())
	}
}

func reviewFixture(now time.Time) CapacityReview {
	end := now.Add(30 * time.Minute)
	cutoff := end.Add(-2 * time.Minute).Format(time.RFC3339Nano)
	return CapacityReview{
		State: "eligible_for_deployment_review", NextAction: "Review the worker.", TargetSHA256: strings.Repeat("a", 64),
		ReviewedAt: now.Format(time.RFC3339Nano), BindingSHA256: strings.Repeat("b", 64),
		Workload:    &sharedv1.Workload{Scenario: "device-control", OfferId: "website-verification", BrowserSlots: 1, DrainSeconds: 120, LeaseSeconds: 3600},
		LeaseEndsAt: end.Format(time.RFC3339Nano), AdmitBefore: cutoff,
		WorkerEnvironment: map[string]string{"DEVICE_CONTROL_VERIFICATION_SLOTS": "1", "DEVICE_CONTROL_VERIFICATION_DRAIN_AT": cutoff},
	}
}

func TestCapacityRefusesPartialStaleOrMisboundReview(t *testing.T) {
	now := time.Now().UTC()
	for name, change := range map[string]func(*CapacityReview){
		"wrong scenario":             func(r *CapacityReview) { r.Workload.Scenario = "different" },
		"missing target":             func(r *CapacityReview) { r.TargetSHA256 = "" },
		"missing enrollment":         func(r *CapacityReview) { r.BindingSHA256 = "" },
		"missing observation":        func(r *CapacityReview) { r.ReviewedAt = "" },
		"stale enrollment":           func(r *CapacityReview) { r.ReviewedAt = now.Add(-2 * time.Minute).Format(time.RFC3339Nano) },
		"future enrollment":          func(r *CapacityReview) { r.ReviewedAt = now.Add(time.Second).Format(time.RFC3339Nano) },
		"invalid target":             func(r *CapacityReview) { r.TargetSHA256 = strings.Repeat("0", 64) },
		"extra slots":                func(r *CapacityReview) { r.Workload.BrowserSlots = 2 },
		"extra settings":             func(r *CapacityReview) { r.WorkerEnvironment["EXTRA"] = "unsafe" },
		"late drain":                 func(r *CapacityReview) { r.WorkerEnvironment["DEVICE_CONTROL_VERIFICATION_DRAIN_AT"] = r.LeaseEndsAt },
		"missing time":               func(r *CapacityReview) { r.AdmitBefore = "" },
		"expired":                    func(r *CapacityReview) { *r = reviewFixture(now.Add(-time.Hour)) },
		"lease exceeds policy":       func(r *CapacityReview) { *r = reviewFixture(now.Add(31 * time.Minute)) },
		"settings leaked on refusal": func(r *CapacityReview) { r.State = "unavailable" },
	} {
		t.Run(name, func(t *testing.T) {
			r := reviewFixture(now)
			change(&r)
			if r.consistent("website-verification", now) {
				t.Fatal("unsafe review accepted")
			}
		})
	}
}
