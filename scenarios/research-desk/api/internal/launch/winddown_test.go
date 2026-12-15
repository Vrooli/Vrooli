package launch

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/schedule"

	"research-desk/internal/home"
	"research-desk/internal/skillscripts"
)

func TestMissedReviewGoesToTheCommissionManagerOnce(t *testing.T) {
	r := newRig(t)
	clock := r.service.Clock.(*schedule.Fake)
	now := clock.Now()
	r.reader.states[handRun] = home.StateLive
	r.reader.sessions[handRun] = "sess-1"
	r.reader.tweaks[handRun] = func(c *home.Commission) {
		c.SupervisionDue = &home.ReviewDeadline{
			At: now.Add(-time.Minute), Subjects: []string{"owner-a", "owner-b"},
		}
	}

	if acts := r.service.WindDown(context.Background()); !slices.Equal(acts, []string{handRun + ": review due written"}) {
		t.Fatalf("due pass = %q", acts)
	}
	if acts := r.service.WindDown(context.Background()); len(acts) != 0 {
		t.Fatalf("duplicate due pass = %q", acts)
	}
	raw, err := os.ReadFile(filepath.Join(r.research, "cohorts", handRun, home.OperatorFile))
	if err != nil {
		t.Fatal(err)
	}
	entries, malformed := home.ParseEntries(string(raw))
	if len(entries) != 1 || len(malformed) != 0 || entries[0].Kind != home.EntryReviewDue ||
		entries[0].Via != home.ViaDesk || !strings.Contains(entries[0].Body, "owner-a, owner-b") ||
		!strings.Contains(entries[0].Body, now.Add(-time.Minute).UTC().Format(time.RFC3339Nano)) {
		t.Fatalf("review entry = %+v; malformed headings = %+v", entries, malformed)
	}
	if got := r.codex.typed(); len(got) != 0 {
		t.Fatalf("independent detector typed into the session: %q", got)
	}
}

