package verification

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
)

func TestBuyerErasureAndExpiry(t *testing.T) { // [REQ:DVC-P0-030]
	ctx := t.Context()
	s, db := fixtureService(t)
	h := router(s)
	owner, _ := contract.OwnerFor(contract.Digest([]byte("buyer")))
	st := store{db, buyerPrefix + owner}
	var sequence int
	var name, database string
	if err := db.QueryRow("PRAGMA database_list").Scan(&sequence, &name, &database); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("PRAGMA secure_delete=ON"); err != nil {
		t.Fatal(err)
	}
	in := contract.Input{URL: "https://example.com/private-release", Profile: "quick"}
	key := "service-order:" + uuid.NewString() + ":job:" + uuid.NewString()
	revoke := func(key string, want int) {
		t.Helper()
		res := call(h, http.MethodDelete, contract.Path, key, nil)
		if res.Code != want || (want == 204 && res.Body.Len() != 0) {
			t.Fatalf("erasure returned %d, expected %d", res.Code, want)
		}
	}
	now := time.Now().UTC()
	r, _, err := st.claim(ctx, key, in, now, &contract.SiteGrant{Binding: "private-site-grant"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	revoke("not-an-order", 400)
	revoke(key, 409)
	r.Status, r.DurationMS = contract.Passed, 123
	if err := st.publish(ctx, r, map[string][]byte{"desktop": []byte("private-pixels")}); err != nil {
		t.Fatal(err)
	}
	visible := func(want bool) {
		t.Helper()
		data, err := os.ReadFile(database)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range []string{"private-release", "private-site-grant", "private-pixels"} {
			if bytes.Contains(data, []byte(marker)) != want {
				t.Fatalf("unexpected retained bytes for %s", marker)
			}
		}
	}
	visible(true)
	revoke(key, 204)
	revoke(key, 204)
	visible(false)
	if _, err := st.get(ctx, r.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("erased receipt exposed")
	}
	if page, err := st.list(ctx, ""); err != nil || len(page.Verifications) != 0 {
		t.Fatal("erased receipt in history")
	}
	var duration int
	if err := db.QueryRow("SELECT json_extract(report,'$.duration_ms') FROM device_verifications WHERE id=?", r.ID).Scan(&duration); err != nil || duration != 123 {
		t.Fatal("accounting fact missing")
	}
	next := "service-order:" + uuid.NewString() + ":job:" + uuid.NewString()
	revoke(next, 204)
	for _, k := range []string{key, next} {
		if _, fresh, err := st.claim(ctx, k, in, now, nil, 1); fresh || !errors.Is(err, errConflict) {
			t.Fatal("deleted or canceled job reopened")
		}
	}
	other := store{db, buyerPrefix + contract.Digest([]byte("another buyer"))}
	r, fresh, err := other.claim(ctx, key, in, now, nil, 1)
	if err != nil || !fresh {
		t.Fatal("blocked another buyer's order")
	}
	r.Status = contract.Passed
	if err := other.publish(ctx, r, nil); err != nil {
		t.Fatal(err)
	}
	if err := Prune(ctx, db, now.Add(handoffLifetime)); err != nil {
		t.Fatal(err)
	}
	if _, err := other.get(ctx, r.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("expired checkout receipt remained visible")
	}
}

func TestStaleClaimAndImageRetention(t *testing.T) {
	ctx := t.Context()
	_, db := fixtureService(t)
	st := store{db, "a"}
	now := time.Now().UTC().Truncate(time.Millisecond)
	in := contract.Input{URL: "fixture://healthy", Profile: "quick"}
	stale, fresh, err := st.claim(ctx, "lost", in, now, nil, maxConcurrentJobs)
	if err != nil || !fresh {
		t.Fatalf("claim: %v", err)
	}
	if err := Prune(ctx, db, now.Add(claimLifetime)); err != nil {
		t.Fatal(err)
	}
	replay, fresh, err := st.claim(ctx, "lost", in, now.Add(claimLifetime), nil, maxConcurrentJobs)
	if err != nil || fresh || replay.ID != stale.ID || replay.Status != contract.Unavailable || replay.Reason != "worker_interrupted" {
		t.Fatalf("lost execution replayed: %+v %v", replay, err)
	}
	stale.Status = contract.Passed
	if !errors.Is(st.publish(ctx, stale, nil), errLost) {
		t.Fatal("interrupted job was resurrected")
	}
	finished, _, err := st.claim(ctx, "finished", in, now, nil, maxConcurrentJobs)
	if err != nil {
		t.Fatal(err)
	}
	finished.Status = contract.Passed
	if err := st.publish(ctx, finished, map[string][]byte{"desktop": []byte("fixture bytes")}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.image(ctx, finished.ID, "desktop"); err != nil {
		t.Fatal(err)
	}
	if err := Prune(ctx, db, now.Add(evidenceLifetime)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.image(ctx, finished.ID, "desktop"); err == nil {
		t.Fatal("expired image still available")
	}
	if r, err := st.get(ctx, finished.ID); err != nil || r.Status != contract.Passed {
		t.Fatalf("lost receipt after expiry: %+v %v", r, err)
	}
}

func assertCapacity(t *testing.T, h http.Handler, status string, slots, available int) {
	t.Helper()
	res := call(h, "GET", contract.CapacityPath, "", nil)
	var c contract.Capacity
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &c) != nil || !c.Valid() || c.Status != status || c.Slots != slots || c.Available != available || res.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("admission capacity: %d %s", res.Code, res.Body)
	}
}

func TestConcurrentAdmission(t *testing.T) {
	s, _ := fixtureService(t)
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	s.execute = func(_ context.Context, _ contract.Input, r *contract.Report, _ source) map[string][]byte {
		started <- struct{}{}
		<-release
		r.Status, r.Reason = contract.Unavailable, "worker_unavailable"
		return nil
	}
	s.provisioned = func() bool { return true }
	h := router(s)
	assertCapacity(t, h, "ready", 2, 2)
	in := []byte(`{"url":"fixture://healthy","profile":"quick"}`)
	results := make(chan int, 2)
	for _, key := range []string{"a", "b"} {
		go func() { results <- call(h, "POST", contract.Path, key, in).Code }()
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("job not admitted")
		}
	}
	assertCapacity(t, h, "busy", 2, 0)
	for _, c := range []struct {
		key  string
		body []byte
		want int
	}{
		{"a", in, 202},
		{"b", in, 202},
		{"a", []byte(`{"url":"fixture://healthy","profile":"quick","expect_text":"different"}`), 409},
		{"c", in, 429},
	} {
		res := call(h, "POST", contract.Path, c.key, c.body)
		if res.Code != c.want {
			t.Fatalf("%s got %d, want %d", c.key, res.Code, c.want)
		}
	}
	close(release)
	for range 2 {
		if <-results != 200 {
			t.Fatal("missing terminal response")
		}
	}
	assertCapacity(t, h, "ready", 2, 2)
	s.provisioned = nil
	h = router(s)
	assertCapacity(t, h, "unavailable", 0, 0)
}

func TestHistoryPagesDoNotSkipTiesOrCrossOwners(t *testing.T) {
	ctx := t.Context()
	_, db := fixtureService(t)
	now := time.Now().UTC()
	st := store{db, "current"}
	in := contract.Input{URL: "fixture://healthy", Profile: "quick"}
	for i := 0; i < 28; i++ {
		r, _, err := st.claim(ctx, fmt.Sprintf("row-%d", i), in, now, nil, maxConcurrentJobs)
		if err != nil {
			t.Fatal(err)
		}
		r.Status = contract.Passed
		if err := st.publish(ctx, r, nil); err != nil {
			t.Fatal(err)
		}
	}
	one, err := st.list(ctx, "")
	if err != nil || len(one.Verifications) != 25 || one.NextCursor == "" {
		t.Fatalf("first page %d %v", len(one.Verifications), err)
	}
	two, err := st.list(ctx, one.NextCursor)
	if err != nil || len(two.Verifications) != 3 || two.NextCursor != "" {
		t.Fatalf("second page %d %v", len(two.Verifications), err)
	}
	seen := map[string]bool{}
	for _, r := range append(one.Verifications, two.Verifications...) {
		if seen[r.ID] {
			t.Fatal("repeated report")
		}
		seen[r.ID] = true
	}
	other := store{db, "other"}
	private, _, err := other.claim(ctx, "new", in, now.Add(time.Second), nil, maxConcurrentJobs)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := st.list(ctx, private.ID)
	if err != nil || len(foreign.Verifications) != 0 {
		t.Fatal("another principal's cursor was accepted")
	}
}
