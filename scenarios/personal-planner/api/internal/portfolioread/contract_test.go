package portfolioread

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDecodeRequiresFreshCompleteVersionedTypedProjection(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	good := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r7","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","targetDate":"2026-12-10","forecast":{"low":"2026-12-11","high":"2026-12-14","basis":"current estimate"},"uncertainty":"range"}]}`
	if _, err := Decode([]byte(good), now); err != nil {
		t.Fatalf("valid projection rejected: %v", err)
	}
	for name, input := range map[string]string{
		"partial":                strings.Replace(good, `"complete"`, `"partial"`, 1),
		"stale":                  strings.Replace(good, `2026-12-08T11:00:00Z`, `2026-12-07T11:00:00Z`, 1),
		"unknown version":        strings.Replace(good, `"version":1`, `"version":2`, 1),
		"untyped identity":       strings.Replace(good, `step:O10:M3`, `O10:M3`, 1),
		"bad date":               strings.Replace(good, `2026-12-10`, `2026-02-30`, 1),
		"future observation":     strings.Replace(good, `2026-12-07T11:00:00Z`, `2026-12-09T11:00:00Z`, 1),
		"excessive freshness":    strings.Replace(good, `2026-12-08T11:00:00Z`, `2026-12-20T11:00:00Z`, 1),
		"trailing data":          good + `{}`,
		"duplicate envelope key": strings.Replace(good, `"version":1`, `"version":1,"version":1`, 1),
		"duplicate item key":     strings.Replace(good, `"status":"active"`, `"status":"active","status":"done"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode([]byte(input), now); err == nil {
				t.Fatal("invalid projection accepted")
			}
		})
	}
	duplicate := strings.Replace(good, `"items":[{`, `"items":[{`, 1)
	duplicate = strings.TrimSuffix(duplicate, `}]}`) + `},{"ref":"step:O10:M3","revision":"m3","title":"Duplicate"}]}`
	if _, err := Decode([]byte(duplicate), now); err == nil {
		t.Fatal("duplicate identity accepted")
	}
}

func TestDecodeAllowsAdditiveFieldsAndWithdrawalWithoutTitle(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	input := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r8","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","producerNote":"additive compatible field","items":[{"ref":"step:O10:M3","revision":"m3","change":"withdrawn"}]}`
	p, err := Decode([]byte(input), now)
	if err != nil {
		t.Fatalf("compatible additive field or withdrawal rejected: %v", err)
	}
	if len(p.Items) != 1 || p.Items[0].Change != "withdrawn" {
		t.Fatalf("withdrawal lost: %#v", p.Items)
	}
}

