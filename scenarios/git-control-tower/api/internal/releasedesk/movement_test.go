package releasedesk

import (
	"slices"
	"strings"
	"testing"
)

func TestBaseMovementComparesTheEffectiveMergeBase(t *testing.T) {
	h := newHarness(t)
	d := h.open()
	// A new commit on master alone doesn't change the branch's net diff.
	h.repo.write("scenarios/master-only/README.md", "# Master only\n")
	h.repo.commit("Independent base work")
	m, err := h.svc.CheckDesk(h.ctx, "repo-1", d.ID)
	if err != nil || !m.BaseMoved || !m.Moved || len(m.AffectedAreas) != 0 || m.NewCommits != 0 {
		t.Fatalf("independent base advance = %+v, %v", m, err)
	}
	// Moving master into agi's history takes the alpha change out of scope.
	h.repo.git("reset", "--hard", "agi~5")
	m, err = h.svc.CheckDesk(h.ctx, "repo-1", d.ID)
	if err != nil || !m.BaseMoved || !slices.Equal(m.AffectedAreas, []string{"scenarios/alpha"}) {
		t.Fatalf("changed merge base = %+v, %v", m, err)
	}
	pinned, _ := h.desk(d.ID)
	d, snap, err := h.svc.RefreshDesk(h.ctx, "repo-1", d.ID, pinned.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := snap.AreaByKey("scenarios/alpha"); ok || d.Movement != nil || h.model.starts != 0 {
		t.Fatalf("refresh retained alpha, reported movement or started summaries")
	}
}

func TestRefreshIsolatesJobsAfterHeadRewriteAndAddsNewAreas(t *testing.T) {
	h := newHarness(t)
	d := h.open()
	h.model.hold = true
	// Keep an area job in flight for content that will be replaced.
	d, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", d.ID, "single", TierStrong, []string{"scenarios/alpha"}, true)
	if err != nil {
		t.Fatal(err)
	}
	oldJob := d.Run.Areas.Active["scenarios/alpha"]
	if oldJob.JobID == "" {
		t.Fatal("fixture area job did not start")
	}
	h.repo.git("checkout", "-q", "-B", "agi", "master")
	h.repo.write("scenarios/alpha/README.md", "# Replacement alpha\n")
	h.repo.write("scenarios/newarea/README.md", "# New area\n")
	h.repo.commit("Replacement history")
	m, err := h.svc.CheckDesk(h.ctx, "repo-1", d.ID)
	if err != nil || !m.Rewritten || m.NewCommits != 1 || !slices.Contains(m.AffectedAreas, "scenarios/newarea") || !slices.Contains(m.AffectedAreas, "scenarios/beta") {
		t.Fatalf("rewritten head = %+v, %v", m, err)
	}
	d, snap, err := h.svc.RefreshDesk(h.ctx, "repo-1", d.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if h.model.cancels != 1 || d.Run.Areas.Jobs["scenarios/alpha"].JobID == oldJob.JobID {
		t.Fatal("old area job survived refresh")
	}
	h.model.release()
	d = h.settle(d.ID)
	cache, err := h.svc.Store.LatestSummaries(h.ctx, "repo-1", h.svc.currentFingerprints(snap))
	if err != nil {
		t.Fatal(err)
	}
	for _, area := range snap.Areas {
		wantTier := TierFast
		if area.Key == "scenarios/alpha" {
			wantTier = TierStrong
		}
		if cache[area.Key].Fingerprint != area.Fingerprint || d.Run.Areas.Jobs[area.Key].Tier != wantTier {
			t.Fatalf("missing current summary or incorrect tier for %s", area.Key)
		}
	}
}

func TestRefreshDiscardsInFlightThemesFromOldSnapshot(t *testing.T) {
	h := newHarness(t)
	d := h.open()
	_, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", d.ID, "areas", "", nil, false)
	if err != nil {
		t.Fatal(err)
	}
	h.settle(d.ID)
	h.model.hold = true
	d, err = h.svc.ProposeThemes(h.ctx, "repo-1", d.ID, "themes", "")
	if err != nil {
		t.Fatal(err)
	}
	h.repo.git("checkout", "-q", "agi")
	h.repo.write("scenarios/newarea/README.md", "# New area\n")
	h.repo.commit("New area")
	h.model.release() // Old result is ready at the provider, but has not been applied.
	d, _, err = h.svc.RefreshDesk(h.ctx, "repo-1", d.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	d = h.settle(d.ID)
	if d.Run.Themes.State != "cancelled" || d.Run.Themes.Applied || len(d.Themes.Themes) > 0 || d.Run.Areas.Jobs["scenarios/newarea"].State != "succeeded" {
		t.Fatalf("obsolete theme result applied or new area was missed: %+v", d.Run)
	}
}

func TestCheckOfUnrelatedRewrittenHeadKeepsOriginalPins(t *testing.T) {
	h := newHarness(t)
	d := h.open()
	h.repo.git("checkout", "--orphan", "unrelated")
	h.repo.write("README.md", "# Other history")
	h.repo.commit("New root")
	h.repo.git("branch", "-f", "agi", "HEAD")
	m, err := h.svc.CheckDesk(h.ctx, "repo-1", d.ID)
	if err != nil || !m.Moved || !m.Rewritten || !strings.Contains(m.Detail, "no common history") {
		t.Fatalf("unrelated rewrite = %+v, %v", m, err)
	}
	observed, _ := h.desk(d.ID)
	if _, err := h.svc.CheckDesk(h.ctx, "repo-1", d.ID); err != nil {
		t.Fatal(err)
	}
	rechecked, _ := h.desk(d.ID)
	if rechecked.SnapshotID != d.SnapshotID || rechecked.Revision != observed.Revision {
		t.Fatal("repeated check changed pinned state or invalidated the edit revision")
	}
}
