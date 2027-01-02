package releasedesk

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/provenance"
)

func areaKeys(snap *Snapshot) []string {
	var keys []string
	for _, a := range snap.Areas {
		keys = append(keys, a.Key)
	}
	return keys
}

func TestSnapshotGroupsNetDiffIntoAreasWithFactSheets(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	_, snap := h.desk(desk.ID)

	if snap.Totals.Commits != 6 || snap.MergeState != "fast_forward" || snap.Base.Version != "v0.1.0" {
		t.Fatalf("totals = %+v merge=%s base=%+v", snap.Totals, snap.MergeState, snap.Base)
	}
	want := map[string]string{"scenarios/alpha": "changed", "scenarios/beta": "new", "scenarios/gone": "removed", "packages/kit": "changed"}
	if len(snap.Areas) != len(want) {
		t.Fatalf("areas = %v", areaKeys(snap))
	}
	for key, change := range want {
		a, ok := snap.AreaByKey(key)
		if !ok || a.Change != change {
			t.Fatalf("area %s = %+v, want change %s", key, a, change)
		}
	}
	alpha, _ := snap.AreaByKey("scenarios/alpha")
	f := alpha.Facts
	if strings.Join(f.CLICommands.Added, ",") != "release" || f.CLICommands.Before != 1 || f.CLICommands.After != 2 {
		t.Fatalf("cli delta = %+v", f.CLICommands)
	}
	if strings.Join(f.APIMethods.Added, ",") != "AlphaService.OpenDesk" {
		t.Fatalf("api delta = %+v", f.APIMethods)
	}
	if f.Tests.Before != 1 || f.Tests.After != 2 || f.UIPages.After != 1 {
		t.Fatalf("tests %+v ui %+v", f.Tests, f.UIPages)
	}
	if f.Readme.Change != "modified" || strings.Join(f.Readme.HeadingsAdded, ",") != "Release Desk" {
		t.Fatalf("readme delta = %+v", f.Readme)
	}
	beta, _ := snap.AreaByKey("scenarios/beta")
	if len(beta.Facts.Series) == 0 || beta.Facts.Series[0].Count != 3 || !strings.Contains(beta.Facts.Series[0].Title, "p1") {
		t.Fatalf("beta series = %+v", beta.Facts.Series)
	}
	if beta.Facts.WithoutDescription != 3 || alpha.Facts.WithoutDescription != 0 {
		t.Fatalf("description counts beta=%d alpha=%d", beta.Facts.WithoutDescription, alpha.Facts.WithoutDescription)
	}
	// Reopening reuses the stored snapshot instead of rebuilding.
	before := len(h.git.argv())
	h.open()
	if after := len(h.git.argv()); after != before {
		t.Fatalf("reopen ran %d more git reads", after-before)
	}
}

func TestDeskNeverChangesRepositoryStateAcrossEveryStage(t *testing.T) {
	h := newHarness(t)
	before := h.repo.state()
	desk := h.open()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	h.settle(desk.ID)
	if _, err := h.svc.ProposeThemes(h.ctx, "repo-1", desk.ID, "themes-1", "group by user value"); err != nil {
		t.Fatal(err)
	}
	h.settle(desk.ID)
	if _, err := h.svc.WriteDraft(h.ctx, "repo-1", desk.ID, "draft-1", ""); err != nil {
		t.Fatal(err)
	}
	d := h.settle(desk.ID)
	if _, err := h.svc.RegenerateSection(h.ctx, "repo-1", desk.ID, d.Draft.Sections[1].ID, "regen-1", "shorter"); err != nil {
		t.Fatal(err)
	}
	h.settle(desk.ID)
	if _, err := h.svc.CheckDesk(h.ctx, "repo-1", desk.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Handoff(h.ctx, "repo-1", desk.ID); err != nil {
		t.Fatal(err)
	}
	if after := h.repo.state(); after != before {
		t.Fatal("repository refs, HEAD, index, config or work tree changed")
	}
	allowed := map[string]bool{"rev-parse": true, "merge-base": true, "rev-list": true, "describe": true, "diff": true, "ls-tree": true, "cat-file": true, "log": true}
	for _, argv := range h.git.argv() {
		if !allowed[argv[0]] {
			t.Fatalf("desk ran git %v", argv)
		}
		for _, a := range argv {
			if a == "--output" || strings.HasPrefix(a, "--output=") || a == "fetch" || a == "push" {
				t.Fatalf("desk ran git %v", argv)
			}
		}
	}
}

func TestReadOnlyRefusesEveryMutatingOrNetworkCommand(t *testing.T) {
	refused := [][]string{
		{"fetch", "origin"}, {"pull"}, {"push", "origin", "agi"}, {"checkout", "agi"}, {"switch", "agi"}, {"merge", "agi"},
		{"commit", "-m", "x"}, {"add", "."}, {"reset", "--hard"}, {"tag", "v1"}, {"branch", "-D", "agi"}, {"branch"},
		{"update-ref", "refs/heads/x", "HEAD"}, {"config", "user.name", "x"}, {"gc"}, {"stash"}, {"remote", "update"},
		{"diff", "--output=/tmp/x", "a", "b"}, {"log", "--output", "/tmp/x"}, {"format-patch", "-o", "/tmp", "HEAD"},
		{"cat-file", "--batch-command"}, {"-c", "core.pager=sh", "log"}, {"--git-dir=/x", "log"}, {""}, {},
	}
	for _, argv := range refused {
		if err := ReadOnly(argv); !errors.Is(err, ErrRefused) {
			t.Errorf("ReadOnly(%q) = %v, want refusal", argv, err)
		}
	}
	for _, argv := range [][]string{{"rev-parse", "--verify", "agi^{commit}"}, {"merge-base", "a", "b"}, {"rev-list", "--count", "a..b"}, {"diff", "--raw", "-z", "a", "b"}, {"ls-tree", "-r", "-z", "a"}, {"cat-file", "--batch"}, {"log", "--format=%H", "a..b"}} {
		if err := ReadOnly(argv); err != nil {
			t.Errorf("ReadOnly(%q) = %v, want admitted", argv, err)
		}
	}
}

func TestAreaSummariesAreCappedCitedAndCachedByFingerprint(t *testing.T) {
	h := newHarness(t)
	h.model.hold = true
	desk := h.open()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		if _, err := h.svc.Pump(h.ctx, "repo-1", desk.ID); err != nil {
			t.Fatal(err)
		}
	}
	if h.model.maxRunning != 2 {
		t.Fatalf("max concurrent jobs = %d, want the cap of 2", h.model.maxRunning)
	}
	h.model.release()
	d := h.settle(desk.ID)
	if d.Run.Areas.State != "succeeded" || len(d.Run.Areas.Requested) != 4 {
		t.Fatalf("run = %+v", d.Run.Areas)
	}
	for _, task := range h.model.tasks {
		if len(task.Packet) > MaxPacketBytes || task.Tier != TierFast || len(task.SourceIDs) == 0 {
			t.Fatalf("task %s: packet %d bytes tier %s sources %v", task.AreaKey, len(task.Packet), task.Tier, task.SourceIDs)
		}
	}
	_, snap := h.desk(desk.ID)
	area, err := h.svc.AreaView(h.ctx, d, snap, "scenarios/alpha")
	if err != nil {
		t.Fatal(err)
	}
	if area.Summary.State != StateSummarized || len(area.Summary.Claims) != 1 || len(area.Summary.Claims[0].SourceIds) == 0 || len(area.Sources) == 0 {
		t.Fatalf("area summary = %+v", area.Summary)
	}
	// A restarted service with a new run reuses every summary by fingerprint.
	starts := h.model.starts
	h.svc = h.newService()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-2", "", nil, false); err != nil {
		t.Fatal(err)
	}
	d = h.settle(desk.ID)
	if h.model.starts != starts || d.Run.Areas.Cached != 4 {
		t.Fatalf("rerun started %d jobs, cached %d", h.model.starts-starts, d.Run.Areas.Cached)
	}
	// The same request key is idempotent.
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-2", "", nil, false); err != nil {
		t.Fatal(err)
	}
}

