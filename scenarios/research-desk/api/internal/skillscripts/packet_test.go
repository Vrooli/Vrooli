package skillscripts

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"research-desk/internal/home"
	"research-desk/internal/testutil"
)

func TestSupervisionReviewReadsTheOwnerLedger(t *testing.T) {
	researchHome := t.TempDir()
	t.Setenv("VROOLI_RESEARCH_HOME", researchHome)
	t.Setenv("VROOLI_AGENT_IDENTITY_TOKEN", "fixture-token")
	actorRunID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	bin := t.TempDir()
	manager := filepath.Join(bin, "agent-manager")
	if err := os.WriteFile(manager, []byte("#!/bin/sh\nprintf '%s\\n' '{\"valid\":true,\"claims\":{\"run_id\":\""+actorRunID+"\"}}'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	dir := filepath.Join(researchHome, "cohorts", "review-test")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	packet := `{"schema":"research-desk.packet/v1","commission_id":"review-test"}`
	launch := `{"schema":"research-desk.launch/v1","commission_id":"review-test","managed_run_id":"` + actorRunID + `"}`
	if err := os.WriteFile(filepath.Join(dir, "PACKET.json"), []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LAUNCH.json"), []byte(launch), 0o600); err != nil {
		t.Fatal(err)
	}
	actorHome := filepath.Join(researchHome, "actors", actorRunID)
	if err := os.MkdirAll(actorHome, 0o700); err != nil {
		t.Fatal(err)
	}
	history := filepath.Join(actorHome, "supervision.jsonl")
	event := `{"event":"decision","id":"d","commission_id":"review-test","role":"research-manager","subject":"owner","cause":"await-proof",
		"episode":"e","mode":"monitor","recorded_at":"2000-12-07T05:00:00Z","review_by":"2000-12-07T05:10:00Z",
		"next_observation":"Check proof","exit_condition":"Proof arrives","action":"wait"}`
	event = strings.Join(strings.Fields(event), " ")
	second := strings.NewReplacer(`"d"`, `"d2"`, `"e"`, `"e2"`, `"owner"`, `"second-owner"`,
		"2000-12-07T05:10:00Z", "2000-12-07T05:11:00Z").Replace(event)
	future := strings.NewReplacer(`"d"`, `"d3"`, `"e"`, `"e3"`, `"owner"`, `"future-owner"`,
		"2000-12-07T05:10:00Z", "2099-12-07T05:11:00Z").Replace(event)
	if err := os.WriteFile(history, []byte(event+"\n"+second+"\n"+future+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := Paths{Skills: skillsDir, ResearchDir: researchHome}
	due, err := paths.SupervisionReview(context.Background(), NewPython(), dir)
	if err != nil || !due.At.Equal(time.Date(2000, 12, 7, 5, 10, 0, 0, time.UTC)) ||
		strings.Join(due.Subjects, ",") != "owner" ||
		strings.Join(due.DueSubjects, ",") != "owner,second-owner" {
		t.Fatalf("retained deadline = %v, %v", due, err)
	}
	if _, err := paths.SupervisionReview(context.Background(), badRunner{Result{Stdout: []byte(`{"history_state":"observed"}`)}}, dir); err == nil {
		t.Fatal("a missing pending-review field cannot establish no pending review")
	}
}

func TestSupervisionEpisodeReadsOneExactOwnerWindowAndKeepsLegacyIdentityUnknown(t *testing.T) {
	research := t.TempDir()
	dir := filepath.Join(research, "cohorts", "commission-a")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, home.SupervisionFile), []byte("legacy ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	checkedAt := "2026-12-07T18:20:30.123456789Z"
	startedAt := "2026-12-07T17:00:00Z"
	runner := episodeRunner{result: Result{Stdout: []byte(`{"checked_at":"` + checkedAt + `","episodes":[{"episode":"manager-window","role":"research-manager","subject":"topic:demo","mode":"monitor","status":"active","started_at":"` + startedAt + `","exited_at":null,"runtime_binding":null}]}`)}}
	episode, err := (Paths{Skills: skillsDir, ResearchDir: research}).SupervisionEpisode(context.Background(), &runner, "commission-a", "", "manager-window")
	if err != nil {
		t.Fatal(err)
	}
	if runner.args == nil || strings.Join(runner.args, " ") != "query --home "+dir+" --goal-home "+research+" --commission-id commission-a --episode manager-window" {
		t.Fatalf("query args = %v", runner.args)
	}
	if episode.Episode != "manager-window" || episode.Role != "research-manager" || episode.Subject != "topic:demo" ||
		episode.Mode != "monitor" || episode.Status != "active" || episode.EndedAt != nil ||
		!episode.StartedAt.Equal(time.Date(2026, 12, 7, 17, 0, 0, 0, time.UTC)) ||
		!episode.CheckedAt.Equal(time.Date(2026, 12, 7, 18, 20, 30, 123456789, time.UTC)) {
		t.Fatalf("episode = %+v", episode)
	}
	if episode.RuntimeBinding != (SupervisionRuntimeBinding{}) {
		t.Fatalf("legacy episode acquired runtime identity: %+v", episode.RuntimeBinding)
	}
}

func TestSupervisionEpisodeUsesRetainedExitAsWindowEnd(t *testing.T) {
	research := t.TempDir()
	actorID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	dir := filepath.Join(research, "actors", actorID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, home.SupervisionFile), []byte("retained ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := episodeRunner{result: Result{Stdout: []byte(`{"checked_at":"2026-12-07T18:20:30Z","episodes":[{"episode":"done","commission_id":"commission-a","role":"research-manager","subject":"topic:demo","subject_run_id":"d9428888-122b-4e19-a5b0-f98e85b10161","actor_run_id":"` + actorID + `","actor_kind":"managed_run","mode":"recover","status":"exited","started_at":"2026-12-07T17:00:00Z","exited_at":"2026-12-07T18:00:00Z","runtime_binding":{"commission_id":"commission-a","state":"exact_managed_run","managed_run_id":"run-1"},"dwell":{"goal":"topic:demo/WS1","actor_scope":"managed_run:` + actorID + `"}}],"mode_dwell":[{"goal":"topic:demo/WS1","mode":"recover","actor_scope":"managed_run:` + actorID + `","episodes":3,"elapsed_seconds":7200,"allocation_seconds":9000,"remaining_seconds":1800,"fallback_used":true,"overdue":false,"overrun_seconds":0,"allocation_state":"exact"}]}`)}}
	episode, err := (Paths{Skills: skillsDir, ResearchDir: research}).SupervisionEpisode(context.Background(), &runner, "commission-a", actorID, "done")
	if err != nil {
		t.Fatal(err)
	}
	wantArgs := []string{"query", "--home", filepath.Join(research, "cohorts", "commission-a"), "--goal-home", research, "--commission-id", "commission-a", "--history-actor-run-id", actorID, "--episode", "done"}
	if strings.Join(runner.args, " ") != strings.Join(wantArgs, " ") {
		t.Fatalf("actor history query args = %v, want %v", runner.args, wantArgs)
	}
	if episode.EndedAt == nil || !episode.EndedAt.Equal(time.Date(2026, 12, 7, 18, 0, 0, 0, time.UTC)) ||
		episode.RuntimeBinding.State != "exact_managed_run" || episode.RuntimeBinding.CommissionID != "commission-a" || episode.RuntimeBinding.ManagedRunID != "run-1" || episode.SubjectRunID != "d9428888-122b-4e19-a5b0-f98e85b10161" || episode.ActorRunID != "789f4a02-8838-4c09-a6cb-6c67b65208fd" || episode.ActorKind != "managed_run" {
		t.Fatalf("episode = %+v", episode)
	}
	if episode.ModeDwell == nil || episode.ModeDwell.State != "available" || episode.ModeDwell.Goal != "topic:demo/WS1" || episode.ModeDwell.EpisodeCount != 3 ||
		episode.ModeDwell.ElapsedSeconds != 7200 || episode.ModeDwell.AllocationSeconds == nil || *episode.ModeDwell.AllocationSeconds != 9000 ||
		episode.ModeDwell.RemainingSeconds == nil || *episode.ModeDwell.RemainingSeconds != 1800 || episode.ModeDwell.FallbackUsed == nil || !*episode.ModeDwell.FallbackUsed {
		t.Fatalf("cumulative mode dwell = %+v", episode.ModeDwell)
	}
}

func TestSupervisionEpisodeIDsReadsOnlyTheCanonicalActorLedgerAndRejectsAmbiguity(t *testing.T) {
	research := t.TempDir()
	actorID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	actorHome := filepath.Join(research, "actors", actorID)
	if err := os.MkdirAll(actorHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(actorHome, home.SupervisionFile), []byte("ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	paths := Paths{Skills: skillsDir, ResearchDir: research}
	args := []string{"query", "--home", filepath.Join(research, "cohorts", "commission-a"), "--goal-home", research,
		"--commission-id", "commission-a", "--history-actor-run-id", actorID}
	runner := episodeRunner{result: Result{Stdout: []byte(`{"episodes":[{"episode":"e1","commission_id":"commission-a","actor_run_id":"` + actorID + `"},{"episode":"e2","commission_id":"commission-a","actor_run_id":"` + actorID + `"}]}`)}}
	got, err := paths.SupervisionEpisodeIDs(context.Background(), &runner, "commission-a", actorID)
	if err != nil || strings.Join(got, ",") != "e1,e2" || strings.Join(runner.args, " ") != strings.Join(args, " ") {
		t.Fatalf("episode IDs = %v, args=%v err=%v", got, runner.args, err)
	}
	duplicate := episodeRunner{result: Result{Stdout: []byte(`{"episodes":[{"episode":"e1","commission_id":"commission-a","actor_run_id":"` + actorID + `"},{"episode":"e1","commission_id":"commission-a","actor_run_id":"` + actorID + `"}]}`)}}
	if _, err := paths.SupervisionEpisodeIDs(context.Background(), &duplicate, "commission-a", actorID); err == nil {
		t.Fatal("duplicate episode identities were accepted")
	}
	wrongActor := episodeRunner{result: Result{Stdout: []byte(`{"episodes":[{"episode":"e1","commission_id":"commission-a","actor_run_id":"other"}]}`)}}
	if _, err := paths.SupervisionEpisodeIDs(context.Background(), &wrongActor, "commission-a", actorID); err == nil {
		t.Fatal("episode from another actor home was accepted")
	}
}

func TestSupervisionEpisodeNestedHomeRejectsWrongBindingAndSymlink(t *testing.T) {
	research := t.TempDir()
	actorID := "789f4a02-8838-4c09-a6cb-6c67b65208fd"
	actors := filepath.Join(research, "actors")
	actorHome := filepath.Join(actors, actorID)
	if err := os.MkdirAll(actorHome, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(actorHome, home.SupervisionFile), []byte("ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runner := episodeRunner{result: Result{Stdout: []byte(`{"checked_at":"2026-12-07T18:20:30Z","episodes":[{"episode":"nested","commission_id":"other-commission","actor_run_id":"` + actorID + `","actor_kind":"managed_run","role":"research-manager","subject":"topic:demo","mode":"monitor","status":"active","started_at":"2026-12-07T17:00:00Z","exited_at":null}]}`)}}
	paths := Paths{Skills: skillsDir, ResearchDir: research}
	if _, err := paths.SupervisionEpisode(context.Background(), &runner, "commission-a", "../outside", "nested"); err == nil {
		t.Fatal("a path-like actor selector was accepted")
	}
	if _, err := paths.SupervisionEpisode(context.Background(), &runner, "commission-a", actorID, "nested"); err == nil {
		t.Fatal("a nested episode bound to another commission was accepted")
	}
	if err := os.RemoveAll(actorHome); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, actorHome); err != nil {
		t.Fatal(err)
	}
	if _, err := paths.SupervisionEpisode(context.Background(), &runner, "commission-a", actorID, "nested"); err == nil {
		t.Fatal("a symlinked actor home was accepted")
	}
}

func TestSupervisionEpisodeRejectsMissingAndDuplicateMatches(t *testing.T) {
	research := t.TempDir()
	dir := filepath.Join(research, "cohorts", "commission-a")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, home.SupervisionFile), []byte("ledger\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		rows string
	}{
		{name: "missing", rows: `[]`},
		{name: "duplicate", rows: `[{"episode":"one"},{"episode":"one"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := episodeRunner{result: Result{Stdout: []byte(`{"checked_at":"2026-12-07T18:20:30Z","episodes":` + tc.rows + `}`)}}
			if _, err := (Paths{Skills: skillsDir, ResearchDir: research}).SupervisionEpisode(context.Background(), &runner, "commission-a", "", "one"); err == nil {
				t.Fatal("query without one exact episode was accepted")
			}
		})
	}
}

// The desk reads packet.py's result as the script prints it, over
// internal/testutil's excerpts.

func packets(t *testing.T) Packets {
	t.Helper()
	return Packets{Paths: Paths{Skills: skillsDir}, Runner: NewPython(), ResearchDir: testutil.NewHome(t).Research}
}

func TestAFailedGateIsAResultNotAnError(t *testing.T) {
	p := packets(t)
	spec := `{"topics":["niche-book-production"],"allowance_hours":12,"stance_quotes":["` + strings.Repeat("Make it big. ", 400) + `"],"slug":"programme-five","window":"fifth"}`
	result, err := p.Preview(context.Background(), []byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	failed := ""
	for _, g := range result.Gates {
		if !g.OK {
			failed = g.Name
		}
	}
	if result.OK || result.ExitCode != 1 || failed != "stance_chars" {
		t.Fatalf("ok %v, exit %d, failed gate %q", result.OK, result.ExitCode, failed)
	}
}

func TestAnInvalidSpecIsRefusedWithACode(t *testing.T) {
	result, err := packets(t).Preview(context.Background(), []byte(`{"topics":["no-such-topic"],"allowance_hours":12}`))
	if err != nil {
		t.Fatal(err)
	}
	if result.OK || result.ExitCode != 2 || len(result.Errors) == 0 || result.Errors[0].Code == "" {
		t.Fatalf("result = %+v", result)
	}
}

// [REQ:RD-P0-001]
func TestCheckGatesARealPreparedPacket(t *testing.T) {
	result, err := packets(t).Check(context.Background(), "local-models-w1-20261111")
	if err != nil {
		t.Fatal(err)
	}
	if result.CommissionID != "local-models-w1-20261111" || len(result.Gates) == 0 || result.Written {
		t.Fatalf("result = %+v", result)
	}
}

type badRunner struct{ out Result }

func (b badRunner) Run(context.Context, string, []string, []byte) (Result, error) { return b.out, nil }

type episodeRunner struct {
	result Result
	args   []string
}

func (r *episodeRunner) Run(_ context.Context, _ string, args []string, _ []byte) (Result, error) {
	r.args = append([]string(nil), args...)
	return r.result, nil
}

func TestAScriptThatPrintsNoResultSaysSo(t *testing.T) {
	for name, out := range map[string]Result{
		"crash":      {ExitCode: 120, Stderr: []byte("Traceback (most recent call last)\n")},
		"no json":    {ExitCode: 0, Stdout: []byte("hello")},
		"old schema": {ExitCode: 0, Stdout: []byte(`{"schema":"research-packet-result/v0"}`)},
	} {
		_, err := Packets{Paths: Paths{Skills: skillsDir}, Runner: badRunner{out}}.Check(context.Background(), "x")
		if err == nil || !strings.Contains(err.Error(), "packet.py") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// The research skills live in this scenario and the charter the desk renders
// from them carries the manager's route discipline: a failing optional
// route is recorded and the direct path taken, and decisions are written as
// needs-you items the desk delivers.
// [REQ:RD-P0-009]
func TestTheScenarioOwnedSkillsRenderRouteDiscipline(t *testing.T) {
	for _, skill := range []string{"research-coordination", "adaptive-research", "local-experimentation", "research-review", "research-desk"} {
		if _, err := os.Stat(filepath.Join(skillsDir, skill, "SKILL.md")); err != nil {
			t.Errorf("skill %s is not owned by this scenario: %v", skill, err)
		}
	}
	spec := `{"topics":["niche-book-production"],"allowance_hours":12,"stance_quotes":["Make it big."],"slug":"programme-five","window":"fifth"}`
	result, err := packets(t).Preview(context.Background(), []byte(spec))
	if err != nil || !result.OK || result.Texts == nil {
		t.Fatalf("preview: %v %+v", err, result)
	}
	for _, line := range []string{
		"## Routes and the shared machine",
		"`Route failure · <UTC> · <route> · <command> · <first error line> · direct path taken`",
		"Write each decision as a needs-you item in its topic's `DECISIONS.md` (grammar in the research-coordination skill); research-desk delivers it, or you do by the fallback below.",
	} {
		if !strings.Contains(result.Texts.Charter, line) {
			t.Errorf("the charter lacks %q", line)
		}
	}
}
