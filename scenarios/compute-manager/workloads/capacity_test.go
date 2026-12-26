package workloads

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func TestCapacityApprovalAndRenewal(t *testing.T) {
	start := time.Date(2030, 2, 12, 15, 30, 0, 481920, time.UTC)
	end := start.Add(time.Hour)
	approved := ReviewedCapacity(strings.Repeat("a", 64), strings.Repeat("b", 64), start, end)
	body, err := json.Marshal(approved)
	var original CapacityReview
	if err != nil || json.Unmarshal(body, &original) != nil || !original.CanStart(start) || original.CanStart(original.AdmitBefore) {
		t.Fatal("approved interval lost its UTC boundary")
	}
	renew := func(at time.Time) CapacityReview {
		return ReviewedCapacity(approved.TargetSHA256, approved.BindingSHA256, at, end)
	}
	now := start.Add(5 * time.Minute)
	if !original.LiveUntil(original, now).IsZero() {
		t.Fatal("stale original accepted as current")
	}
	if expires := original.LiveUntil(renew(now), now); !expires.Equal(now.Add(CapacityFreshness)) {
		t.Fatalf("fresh review expiry %v", expires)
	}
	last := renew(original.AdmitBefore.Add(-time.Second))
	if original.LiveUntil(last, original.AdmitBefore).IsZero() || !original.LiveUntil(last, end).IsZero() {
		t.Fatal("drain cut off a valid job or extended beyond original lease")
	}
	for name, alter := range map[string]func(*CapacityReview){
		"renewal before approval": func(r *CapacityReview) { r.ReviewedAt = start.Add(-time.Second) },
		"future":                  func(r *CapacityReview) { r.ReviewedAt = now.Add(time.Nanosecond) },
		"stale":                   func(r *CapacityReview) { r.ReviewedAt = now.Add(-CapacityFreshness) },
		"another target":          func(r *CapacityReview) { r.TargetSHA256 = strings.Repeat("c", 64) },
		"missing binding":         func(r *CapacityReview) { r.BindingSHA256 = "" },
		"zero binding":            func(r *CapacityReview) { r.BindingSHA256 = strings.Repeat("0", 64) },
		"changed binding":         func(r *CapacityReview) { r.BindingSHA256 = strings.Repeat("d", 64) },
		"changed limit":           func(r *CapacityReview) { r.Workload.MemoryMib++ },
		"extra slot":              func(r *CapacityReview) { r.WorkerEnvironment[verification.WorkerSlotsEnv] = "2" },
		"conflicting policy":      func(r *CapacityReview) { r.WorkerEnvironment["EXTRA"] = "true" },
		"longer approved rental": func(r *CapacityReview) {
			*r = ReviewedCapacity(approved.TargetSHA256, approved.BindingSHA256, now, end.Add(time.Minute))
		},
		"revoked": func(r *CapacityReview) { r.State = "enrollment_required" },
	} {
		t.Run(name, func(t *testing.T) {
			r := renew(now)
			alter(&r)
			if !original.LiveUntil(r, now).IsZero() {
				t.Fatal("invalid confirmation renewed a running worker")
			}
		})
	}
	if !renew(now).LiveUntil(renew(now.Add(-time.Second)), now).IsZero() {
		t.Fatal("older confirmation reactivated an enrollment")
	}
}

func TestReviewPathAsksForWhatFits(t *testing.T) {
	w := Verification()
	if w.GetComputeManagerReviewPath() != "/get-more?cores=2&memory=3&hours=1" {
		t.Fatal(w.GetComputeManagerReviewPath())
	}
	if !Fits(w, 2, 3<<30, w.GetImage()) || Fits(w, 1, 3<<30, w.GetImage()) || Fits(w, 2, 3<<30-1, w.GetImage()) || Fits(w, 2, 3<<30, "") {
		t.Fatal("a computer that is too small counts, or one that fits does not")
	}
}