func TestTransientExecutionReadFailureIsVisibleAndRecoversSameHandle(t *testing.T) {
	h := newHarness(t)
	h.model.hold = true
	desk := h.open()
	if _, err := h.svc.ProposeThemes(h.ctx, "repo-1", desk.ID, "themes-read-recovery", ""); err != nil {
		t.Fatal(err)
	}
	desk, _, err := h.svc.LoadDesk(h.ctx, "repo-1", desk.ID)
	if err != nil {
		t.Fatal(err)
	}
	initial := desk.Run.Themes
	if initial.State != "running" || initial.JobID == "" {
		t.Fatalf("initial themes run = %+v", initial)
	}
	h.model.getErr = fmt.Errorf("temporary owner outage")
	if _, err := h.svc.Pump(h.ctx, "repo-1", desk.ID); err != nil {
		t.Fatal(err)
	}
	desk, _, err = h.svc.LoadDesk(h.ctx, "repo-1", desk.ID)
	if err != nil {
		t.Fatal(err)
	}
	interrupted := desk.Run.Themes
	if interrupted.State != "running" || interrupted.JobID != initial.JobID || interrupted.ErrorCode != "execution_status_unavailable" || !interrupted.Retryable {
		t.Fatalf("status-read failure was not surfaced on the same active job: %+v", interrupted)
	}
	if h.model.starts != 1 {
		t.Fatalf("owner starts = %d, want one", h.model.starts)
	}
	h.model.getErr = nil
	h.model.release()
	settled := h.settle(desk.ID)
	if settled.Run.Themes.State != "succeeded" || settled.Run.Themes.ErrorCode != "" || settled.Run.Themes.Error != "" || settled.Run.Themes.Retryable {
		t.Fatalf("recovered run retained stale read error: %+v", settled.Run.Themes)
	}
	if h.model.starts != 1 {
		t.Fatalf("recovery dispatched a replacement execution; starts=%d", h.model.starts)
	}
}

func TestExecutionReadFailureClassifiesMissingAndAccessDenied(t *testing.T) {
	for _, tc := range []struct {
		name, code, wantState string
		err                   error
		wantRetryable         bool
	}{
		{name: "missing execution", code: "execution_missing", wantState: "failed", err: connect.NewError(connect.CodeNotFound, errors.New("missing"))},
		{name: "lost credentials", code: "authentication_required", wantState: "running", err: connect.NewError(connect.CodeUnauthenticated, errors.New("expired")), wantRetryable: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.model.hold = true
			desk := h.open()
			if _, err := h.svc.ProposeThemes(h.ctx, "repo-1", desk.ID, "themes-read-classification", ""); err != nil {
				t.Fatal(err)
			}
			h.model.getErr = tc.err
			if _, err := h.svc.Pump(h.ctx, "repo-1", desk.ID); err != nil {
				t.Fatal(err)
			}
			desk, _, err := h.svc.LoadDesk(h.ctx, "repo-1", desk.ID)
			if err != nil {
				t.Fatal(err)
			}
			got := desk.Run.Themes
			if got.State != tc.wantState || got.ErrorCode != tc.code || got.Retryable != tc.wantRetryable || got.JobID == "" {
				t.Fatalf("projected stage = %+v", got)
			}
			if h.model.starts != 1 {
				t.Fatalf("owner starts = %d, want one", h.model.starts)
			}
		})
	}
}