// The charter already tells a manager to wind down at the allowance end. These
// tests pin the missing control: the desk writes the same wind-down once near
// the edge, then pauses a goal that ignored it after the grace.
func TestWindDownWritesOnceAtTheAllowanceEdgeThenPausesAfterGrace(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	clock := r.service.Clock.(*schedule.Fake)
	now := clock.Now()
	r.reader.states[handRun] = home.StateLive
	r.reader.sessions[handRun] = "sess-1"
	r.reader.tweaks[handRun] = func(c *home.Commission) {
		c.State = home.StateLive
		c.Started = home.Time{Value: now.Add(-9 * time.Hour), Evidence: home.Evidence{Known: true}}
		c.AllowanceEnd = home.Time{Value: now.Add(31 * time.Minute), Evidence: home.Evidence{Known: true}}
	}

	// More than the lead before the edge: nothing is written.
	if acts := r.service.WindDown(ctx); len(acts) != 0 {
		t.Fatalf("acted before the wind-down lead: %q", acts)
	}
	if len(r.codex.typed()) != 0 {
		t.Fatalf("typed before the wind-down lead: %q", r.codex.typed())
	}

	// At the lead edge: one wind-down entry, no pause.
	clock.Advance(time.Minute)
	if acts := r.service.WindDown(ctx); len(acts) != 1 || !strings.Contains(acts[0], "wind-down written") {
		t.Fatalf("acts = %q, want one wind-down", acts)
	}
	operatorPath := filepath.Join(r.research, "cohorts", handRun, home.OperatorFile)
	operatorText, err := os.ReadFile(operatorPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := home.ParseEntries(string(operatorText))
	if len(entries) != 1 || entries[0].Kind != home.EntryWindDown || entries[0].Body != home.WindDownText {
		t.Fatalf("operator entries = %+v", entries)
	}
	if len(r.codex.typed()) != 0 {
		t.Fatalf("paused before the allowance: %q", r.codex.typed())
	}

	// A second pass does not duplicate the entry.
	if acts := r.service.WindDown(ctx); len(acts) != 0 {
		t.Fatalf("a second pass wrote again: %q", acts)
	}
	operatorText, err = os.ReadFile(operatorPath)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ = home.ParseEntries(string(operatorText))
	if len(entries) != 1 {
		t.Fatalf("duplicate wind-down entries = %+v", entries)
	}

	// Before the grace, the manager still owns the closeout.
	clock.Advance(14 * time.Minute)
	if acts := r.service.WindDown(ctx); len(acts) != 0 || len(r.codex.typed()) != 0 {
		t.Fatalf("paused inside the grace: %q %q", acts, r.codex.typed())
	}

	// At the grace end (allowance end + 15 minutes), the desk pauses the goal
	// and records that act.
	clock.Advance(31 * time.Minute)
	if acts := r.service.WindDown(ctx); len(acts) != 1 || !strings.Contains(acts[0], "auto-pause") {
		t.Fatalf("acts = %q, want one auto-pause", acts)
	}
	if got := r.codex.typed(); !slices.Equal(got, []string{"type:/goal pause", "key:Enter"}) {
		t.Fatalf("typed = %q, want /goal pause", got)
	}
	controls := r.launchFile(t, handRun).Controls
	if len(controls) != 1 || controls[0].Action != "auto-pause" {
		t.Fatalf("controls = %+v", controls)
	}
	if a := controls[0].Authority; a == nil || a.Source != "desk_policy" || a.ActorID != "" || a.GrantID != "" {
		t.Fatalf("automatic pause authority = %+v", a)
	}

	// The recorded pause is not retried every minute.
	if acts := r.service.WindDown(ctx); len(acts) != 0 {
		t.Fatalf("retried the pause: %q", acts)
	}
}

func TestWindDownLeavesAPausedOrDistantCommissionAlone(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	clock := r.service.Clock.(*schedule.Fake)
	now := clock.Now()
	r.reader.sessions[handRun] = "sess-1"

	r.reader.states[handRun] = home.StatePaused
	r.reader.tweaks[handRun] = func(c *home.Commission) {
		c.AllowanceEnd = home.Time{Value: now.Add(-time.Hour), Evidence: home.Evidence{Known: true}}
	}
	if acts := r.service.WindDown(ctx); len(acts) != 0 {
		t.Fatalf("acted on a paused commission: %q", acts)
	}

	r.reader.states[handRun] = home.StateLive
	if acts := r.service.WindDown(ctx); len(acts) != 1 || len(r.codex.typed()) != 0 {
		t.Fatalf("a live commission past its allowance should get one wind-down: %q %q", acts, r.codex.typed())
	}
}

func TestMissedExactMidpointTriggersWindDownBeforeAllowanceEnd(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	clock := r.service.Clock.(*schedule.Fake)
	start := clock.Now()
	writeCloseoutPacket(t, r, handRun, "local-model-performance", 4)
	r.service.Packets = skillscripts.Packets{Paths: skillscripts.Paths{Skills: "../../../skills"}, Runner: skillscripts.NewPython(), ResearchDir: r.research}
	r.reader.states[handRun], r.reader.sessions[handRun] = home.StateLive, "sess-1"
	r.reader.tweaks[handRun] = func(c *home.Commission) {
		c.Started = home.Time{Value: start, Evidence: home.Evidence{Known: true}}
		c.Allowance = 4 * time.Hour
		c.AllowanceEnd = home.Time{Value: start.Add(c.Allowance), Evidence: home.Evidence{Known: true}}
	}
	clock.Advance(2*time.Hour + 14*time.Minute)
	if acts := r.service.WindDown(ctx); len(acts) != 0 {
		t.Fatalf("acted during the midpoint review window: %q", acts)
	}
	clock.Advance(time.Minute)
	if acts := r.service.WindDown(ctx); len(acts) != 1 || !strings.Contains(acts[0], "exact midpoint did not pass") {
		t.Fatalf("wind-down missing at the midpoint: %q", acts)
	}
	clock.Advance(WindDownGrace)
	if acts := r.service.WindDown(ctx); len(acts) != 1 || !strings.Contains(acts[0], "auto-pause") {
		t.Fatalf("expected pause while the allowance is still open: %q", acts)
	}
	if got := r.codex.typed(); !slices.Equal(got, []string{"type:/goal pause", "key:Enter"}) {
		t.Fatalf("typed = %q, want /goal pause", got)
	}
}

func TestDeskDirectLaunchHonorsPriorExactCloseoutHold(t *testing.T) {
	r := newRig(t)
	start := r.service.Clock.Now().Add(-3 * time.Hour)
	writeCloseoutPacket(t, r, handRun, "niche-book-production", 2)
	r.reader.states[handRun] = home.StateEnded
	r.reader.tweaks[handRun] = func(c *home.Commission) {
		c.Started = home.Time{Value: start, Evidence: home.Evidence{Known: true}}
	}
	r.service.Packets = skillscripts.Packets{Paths: skillscripts.Paths{Skills: "../../../skills"}, Runner: skillscripts.NewPython(), ResearchDir: r.research}
	p, err := r.service.Build(context.Background(), []byte(`{"topics":["niche-book-production"],"allowance_hours":2,"stance_quotes":["Keep evidence private."]}`), nil)
	if err != nil || p.Packet == nil || !p.Packet.OK {
		t.Fatalf("prepare test packet = %+v, %v", p.Packet, err)
	}
	r.reader.states[p.Packet.CommissionID] = home.StatePrepared
	_, err = r.service.Launch(context.Background(), p.Packet.CommissionID, Choices{Resolutions: map[string]Resolution{handRun: RunAlongside}})
	if err == nil || !strings.Contains(err.Error(), handRun+" niche-book-production: overdue at W1") {
		t.Fatalf("direct launch error = %v, want closeout refusal before launch", err)
	}
	if got := r.codex.typed(); len(got) != 0 {
		t.Fatalf("refused launch typed %q", got)
	}
}

// A contracted commission that ended without its closeout is closed by the
// sweep from what its test observes, once, and reads as incomplete.
func TestEndedContractedCommissionWithoutCloseoutIsSweptOnce(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	start := r.service.Clock.Now().Add(-3 * time.Hour)
	writeCloseoutPacket(t, r, handRun, "niche-book-production", 2)
	r.service.Packets = skillscripts.Packets{Paths: skillscripts.Paths{Skills: "../../../skills"}, Runner: skillscripts.NewPython(), ResearchDir: r.research}
	r.reader.states[handRun] = home.StateEnded
	r.reader.tweaks[handRun] = func(c *home.Commission) {
		c.Started = home.Time{Value: start, Evidence: home.Evidence{Known: true}}
	}
	acts := r.service.WindDown(ctx)
	if len(acts) != 1 || !strings.Contains(acts[0], handRun+": closeout sweep: closed as niche-book-production unknown (test missing)") {
		t.Fatalf("sweep = %q", acts)
	}
	data, err := os.ReadFile(filepath.Join(r.research, "cohorts", handRun, home.CloseoutFile))
	if err != nil || !strings.Contains(string(data), `"disposition": "hold"`) || !strings.Contains(string(data), "Closeout sweep") {
		t.Fatalf("CLOSEOUT.json = %s, %v", data, err)
	}
}

func writeCloseoutPacket(t *testing.T, r *rig, id, topic string, hours int) {
	t.Helper()
	data := fmt.Sprintf(`{"schema":"research-desk.packet/v1","commission_id":%q,"spec":{"closeout":"research-desk.closeout/v1","topics":[%q],"allowance_hours":%d,"landing_targets":[{"topic":%q,"id":"W1","portfolio_gate":"gate-one","destination":"Prove an outcome","next_task":"Read exact evidence","owner":"owner-one","evidence_path":%q,"landing_test":"Verify exactly","midpoint":"half-allowance"}]}}`, id, topic, hours, topic, "topics/"+topic+"/work/W1/result.md")
	path := filepath.Join(r.research, "cohorts", id, home.PacketFile)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