func TestReconcilePreservesAcceptedWorkAndProducesReviewDeltas(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r7","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","targetDate":"2026-12-10","uncertainty":"unknown"}]}`
	snapshot, changes, err := Reconcile(Snapshot{}, []byte(first), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "added" {
		t.Fatalf("initial projection: changes=%+v err=%v", changes, err)
	}
	snapshot.Items[0].Accepted = true
	renewed := strings.Replace(first, `11:00:00Z`, `11:30:00Z`, 1)
	renewed = strings.Replace(renewed, `2026-12-08T11:00:00Z`, `2026-12-08T11:30:00Z`, 1)
	refreshed, changes, err := Reconcile(snapshot, []byte(renewed), now)
	if err != nil || refreshed.Revision != snapshot.Revision || !refreshed.ObservedAt.After(snapshot.ObservedAt) || len(changes) != 1 || changes[0].ScheduleImpact != "none" {
		t.Fatalf("unchanged source content did not refresh cleanly: snapshot=%+v changes=%+v err=%v", refreshed, changes, err)
	}
	// A repeat is idempotent and does not lose the local decision.
	repeated, changes, err := Reconcile(snapshot, []byte(first), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "unchanged" || !repeated.Items[0].Accepted {
		t.Fatalf("repeat changed accepted work: snapshot=%+v changes=%+v err=%v", repeated, changes, err)
	}
	changed := strings.Replace(first, `"revision":"r7"`, `"revision":"r8"`, 1)
	changed = strings.Replace(changed, `11:00:00Z`, `11:30:00Z`, 1)
	changed = strings.Replace(changed, `"revision":"m2"`, `"revision":"m3"`, 1)
	changed = strings.Replace(changed, `2026-12-10`, `2026-12-12`, 1)
	updated, changes, err := Reconcile(snapshot, []byte(changed), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "changed" || !changes[0].Accepted || changes[0].ScheduleImpact != "review_required" {
		t.Fatalf("changed accepted item did not become a review proposal: changes=%+v err=%v", changes, err)
	}
	if updated.Items[0].Item.TargetDate != "2026-12-12" || !updated.Items[0].Accepted {
		t.Fatalf("accepted state not preserved: %+v", updated.Items[0])
	}
	compatible := strings.Replace(first, `"revision":"r7"`, `"revision":"r8"`, 1)
	compatible = strings.Replace(compatible, `11:00:00Z`, `11:30:00Z`, 1)
	compatible = strings.Replace(compatible, `"revision":"m2"`, `"revision":"m3"`, 1)
	_, changes, err = Reconcile(snapshot, []byte(compatible), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "none" {
		t.Fatalf("compatible source revision created a scheduling conflict: changes=%+v err=%v", changes, err)
	}
	if _, _, err := Reconcile(updated, []byte(first), now); !errors.Is(err, ErrOutOfOrder) {
		t.Fatalf("out-of-order projection error=%v; want ErrOutOfOrder", err)
	}
	reused := strings.Replace(first, `2026-12-10`, `2026-12-11`, 1)
	if _, _, err := Reconcile(snapshot, []byte(reused), now); !errors.Is(err, ErrRevisionReuse) {
		t.Fatalf("revision reuse error=%v", err)
	}
}

func TestReconcilePreservesCivilDatesAcrossDSTBoundary(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"dst-r1","observedAt":"2026-12-08T11:00:00Z","freshUntil":"2026-12-09T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m1","title":"Spring launch","status":"active","targetDate":"2027-03-14","forecast":{"low":"2027-03-14","high":"2027-03-15","basis":"current estimate"},"uncertainty":"range"}]}`
	snapshot, _, err := Reconcile(Snapshot{}, []byte(first), now)
	if err != nil {
		t.Fatalf("initial DST-boundary projection: %v", err)
	}
	snapshot.Items[0].Accepted = true

	slipped := strings.Replace(first, `"revision":"dst-r1"`, `"revision":"dst-r2"`, 1)
	slipped = strings.Replace(slipped, `2026-12-08T11:00:00Z`, `2026-12-08T11:30:00Z`, 1)
	slipped = strings.Replace(slipped, `2026-12-09T11:00:00Z`, `2026-12-09T11:30:00Z`, 1)
	slipped = strings.Replace(slipped, `"revision":"m1"`, `"revision":"m2"`, 1)
	slipped = strings.Replace(slipped, `"targetDate":"2027-03-14"`, `"targetDate":"2027-03-15"`, 1)
	slipped = strings.Replace(slipped, `"low":"2027-03-14","high":"2027-03-15"`, `"low":"2027-03-15","high":"2027-03-16"`, 1)
	updated, changes, err := Reconcile(snapshot, []byte(slipped), now)
	if err != nil {
		t.Fatalf("slipped DST-boundary projection: %v", err)
	}
	if len(changes) != 1 || changes[0].Kind != "changed" || changes[0].ScheduleImpact != "review_required" ||
		changes[0].Before == nil || changes[0].Before.TargetDate != "2027-03-14" ||
		changes[0].After == nil || changes[0].After.TargetDate != "2027-03-15" ||
		updated.Items[0].Item.TargetDate != "2027-03-15" || !updated.Items[0].Accepted ||
		updated.Items[0].AcceptedItem == nil || updated.Items[0].AcceptedItem.TargetDate != "2027-03-14" {
		t.Fatalf("civil-date slip shifted or erased its accepted baseline: snapshot=%+v changes=%+v", updated, changes)
	}
}

func TestReconcileDistinguishesOmissionFromWithdrawal(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r7","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","uncertainty":"unknown"}]}`
	snapshot, _, err := Reconcile(Snapshot{}, []byte(first), now)
	if err != nil {
		t.Fatal(err)
	}
	snapshot.Items[0].Accepted = true
	empty := strings.Replace(first, `"revision":"r7"`, `"revision":"r8"`, 1)
	empty = strings.Replace(empty, `11:00:00Z`, `11:30:00Z`, 1)
	empty = strings.Replace(empty, `"items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","uncertainty":"unknown"}]`, `"items":[]`, 1)
	kept, changes, err := Reconcile(snapshot, []byte(empty), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "omitted" || !changes[0].Accepted || len(kept.Items) != 1 || !kept.Items[0].Accepted {
		t.Fatalf("omission erased accepted item: snapshot=%+v changes=%+v err=%v", kept, changes, err)
	}
	restored := strings.Replace(empty, `"items":[]`, `"items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","uncertainty":"unknown"}]`, 1)
	restored = strings.Replace(restored, `"revision":"r8"`, `"revision":"r9"`, 1)
	restored = strings.Replace(restored, `11:30:00Z`, `12:00:00Z`, 1)
	kept, changes, err = Reconcile(kept, []byte(restored), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "restored" || !changes[0].Accepted || changes[0].ScheduleImpact != "none" {
		t.Fatalf("restored item was not surfaced: changes=%+v err=%v", changes, err)
	}
	withdrawn := strings.Replace(empty, `"items":[]`, `"items":[{"ref":"step:O10:M3","revision":"m3","change":"withdrawn"}]`, 1)
	withdrawn = strings.Replace(withdrawn, `"revision":"r8"`, `"revision":"r10"`, 1)
	withdrawn = strings.Replace(withdrawn, `11:30:00Z`, `12:30:00Z`, 1)
	_, changes, err = Reconcile(kept, []byte(withdrawn), now.Add(time.Hour))
	if err != nil || len(changes) != 1 || changes[0].Kind != "withdrawn" || !changes[0].Accepted || changes[0].ScheduleImpact != "review_required" {
		t.Fatalf("withdrawal was not surfaced for review: changes=%+v err=%v", changes, err)
	}
}

func TestReconcileTreatsEmptyAndOmittedDependenciesAsEquivalent(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	first := `{"contract":"portfolio.schedule-projection","producer":"portfolio","version":1,"dateSemantics":"date-only","revision":"r7","observedAt":"2026-12-07T11:00:00Z","freshUntil":"2026-12-08T11:00:00Z","completeness":"complete","items":[{"ref":"step:O10:M3","revision":"m2","title":"Milestone","status":"active","uncertainty":"unknown"}]}`
	snapshot, _, err := Reconcile(Snapshot{}, []byte(first), now)
	if err != nil {
		t.Fatal(err)
	}
	repeat := strings.Replace(first, `11:00:00Z`, `11:30:00Z`, 1)
	repeat = strings.Replace(repeat, `2026-12-08T11:00:00Z`, `2026-12-08T11:30:00Z`, 1)
	repeat = strings.Replace(repeat, `"status":"active"`, `"status":"active","dependsOn":[]`, 1)
	refreshed, changes, err := Reconcile(snapshot, []byte(repeat), now)
	if err != nil || len(changes) != 1 || changes[0].Kind != "unchanged" || refreshed.Revision != snapshot.Revision {
		t.Fatalf("empty dependency representation changed contract meaning: changes=%+v err=%v", changes, err)
	}
}