func TestUncitedClaimsAreRejectedAndRetryOnStrongModelSucceeds(t *testing.T) {
	h := newHarness(t)
	h.model.respond = func(task Task) string {
		if task.Kind == "area" && task.Tier == TierFast && task.AreaKey == "scenarios/beta" {
			return `<gct_release_area><tagline>Beta.</tagline><claim>Beta is great.</claim><claim>It is fast.</claim></gct_release_area>`
		}
		return defaultResponse(task)
	}
	desk := h.open()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	d := h.settle(desk.ID)
	if d.Run.Areas.State != "partial" {
		t.Fatalf("run state = %s", d.Run.Areas.State)
	}
	_, snap := h.desk(desk.ID)
	beta, err := h.svc.AreaView(h.ctx, d, snap, "scenarios/beta")
	if err != nil {
		t.Fatal(err)
	}
	if beta.Summary.State != StateFailed || beta.Summary.ErrorCode != "uncited_claims" || !strings.Contains(beta.Summary.Error, "Two claims had no source") || !beta.Summary.Retryable {
		t.Fatalf("beta summary = %+v", beta.Summary)
	}
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "retry-beta", TierStrong, []string{"scenarios/beta"}, true); err != nil {
		t.Fatal(err)
	}
	d = h.settle(desk.ID)
	beta, _ = h.svc.AreaView(h.ctx, d, snap, "scenarios/beta")
	if beta.Summary.State != StateSummarized || beta.Summary.Tier != TierStrong {
		t.Fatalf("after retry = %+v", beta.Summary)
	}
}

func TestBranchMovementMarksOnlyTouchedAreasStaleAndRefreshKeepsWork(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	h.settle(desk.ID)
	if _, err := h.svc.MarkArea(h.ctx, "repo-1", desk.ID, "scenarios/beta", AreaMarkChange{Highlighted: ptr(true)}, 0); err != nil {
		t.Fatal(err)
	}
	// The operator's branch moves (fixture builder only; the desk never writes).
	h.repo.git("checkout", "-q", "agi")
	h.repo.write("scenarios/alpha/README.md", "# Alpha\n\nAlpha now also publishes.\n")
	h.repo.commit("Alpha publish")
	h.repo.git("checkout", "-q", "master")

	m, err := h.svc.CheckDesk(h.ctx, "repo-1", desk.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !m.Moved || m.NewCommits != 1 || strings.Join(m.AffectedAreas, ",") != "scenarios/alpha" || m.Rewritten {
		t.Fatalf("movement = %+v", m)
	}
	starts := h.model.taskCount("area")
	d, snap, err := h.svc.RefreshDesk(h.ctx, "repo-1", desk.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Movement != nil || !d.mark("scenarios/beta").Highlighted {
		t.Fatalf("refresh lost work: movement=%v marks=%v", d.Movement, d.Marks)
	}
	view, err := h.svc.DeskView(h.ctx, d, snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range view.Areas {
		if row.Key == "scenarios/alpha" && row.SummaryState != StateQueued && row.SummaryState != StateRunning {
			t.Fatalf("alpha after refresh = %s", row.SummaryState)
		}
		if row.Key == "scenarios/beta" && row.SummaryState != StateSummarized {
			t.Fatalf("beta after refresh = %s", row.SummaryState)
		}
	}
	h.settle(desk.ID)
	if redone := h.model.taskCount("area") - starts; redone != 1 {
		t.Fatalf("refresh redid %d areas, want only the touched one", redone)
	}
}

func ptr[T any](v T) *T { return &v }

func writeFullDraft(t *testing.T, h *harness) *Desk {
	t.Helper()
	desk := h.open()
	steps := []func() error{
		func() error {
			_, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false)
			return err
		},
		func() error { _, err := h.svc.ProposeThemes(h.ctx, "repo-1", desk.ID, "themes-1", ""); return err },
		func() error { _, err := h.svc.WriteDraft(h.ctx, "repo-1", desk.ID, "draft-1", ""); return err },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			t.Fatal(err)
		}
		h.settle(desk.ID)
	}
	d, _ := h.desk(desk.ID)
	return d
}

func TestThemesAreProposedOnceAndOperatorCanRearrange(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	if _, err := h.svc.ProposeThemes(h.ctx, "repo-1", desk.ID, "themes-1", ""); err != nil {
		t.Fatal(err)
	}
	d := h.settle(desk.ID)
	if h.model.taskCount("themes") != 1 || len(d.Themes.Themes) != 4 {
		t.Fatalf("themes = %+v", d.Themes)
	}
	for _, task := range h.model.tasks {
		if task.Kind == "themes" && task.Tier != TierStrong {
			t.Fatalf("themes ran on %s", task.Tier)
		}
	}
	// Merge two themes and rename one.
	merged := []Theme{
		{ID: d.Themes.Themes[0].ID, Name: "Release tooling", AreaKeys: append(d.Themes.Themes[0].AreaKeys, d.Themes.Themes[1].AreaKeys...)},
		d.Themes.Themes[2], d.Themes.Themes[3],
	}
	d, err := h.svc.UpdateThemes(h.ctx, "repo-1", desk.ID, merged, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Themes.Themes) != 3 || !d.Themes.Themes[0].Edited || d.Themes.Themes[0].Name != "Release tooling" {
		t.Fatalf("themes after merge = %+v", d.Themes.Themes)
	}
	// A stale revision is refused rather than overwriting newer work.
	if _, err := h.svc.UpdateThemes(h.ctx, "repo-1", desk.ID, merged, d.Revision-1); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale update = %v", err)
	}
	dup := []Theme{{Name: "A", AreaKeys: []string{"scenarios/alpha"}}, {Name: "B", AreaKeys: []string{"scenarios/alpha"}}}
	if _, err := h.svc.UpdateThemes(h.ctx, "repo-1", desk.ID, dup, 0); err == nil {
		t.Fatal("an area in two sections was accepted")
	}
}

func TestDraftNeverOverwritesOperatorEditsAndRegenerateNeedsCompare(t *testing.T) {
	h := newHarness(t)
	d := writeFullDraft(t, h)
	if d.Draft.Title != "Vrooli v0.2.0: fixture release" || d.Draft.Sections[0].Kind != "overview" {
		t.Fatalf("draft = %+v", d.Draft)
	}
	kinds := map[string]bool{}
	for _, s := range d.Draft.Sections {
		kinds[s.Kind] = true
	}
	for _, k := range []string{"overview", "theme", "retired", "getting_started", "road_ahead", "contributors"} {
		if !kinds[k] {
			t.Fatalf("draft lacks a %s section: %v", k, kinds)
		}
	}
	theme := d.Draft.Sections[1]
	edited := "My own words about this.\n\n- **Detail:** " + theme.Blocks[1].Text
	d, err := h.svc.EditSection(h.ctx, "repo-1", d.ID, theme.ID, theme.Heading, edited, false, "", d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	sec, _ := d.section(theme.ID)
	if !sec.Edited || len(sec.Blocks) != 2 || len(sec.Blocks[1].Sources) == 0 || len(sec.Blocks[0].Sources) != 0 {
		t.Fatalf("edited section = %+v", sec)
	}
	// Writing the draft again keeps the operator's text and offers a proposal.
	if _, err := h.svc.WriteDraft(h.ctx, "repo-1", d.ID, "draft-2", ""); err != nil {
		t.Fatal(err)
	}
	d = h.settle(d.ID)
	sec, _ = d.section(theme.ID)
	if sec.Markdown != strings.TrimSpace(edited) || sec.Proposal == nil {
		t.Fatalf("second draft overwrote the edit: %+v", sec)
	}
	if _, err := h.svc.ResolveSectionProposal(h.ctx, "repo-1", d.ID, theme.ID, false, 0); err != nil {
		t.Fatal(err)
	}
	// Regenerating produces a proposal; only accepting replaces the text.
	if _, err := h.svc.RegenerateSection(h.ctx, "repo-1", d.ID, theme.ID, "regen-1", "shorter"); err != nil {
		t.Fatal(err)
	}
	d = h.settle(d.ID)
	sec, _ = d.section(theme.ID)
	if sec.Markdown != strings.TrimSpace(edited) || sec.Proposal == nil || sec.Proposal.Heading != "Regenerated heading" {
		t.Fatalf("regenerate replaced text without compare: %+v", sec)
	}
	d, err = h.svc.ResolveSectionProposal(h.ctx, "repo-1", d.ID, theme.ID, true, d.Revision)
	if err != nil {
		t.Fatal(err)
	}
	sec, _ = d.section(theme.ID)
	if sec.Heading != "Regenerated heading" || sec.Edited || sec.Proposal != nil {
		t.Fatalf("accepted section = %+v", sec)
	}
	// Retired and Contributors are built from the comparison, not by AI.
	if _, err := h.svc.RegenerateSection(h.ctx, "repo-1", d.ID, "retired", "regen-2", ""); err == nil {
		t.Fatal("regenerating the deterministic Retired section was accepted")
	}
}

func TestVerifiedAgentEditsHaveAgentAttribution(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	ctx := provenance.NewContext(h.ctx, provenance.Provenance{Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: "editor-run"})
	edited, err := h.svc.EditSection(ctx, "repo-1", desk.ID, "", "", "", true, "Reviewed title", 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := edited.Draft.Versions[len(edited.Draft.Versions)-1].Author; got != "agent" {
		t.Fatalf("verified agent edit credited to %q", got)
	}
}

func TestHandoffNamedLocalRefs(t *testing.T) {
	h := newHarness(t)
	d, _, err := h.svc.OpenDesk(h.ctx, "repo-1", "refs/heads/master", "refs/heads/agi")
	if err != nil {
		t.Fatal(err)
	}
	handoff, err := h.svc.Handoff(h.ctx, "repo-1", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if handoff.CompareUrl != "https://github.com/example-org/example-repo/compare/master...agi?expand=1" ||
		handoff.Destination != "example-org/example-repo · Pull request master ← agi" {
		t.Fatalf("unexpected handoff destination %q or URL %q", handoff.Destination, handoff.CompareUrl)
	}
}

func TestPrivacyCheckGatesCopyAndSaveCreatesOneUnstagedFile(t *testing.T) {
	h := newHarness(t)
	h.model.respond = func(task Task) string {
		text := defaultResponse(task)
		if task.Kind == "draft" {
			text = strings.Replace(text, "This release adds a desk.", "This release adds a desk from programme-four-20261110 and reaches $4,000 MRR.", 1)
		}
		return text
	}
	d := writeFullDraft(t, h)
	handoff, err := h.svc.Handoff(h.ctx, "repo-1", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if handoff.CopyUnlocked || handoff.Privacy.Open < 3 {
		t.Fatalf("copy unlocked with %d open flags", handoff.Privacy.Open)
	}
	cats := map[string]bool{}
	for _, f := range handoff.Privacy.Findings {
		cats[f.Category] = true
	}
	if !cats["internal_id"] || !cats["money"] {
		t.Fatalf("categories = %v", cats)
	}
	if handoff.CompareUrl != "https://github.com/example-org/example-repo/compare/master...agi?expand=1" {
		t.Fatalf("compare url = %s", handoff.CompareUrl)
	}
	if handoff.GithubPublish.Available || handoff.GithubPublish.State != "locked" {
		t.Fatalf("publish = %+v", handoff.GithubPublish)
	}
	if _, err := h.svc.PrepareReleaseFile(h.ctx, "repo-1", d.ID, "v0.2.0", handoff.BodyDigest); err == nil {
		t.Fatal("save allowed before the privacy check passed")
	}
	for _, f := range handoff.Privacy.Findings {
		action := "remove"
		if f.Category == "money" && strings.Contains(f.Excerpt, "MRR") {
			action = "keep"
		}
		if _, err := h.svc.ResolvePrivacyFinding(h.ctx, "repo-1", d.ID, f.Id, action, 0); err != nil {
			t.Fatalf("resolve %s: %v", f.Excerpt, err)
		}
	}
	handoff, err = h.svc.Handoff(h.ctx, "repo-1", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !handoff.CopyUnlocked || strings.Contains(handoff.BodyMarkdown, "programme-four") || strings.Contains(handoff.BodyMarkdown, "$4,000") {
		t.Fatalf("copy=%v body=%s", handoff.CopyUnlocked, handoff.BodyMarkdown)
	}
	if _, err := h.svc.PrepareReleaseFile(h.ctx, "repo-1", d.ID, "v0.2.0", "sha256:stale"); err == nil {
		t.Fatal("save accepted a body the operator did not review")
	}
	if _, err := h.svc.PrepareReleaseFile(h.ctx, "repo-1", d.ID, "v9.9.9", handoff.BodyDigest); err == nil {
		t.Fatal("save accepted a file name that does not match the reviewed release version")
	}
	prepared, err := h.svc.PrepareReleaseFile(h.ctx, "repo-1", d.ID, "v0.2.0", handoff.BodyDigest)
	if err != nil {
		t.Fatal(err)
	}
	index := h.repo.git("ls-files", "--stage")
	if err := WriteReleaseFile(h.repo.dir, prepared.Path, prepared.Content); err != nil {
		t.Fatal(err)
	}
	if status := h.repo.git("status", "--porcelain", "--untracked-files=all"); status != "?? docs/releases/v0.2.0.md" {
		t.Fatalf("status after save = %q", status)
	}
	if h.repo.git("ls-files", "--stage") != index {
		t.Fatal("saving changed the index")
	}
	if err := WriteReleaseFile(h.repo.dir, prepared.Path, []byte("other")); !errors.Is(err, ErrReleaseExists) {
		t.Fatalf("overwrite = %v", err)
	}
	if _, err := h.svc.PrepareReleaseFile(h.ctx, "repo-1", d.ID, "v0.2.0", handoff.BodyDigest); err == nil {
		t.Fatal("prepare allowed an existing release file")
	}
	if err := WriteReleaseFile(h.repo.dir, "docs/releases/../../evil.md", nil); err == nil {
		t.Fatal("path escape accepted")
	}
}

func TestReleaseWriterRefusesSymlinkedDirectories(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "docs", "releases")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if err := WriteReleaseFile(dir, "docs/releases/v1.0.0.md", []byte("x")); err == nil {
		t.Fatal("wrote through a symlinked directory")
	}
	if entries, _ := os.ReadDir(outside); len(entries) != 0 {
		t.Fatal("a file escaped the repository")
	}
}

type connectedPublisher struct{}

func (connectedPublisher) Capability(_ context.Context, _ Repo) PublishState {
	return PublishState{Available: true, State: "ready", ConnectionState: "connected"}
}

func TestGitHubPublishStaysLockedEvenWithAConnectedFake(t *testing.T) {
	h := newHarness(t)
	h.svc.Publisher = connectedPublisher{}
	d := writeFullDraft(t, h)
	handoff, err := h.svc.Handoff(h.ctx, "repo-1", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if handoff.GithubPublish.Available || handoff.GithubPublish.State != "locked" || handoff.GithubPublish.ConnectionState != "connected" {
		t.Fatalf("publish = %+v", handoff.GithubPublish)
	}
}

func TestCancelStopsQueuedAndRunningJobsAndKeepsFinishedOnes(t *testing.T) {
	h := newHarness(t)
	h.model.hold = true
	desk := h.open()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Pump(h.ctx, "repo-1", desk.ID); err != nil {
		t.Fatal(err)
	}
	d, err := h.svc.CancelAreaSummaries(h.ctx, "repo-1", desk.ID)
	if err != nil {
		t.Fatal(err)
	}
	d = h.settle(d.ID)
	if d.Run.Areas.State != "cancelled" || len(d.Run.Areas.Pending) != 0 || len(d.Run.Areas.Active) != 0 {
		t.Fatalf("run after cancel = %+v", d.Run.Areas)
	}
	if h.model.cancels != 2 || h.model.starts != 2 {
		t.Fatalf("cancels=%d starts=%d", h.model.cancels, h.model.starts)
	}
}

func TestRestartResumesQueuedAreasOnTheNextRead(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	h.svc.Runner.Provider = credentialGate{fakeProvider: h.svc.Runner.Provider, allowed: false}
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	if h.model.starts != 0 {
		t.Fatalf("a reader without credentials started %d jobs", h.model.starts)
	}
	// A restart loses nothing: the next signed-in read resumes the run.
	h.svc = h.newService()
	var d *Desk
	for i := 0; i < 10; i++ {
		var err error
		if d, _, err = h.svc.Observe(h.ctx, "repo-1", desk.ID); err != nil {
			t.Fatal(err)
		}
	}
	if d.Run.Areas.State != "succeeded" || h.model.starts != 4 {
		t.Fatalf("after reads: state=%s starts=%d", d.Run.Areas.State, h.model.starts)
	}
}

// credentialGate stands in for the Agent Manager provider's credential check.
type credentialGate struct {
	fakeProvider Provider
	allowed      bool
}

func (g credentialGate) CanStart(context.Context) bool { return g.allowed }
func (g credentialGate) Start(ctx context.Context, task Task, key string) (Execution, error) {
	return g.fakeProvider.Start(ctx, task, key)
}
func (g credentialGate) Get(ctx context.Context, id string, task Task) (Execution, error) {
	return g.fakeProvider.Get(ctx, id, task)
}
func (g credentialGate) Cancel(ctx context.Context, id string, task Task) (Execution, error) {
	return g.fakeProvider.Cancel(ctx, id, task)
}

func TestReaderWithoutCredentialsStartsNothingAndSeesWhy(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	h.svc.Runner.Provider = credentialGate{fakeProvider: h.svc.Runner.Provider, allowed: false}
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	d, snap, err := h.svc.Observe(h.ctx, "repo-1", desk.ID)
	if err != nil {
		t.Fatal(err)
	}
	if h.model.starts != 0 || len(d.Run.Areas.Active) != 0 || d.Run.Areas.State != "running" {
		t.Fatalf("starts=%d run=%+v", h.model.starts, d.Run.Areas)
	}
	for _, j := range d.Run.Areas.Jobs {
		if j.State != "queued" {
			t.Fatalf("job without credentials = %+v", j)
		}
	}
	view, err := h.svc.DeskView(h.ctx, d, snap)
	if err != nil {
		t.Fatal(err)
	}
	if view.GetRun().GetAreas().GetWaiting() != WaitingForCredentials {
		t.Fatalf("waiting = %q", view.GetRun().GetAreas().GetWaiting())
	}
	h.svc.Runner.Provider = credentialGate{fakeProvider: h.svc.Runner.Provider.(credentialGate).fakeProvider, allowed: true}
	if d, _, err = h.svc.Observe(h.ctx, "repo-1", desk.ID); err != nil {
		t.Fatal(err)
	}
	if h.model.starts == 0 {
		t.Fatal("a signed-in read did not advance the run")
	}
	if view, _ = h.svc.DeskView(h.ctx, d, snap); view.GetRun().GetAreas().GetWaiting() != "" {
		t.Fatalf("waiting shown to a signed-in reader: %q", view.GetRun().GetAreas().GetWaiting())
	}
}

func TestProviderUnavailableFailsWithoutStartingWork(t *testing.T) {
	h := newHarness(t)
	h.svc.Runner.Provider = nil
	desk := h.open()
	if _, err := h.svc.StartAreaSummaries(h.ctx, "repo-1", desk.ID, "run-1", "", nil, false); err != nil {
		t.Fatal(err)
	}
	d := h.settle(desk.ID)
	if d.Run.Areas.State != "partial" {
		t.Fatalf("state = %s", d.Run.Areas.State)
	}
	for _, j := range d.Run.Areas.Jobs {
		if j.ErrorCode != "provider_unavailable" {
			t.Fatalf("job = %+v", j)
		}
	}
}

func TestExcludedAreasStayOutOfThemesAndDraft(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	if _, err := h.svc.MarkArea(h.ctx, "repo-1", desk.ID, "packages/kit", AreaMarkChange{Excluded: ptr(true)}, 0); err != nil {
		t.Fatal(err)
	}
	d := writeFullDraft(t, h)
	for _, th := range d.Themes.Themes {
		for _, k := range th.AreaKeys {
			if k == "packages/kit" {
				t.Fatal("an excluded area was grouped")
			}
		}
	}
	for _, task := range h.model.tasks {
		if task.AreaKey == "packages/kit" {
			t.Fatal("an excluded area was summarized")
		}
		if strings.Contains(string(task.Packet), "packages/kit") {
			t.Fatalf("%s packet mentions the excluded area", task.Kind)
		}
	}
}

func TestFixtureIgnoresAmbientGitIndex(t *testing.T) {
	index := filepath.Join(t.TempDir(), "external-index")
	t.Setenv("GIT_INDEX_FILE", index)
	fixture := newFixture(t)
	if _, err := os.Stat(index); !os.IsNotExist(err) {
		t.Fatalf("fixture touched external index: %v", err)
	}
	if _, err := os.Stat(filepath.Join(fixture.dir, ".git")); !os.IsNotExist(err) {
		t.Fatalf("synthetic fixture created Git metadata: %v", err)
	}
	if len(fixture.index) == 0 {
		t.Fatal("synthetic fixture did not retain its modeled index")
	}
}

// A replay after a route upgrade must not prepare a second execution under
// the local inference program, even when an old AM dispatch lost its handle.
type pinningModel struct {
	*fakeModel
	prepared int
}

func (p *pinningModel) Prepare(_ context.Context, key string) (*ProgramAdmission, error) {
	p.prepared++
	return &ProgramAdmission{Digest: fmt.Sprint(p.prepared), Key: key, Deadline: "2030-01-01T00:00:00Z"}, nil
}

func TestReleaseAdmissionRetainsOriginalOwnerAcrossRestart(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	_, snap, err := h.svc.LoadDesk(h.ctx, "repo-1", desk.ID)
	if err != nil {
		t.Fatal(err)
	}
	task, err := AreaTask(desk, snap, &snap.Areas[0], nil, nil, TierFast)
	if err != nil {
		t.Fatal(err)
	}
	old, err := h.svc.Runner.Admit(h.ctx, task, "historical")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = h.svc.Runner.Jobs.ClaimAdvisoryDispatch(h.ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	fresh := h.newService()
	provider := &pinningModel{fakeModel: h.model}
	fresh.Runner.Provider = provider
	adopted, err := fresh.Runner.Admit(h.ctx, task, "historical")
	if err != nil || adopted.ID != old.ID || provider.prepared != 0 {
		t.Fatalf("unexpected reroute: job=%+v err=%v", adopted, err)
	}
	historical, err := decodeTask(adopted)
	if err != nil || historical.Program != nil {
		t.Fatalf("legacy route changed: %+v %v", historical.Program, err)
	}
	newJob, err := fresh.Runner.Admit(h.ctx, task, "local")
	if err != nil {
		t.Fatal(err)
	}
	again, err := fresh.Runner.Admit(h.ctx, task, "local")
	if err != nil || newJob.InputJSON != again.InputJSON || newJob.ID != again.ID || provider.prepared != 1 {
		t.Fatalf("program admission changed on replay: prepared=%d err=%v", provider.prepared, err)
	}
	pinned, err := decodeTask(again)
	if err != nil || pinned.Program == nil || pinned.Program.Digest != "1" {
		t.Fatalf("missing durable pin: %+v %v", pinned.Program, err)
	}
}

func TestLatePreUpgradeSummaryCannotPopulateExtractiveCache(t *testing.T) {
	h := newHarness(t)
	desk := h.open()
	_, snap := h.desk(desk.ID)
	area := snap.Areas[0]
	task, err := AreaTask(desk, snap, &area, nil, nil, TierFast)
	if err != nil {
		t.Fatal(err)
	}
	job, err := h.svc.Runner.Admit(h.ctx, task, "cache-version")
	if err != nil {
		t.Fatal(err)
	}
	job, err = h.svc.Runner.Advance(h.ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	job, err = h.svc.Runner.Advance(h.ctx, job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if job.State != "succeeded" {
		t.Fatalf("unsettled fixture job: %+v", job)
	}
	versioned := job.InputJSON
	job.InputJSON = mustJSON(task) // old persisted job format lacks prompt_version
	target := AreaJob{Fingerprint: area.Fingerprint, Tier: TierFast}
	if err = h.svc.settleArea(h.ctx, desk.RepositoryID, area.Key, &target, job); err != nil {
		t.Fatal(err)
	}
	fingerprints := h.svc.currentFingerprints(snap)
	if rows, err := h.svc.Store.LatestSummaries(h.ctx, desk.RepositoryID, fingerprints); err != nil || len(rows) != 0 {
		t.Fatalf("previous summary reused: %+v err=%v", rows, err)
	}
	job.InputJSON = versioned
	if err = h.svc.settleArea(h.ctx, desk.RepositoryID, area.Key, &target, job); err != nil {
		t.Fatal(err)
	}
	if rows, err := h.svc.Store.LatestSummaries(h.ctx, desk.RepositoryID, fingerprints); err != nil || rows[area.Key].JobID != job.ID {
		t.Fatalf("current summary unavailable: %+v err=%v", rows, err)
	}
}

func TestAreaETASamplesSuccessfulOwnerExecutionTime(t *testing.T) {
	service := &Service{Concurrency: 2}
	desk := &Desk{Run: Run{Areas: AreaRun{State: "running", Requested: []string{"failed", "late", "done", "next", "last"}, Jobs: map[string]AreaJob{
		"failed": {State: "failed", ExecutionMillis: 7000000},
		"late":   {State: "succeeded", DurationMs: 6000000},
		"done":   {State: "succeeded", DurationMs: 3000000, ExecutionMillis: 44000},
		"next":   {State: "running"},
		"last":   {State: "queued"},
	}}}}
	got := service.runView(desk, &Snapshot{}).Areas
	if got.EtaSeconds != 44 || got.Failed != 1 || got.Succeeded != 2 {
		t.Fatalf("progress = %v", got)
	}
	desk.Run.Areas.Jobs["done"] = AreaJob{State: "cancelled", ExecutionMillis: 44000}
	if got := service.runView(desk, &Snapshot{}).Areas.EtaSeconds; got != 0 {
		t.Fatalf("ETA without samples = %d", got)
	}
}

func TestManualOverrideControlsEvidenceWithCachedSummaryAndPendingDraft(t *testing.T) {
	h := newHarness(t)
	d := writeFullDraft(t, h)
	_, snap := h.desk(d.ID)
	key := d.Themes.Themes[0].AreaKeys[0]
	sectionID := "theme-" + d.Themes.Themes[0].ID
	mark := func(text string) {
		t.Helper()
		var err error
		d, err = h.svc.MarkArea(h.ctx, d.RepositoryID, d.ID, key, AreaMarkChange{ManualSummary: &text}, 0)
		if err != nil {
			t.Fatal(err)
		}
	}
	stale := func(id string) bool {
		t.Helper()
		view, err := h.svc.DeskView(h.ctx, d, snap)
		if err != nil {
			t.Fatal(err)
		}
		for _, section := range view.Draft.Sections {
			if section.Id == id {
				return section.Stale
			}
		}
		t.Fatalf("missing section %s", id)
		return false
	}
	manual := "Operators can resume a paused review."
	mark(manual)
	area, err := h.svc.AreaView(h.ctx, d, snap, key)
	if err != nil {
		t.Fatal(err)
	}
	if area.ManualSummary != manual || !area.Summary.Manual || area.Summary.Tagline != manual || len(area.Summary.Claims) != 0 || area.Summary.Cached {
		t.Fatalf("manual area view includes cached evidence: %+v", area.Summary)
	}
	legacy := Section{Blocks: []Block{{Sources: []string{key + "#1"}}}}
	if !sectionEvidenceChanged(d, legacy, h.svc.currentFingerprints(snap)) {
		t.Fatal("legacy section with unknown original evidence was shown as current")
	}
	if !stale(sectionID) || !stale("overview") {
		t.Fatal("prior theme and overview should be stale after override")
	}
	if _, err := h.svc.ProposeThemes(h.ctx, d.RepositoryID, d.ID, "manual-themes", ""); err != nil {
		t.Fatal(err)
	}
	d = h.settle(d.ID)
	if _, err := h.svc.WriteDraft(h.ctx, d.RepositoryID, d.ID, "manual-draft", ""); err != nil {
		t.Fatal(err)
	}
	d = h.settle(d.ID)
	for _, task := range h.model.tasks[len(h.model.tasks)-2:] {
		if !strings.Contains(string(task.Packet), manual) || strings.Contains(string(task.Packet), key+" gained new behaviour.") {
			t.Fatalf("%s task used the wrong summary", task.Kind)
		}
	}
	if stale(sectionID) {
		t.Fatal("fresh draft using manual summary marked stale")
	}
	h.model.hold = true
	if _, err := h.svc.RegenerateSection(h.ctx, d.RepositoryID, d.ID, sectionID, "manual-section", ""); err != nil {
		t.Fatal(err)
	}
	mark("The operator has changed the evidence.")
	h.model.release()
	d = h.settle(d.ID)
	d, err = h.svc.ResolveSectionProposal(h.ctx, d.RepositoryID, d.ID, sectionID, true, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !stale(sectionID) {
		t.Fatal("accepting proposal substituted the current evidence basis for the admitted basis")
	}
	mark("")
	area, err = h.svc.AreaView(h.ctx, d, snap, key)
	if err != nil {
		t.Fatal(err)
	}
	if area.Summary.Manual || len(area.Summary.Claims) == 0 {
		t.Fatalf("clearing override did not restore cache: %+v", area.Summary)
	}
}

func TestRemoveUnsourcedFindingOnlyRemovesReviewedText(t *testing.T) {
	h := newHarness(t)
	d := h.open()
	prefix := strings.Repeat("An unsupported generated claim. ", 6)
	first, second := prefix+"First conclusion.", prefix+"Second conclusion."
	blocks := []Block{{Text: first}, {Text: second}, {Text: "Supported claim.", Sources: []string{"area"}}}
	err := h.svc.mutate(h.ctx, "repo-1", d.ID, d.Revision, func(d *Desk, _ *Snapshot) error {
		d.Draft = Draft{Title: "Release", Sections: []Section{{ID: "theme", Kind: "theme", Heading: "Theme", Blocks: blocks, Markdown: RenderBlocks(blocks)}}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, target := range []string{first, second} {
		preview, err := h.svc.Handoff(h.ctx, "repo-1", d.ID)
		if err != nil {
			t.Fatal(err)
		}
		if preview.CopyUnlocked || int(preview.Privacy.Open) != 2-i {
			t.Fatalf("unexpected open findings: %v", preview.Privacy)
		}
		var id string
		for _, f := range preview.Privacy.Findings {
			if f.Excerpt == target && f.Resolution == "open" {
				id = f.Id
			}
		}
		if id == "" {
			t.Fatal("could not identify the distinct unsourced claim")
		}
		d, err = h.svc.ResolvePrivacyFinding(h.ctx, "repo-1", d.ID, id, "remove", 0)
		if err != nil {
			t.Fatal(err)
		}
		body := DraftMarkdown(&d.Draft)
		if strings.Contains(body, target) || !strings.Contains(body, "Supported claim.") || (i == 0 && !strings.Contains(body, second)) {
			t.Fatalf("unexpected body after removal: %s", body)
		}
	}
	preview, err := h.svc.Handoff(h.ctx, "repo-1", d.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !preview.CopyUnlocked {
		t.Fatalf("still locked: %v", preview.Privacy)
	}
}

func TestSnapshotReadsCLIManifestAtEachPinnedRevision(t *testing.T) {
	h := newHarness(t)
	h.repo.git("checkout", "-q", "agi")
	h.repo.write(".vrooli/repo-contract.json", `{"scenario":{"well_known_paths":{"cli_manifest":"commands/export.json"}}}`)
	h.repo.write("scenarios/alpha/commands/export.json", `{"commands":[{"name":"status"},{"name":"export"}]}`)
	h.repo.commit("Move manifest and replace release with export")
	h.repo.git("checkout", "-q", "master")
	// The working copy contains a third, unrelated declaration.
	h.repo.write(".vrooli/repo-contract.json", `{"scenario":{"well_known_paths":{"cli_manifest":"local.json"}}}`)
	h.repo.write("scenarios/alpha/local.json", `{"commands":[{"name":"uncommitted"}]}`)
	desk := h.open()
	_, snap := h.desk(desk.ID)
	area, ok := snap.AreaByKey("scenarios/alpha")
	if !ok {
		t.Fatal("missing alpha")
	}
	d := area.Facts.CLICommands
	if d.Before != 1 || d.After != 2 || strings.Join(d.Added, ",") != "export" || len(d.Removed) != 0 {
		t.Fatalf("expected only export to be added, got %+v", d)
	}
}
