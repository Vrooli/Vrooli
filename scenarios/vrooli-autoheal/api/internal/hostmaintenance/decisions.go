package hostmaintenance

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/operatordecision"
)

// DecisionSource and DecisionKind compose the event type this scenario raises:
// vrooli-autoheal.host.maintenance.decision_requested.v1. The resolution webhook
// gates on the same constant, so producer and consumer cannot drift.
const (
	DecisionSource = "vrooli-autoheal"
	DecisionKind   = "host.maintenance"
)

// DecisionEventType is the full producer event type the operator request is
// published under.
var DecisionEventType = operatordecision.DecisionRequestedEventType(DecisionSource, DecisionKind)

// The three answers, exactly as the operator sees them. No fourth option is
// offered: "reboot now" is intentionally absent because this package cannot
// execute a reboot, and a menu entry that promised one would be a lie.
const (
	OptionRebootScheduled = "reboot-scheduled"
	OptionRemindLater     = "remind-later"
	OptionIgnore          = "ignore"
)

// Horizons for the answers and for the ask itself. They are policy, not bars:
// the setpoint grades the machine, these decide how long an operator answer is
// respected.
const (
	// AskWindow bounds how long the question stays open before it expires with
	// no answer. It matches operatordecision.DefaultWindow.
	AskWindow = 24 * time.Hour
	// RemindHorizon is how long remind-later keeps the ask closed.
	RemindHorizon = 7 * 24 * time.Hour
	// IgnoreHorizon caps ignore at thirty days; the next boot ends it sooner.
	// The horizon is deliberately long: a reboot is maintenance, not an
	// emergency action, and repeated warnings are noise rather than signal.
	IgnoreHorizon = 30 * 24 * time.Hour
	// RebootLead is the minimum notice a grant gives before an executor may act.
	RebootLead = 15 * time.Minute
	// GrantLifetime bounds a grant so a forgotten authorisation cannot reboot a
	// host days later.
	GrantLifetime = 72 * time.Hour
)

// UnansweredBackoff returns how long the service waits before raising another
// ask after an ask closed without an answer. It escalates so an ignored
// maintenance notice becomes less frequent instead of repeating every tick or
// every day: 7 days, 14 days, 30 days, then 60 days. The value is keyed by the
// episode generation, which is durable for the boot.
func UnansweredBackoff(generation int) time.Duration {
	switch {
	case generation <= 1:
		return 7 * 24 * time.Hour
	case generation == 2:
		return 14 * 24 * time.Hour
	case generation == 3:
		return 30 * 24 * time.Hour
	default:
		return 60 * 24 * time.Hour
	}
}

// decisionSnapshot is the immutable set of numbers and context a decision was
// raised with. It is persisted in the ask's Extra map so a retried publication
// rebuilds byte-identical facts instead of publishing changing numbers under an
// id the hub has already seen.
type decisionSnapshot struct {
	Level              Level
	Fingerprint        string
	BootID             string
	Generation         int
	UnreclaimableBytes uint64
	UsedBytes          uint64
	SharePercent       float64
	BaselineBytes      uint64
	GrowthBytes        int64
	GrowthBytesPerDay  int64
	GrowthRateKnown    bool
	Reason             string
	BlastRadius        string
	AssertedAt         time.Time
}

func snapshotFromVerdict(verdict Verdict, assertedAt time.Time, blastRadius string) decisionSnapshot {
	return decisionSnapshot{
		Level:              verdict.Level,
		Fingerprint:        verdict.Fingerprint,
		BootID:             verdict.BootID,
		Generation:         verdict.Generation,
		UnreclaimableBytes: verdict.Unreclaimable,
		UsedBytes:          verdict.UsedBytes,
		SharePercent:       verdict.SharePercent,
		BaselineBytes:      verdict.BaselineBytes,
		GrowthBytes:        verdict.GrowthBytes,
		GrowthBytesPerDay:  verdict.GrowthBytesPerDay,
		GrowthRateKnown:    verdict.GrowthRateKnown,
		Reason:             verdict.Reason,
		BlastRadius:        blastRadius,
		AssertedAt:         assertedAt.UTC().Truncate(time.Second),
	}
}

// toExtra flattens the snapshot into the ask's opaque Extra map. Values are
// strings so a decimal never depends on the JSON round trip.
func (s decisionSnapshot) toExtra() map[string]string {
	return map[string]string{
		"level":                string(s.Level),
		"fingerprint":          s.Fingerprint,
		"boot_id":              s.BootID,
		"generation":           strconv.Itoa(s.Generation),
		"unreclaimable_bytes":  strconv.FormatUint(s.UnreclaimableBytes, 10),
		"used_bytes":           strconv.FormatUint(s.UsedBytes, 10),
		"share_percent":        strconv.FormatFloat(s.SharePercent, 'f', 2, 64),
		"baseline_bytes":       strconv.FormatUint(s.BaselineBytes, 10),
		"growth_bytes":         strconv.FormatInt(s.GrowthBytes, 10),
		"growth_bytes_per_day": strconv.FormatInt(s.GrowthBytesPerDay, 10),
		"growth_rate_known":    strconv.FormatBool(s.GrowthRateKnown),
		"reason":               s.Reason,
		"blast_radius":         s.BlastRadius,
		"asserted_at":          s.AssertedAt.UTC().Format(time.RFC3339Nano),
	}
}

func snapshotFromExtra(extra map[string]string) (decisionSnapshot, bool) {
	if extra == nil {
		return decisionSnapshot{}, false
	}
	generation, err := strconv.Atoi(extra["generation"])
	if err != nil || generation < 1 {
		return decisionSnapshot{}, false
	}
	unreclaimable, err := strconv.ParseUint(extra["unreclaimable_bytes"], 10, 64)
	if err != nil {
		return decisionSnapshot{}, false
	}
	used, _ := strconv.ParseUint(extra["used_bytes"], 10, 64)
	share, _ := strconv.ParseFloat(extra["share_percent"], 64)
	baseline, _ := strconv.ParseUint(extra["baseline_bytes"], 10, 64)
	growth, _ := strconv.ParseInt(extra["growth_bytes"], 10, 64)
	growthPerDay, _ := strconv.ParseInt(extra["growth_bytes_per_day"], 10, 64)
	rateKnown, _ := strconv.ParseBool(extra["growth_rate_known"])
	assertedAt, _ := time.Parse(time.RFC3339Nano, extra["asserted_at"])
	return decisionSnapshot{
		Level:              Level(extra["level"]),
		Fingerprint:        extra["fingerprint"],
		BootID:             extra["boot_id"],
		Generation:         generation,
		UnreclaimableBytes: unreclaimable,
		UsedBytes:          used,
		SharePercent:       share,
		BaselineBytes:      baseline,
		GrowthBytes:        growth,
		GrowthBytesPerDay:  growthPerDay,
		GrowthRateKnown:    rateKnown,
		Reason:             extra["reason"],
		BlastRadius:        extra["blast_radius"],
		AssertedAt:         assertedAt,
	}, true
}

// AskID is the idempotency key for one ask per (fingerprint, boot id,
// generation). The same episode always maps to the same durable row and event.
func AskID(bootID string, generation int) string {
	return operatordecision.CorrelationID("host-maintenance", Fingerprint, bootID, strconv.Itoa(generation))
}

// SubjectKey names the situation the hub keeps at most one open decision for.
func SubjectKey(bootID string, generation int) string {
	return "host-maintenance:" + Fingerprint + ":" + strings.TrimSpace(bootID) + ":" + strconv.Itoa(generation)
}

// decisionFacts builds the operator-facing question. The cover names the
// problem and the choice; the page carries the numbers and what each answer
// does. Nothing is executed from an answer.
func decisionFacts(snapshot decisionSnapshot, now time.Time, contextURL string) operatordecision.Facts {
	deadline := now.UTC().Add(AskWindow)
	recommendationReason := "Nothing on this host can release this memory. Only a reboot, or the driver that holds it, returns it to the system."
	if snapshot.Level == LevelCritical && snapshot.GrowthRateKnown {
		recommendationReason = fmt.Sprintf("It is growing by %s per day; at this rate the host runs out of memory. Only a reboot, or the driver that holds it, returns it to the system.", humanBytes(uint64(snapshot.GrowthBytesPerDay)))
	}
	question := fmt.Sprintf("%s of kernel memory cannot be reclaimed. Schedule a reboot in the next maintenance window?",
		humanBytes(snapshot.UnreclaimableBytes))

	facts := operatordecision.Facts{
		Subject:  operatordecision.Clip("Kernel memory is not being reclaimed", 110),
		Question: operatordecision.Clip(question, operatordecision.MaxQuestion),
		Options: []operatordecision.Option{
			{Key: OptionRebootScheduled, Label: "Schedule a reboot in the next maintenance window"},
			{Key: OptionRemindLater, Label: "Remind me in a week"},
			{Key: OptionIgnore, Label: "Ignore for this boot (30 days)"},
		},
		Recommended:          OptionRebootScheduled,
		RecommendationReason: operatordecision.Clip(recommendationReason, operatordecision.MaxReason),
		Reversible:           false,
		Urgency:              "normal",
		BigPicture: fmt.Sprintf("Kernel memory (slab) is memory the kernel uses for its own bookkeeping. The part marked unreclaimable does not shrink when programs close; only the subsystem holding it can release it, and in practice that usually means a reboot.\n\n"+
			"This host currently holds %s that cannot be reclaimed, %.1f%% of used memory. Your answer records approval for a scheduled reboot. Automatic scheduling requires a host lifecycle coordinator to prepare active work for recovery.\n\n"+
			"If you choose to schedule it, a later step may act on your authorisation in the next maintenance window. If you do not answer by %s, the request closes and nothing is scheduled. If it closes unanswered or is ignored, reminders back off (7, 14, 30, then 60 days) rather than repeating every tick.",
			humanBytes(snapshot.UnreclaimableBytes), snapshot.SharePercent, deadline.Format("15:04 MST on 2 Jan")),
		TechnicalDetails: technicalDetails(snapshot, deadline),
		Deadline:         deadline,
		// "If you do not answer by ..., the request closes": a reboot grant must
		// not be minted from an answer after that, so the Hub refuses one.
		AnswerWindow: operatordecision.AnswerWindowDeadline,
		SubjectKey:   SubjectKey(snapshot.BootID, snapshot.Generation),
		ContextURL:   strings.TrimSpace(contextURL),
		AssertedAt:   snapshot.AssertedAt,
	}
	facts.Explainer = decisionPage(facts, snapshot, deadline)
	return facts
}

func technicalDetails(snapshot decisionSnapshot, deadline time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Verdict: %s (%s).\n", snapshot.Level, snapshot.Reason)
	fmt.Fprintf(&b, "Unreclaimable slab: %d bytes (%s); share of used memory: %.2f%%.\n", snapshot.UnreclaimableBytes, humanBytes(snapshot.UnreclaimableBytes), snapshot.SharePercent)
	fmt.Fprintf(&b, "Used memory: %d bytes (%s).\n", snapshot.UsedBytes, humanBytes(snapshot.UsedBytes))
	fmt.Fprintf(&b, "Baseline: %d bytes (%s) at the first observation of boot %s.\n", snapshot.BaselineBytes, humanBytes(snapshot.BaselineBytes), snapshot.BootID)
	if snapshot.GrowthRateKnown {
		fmt.Fprintf(&b, "Growth since baseline: %d bytes (%s), %d bytes/day.\n", snapshot.GrowthBytes, humanBytes(absBytes(snapshot.GrowthBytes)), snapshot.GrowthBytesPerDay)
	} else {
		fmt.Fprintf(&b, "Growth since baseline: not yet rateable; the first hour of a boot is too short to extrapolate.\n")
	}
	fmt.Fprintf(&b, "Fingerprint: %s; boot: %s; generation: %d.\n", snapshot.Fingerprint, snapshot.BootID, snapshot.Generation)
	if snapshot.BlastRadius != "" {
		fmt.Fprintf(&b, "Blast radius at raise time: %s.\n", snapshot.BlastRadius)
	} else {
		fmt.Fprintf(&b, "Blast radius was not measured; no session or run count was cheaply available.\n")
	}
	fmt.Fprintf(&b, "The request closes at %s if unanswered. Nothing is rebooted by this request.\n", deadline.UTC().Format(time.RFC3339))
	return b.String()
}

func decisionPage(facts operatordecision.Facts, snapshot decisionSnapshot, deadline time.Time) string {
	page := operatordecision.NewPage("Kernel memory cannot be reclaimed")
	page.Lead(fmt.Sprintf("This host holds %s of unreclaimable kernel memory, %.1f%% of the memory in use. The kernel will not give it back on its own.",
		humanBytes(snapshot.UnreclaimableBytes), snapshot.SharePercent))
	rows := []operatordecision.Row{
		{Label: "Unreclaimable kernel memory", Value: humanBytes(snapshot.UnreclaimableBytes)},
		{Label: "Share of used memory", Value: fmt.Sprintf("%.1f%%", snapshot.SharePercent)},
		{Label: "Used memory", Value: humanBytes(snapshot.UsedBytes)},
		{Label: "Since this boot started", Value: growthText(snapshot)},
		{Label: "Verdict", Value: string(snapshot.Level)},
	}
	page.Facts(rows...)
	page.Section("What this means", snapshot.Reason)
	page.Callout("warning", "Nothing reboots without you:", "Approval is bound to this boot and maintenance episode. Automatic scheduling requires a host lifecycle coordinator.")
	page.Section("Your options", "").Table([]string{"Answer", "What it does"}, [][]string{
		{"Schedule in the next maintenance window", "Records an authorisation for a later executor. It has a minimum notice and expires; nothing reboots from this answer alone."},
		{"Remind me in a week", "Keeps this request closed for 7 days while still reporting the condition."},
		{"Ignore for this boot (30 days)", "Keeps this request closed until the next boot, or 30 days, whichever is sooner."},
	})
	return page.Options(facts, map[string]string{
		OptionRebootScheduled: "Records a grant. A later step may schedule the reboot in the next maintenance window; this answer does not reboot anything.",
		OptionRemindLater:     "No request for 7 days. The condition keeps being reported.",
		OptionIgnore:          "No request again this boot, and at most 30 days.",
	}).
		IfNoAnswer(fmt.Sprintf("At %s the request closes. Nothing is scheduled.", deadline.UTC().Format("15:04 MST on 2 Jan"))).
		HTML()
}

func growthText(snapshot decisionSnapshot) string {
	if !snapshot.GrowthRateKnown {
		return "not yet rateable"
	}
	if snapshot.GrowthBytes < 0 {
		return "down " + humanBytes(uint64(-snapshot.GrowthBytes))
	}
	return "up " + humanBytes(uint64(snapshot.GrowthBytes)) + fmt.Sprintf(" (%s/day)", humanBytes(uint64(snapshot.GrowthBytesPerDay)))
}

func absBytes(value int64) uint64 {
	if value < 0 {
		return uint64(-value)
	}
	return uint64(value)
}
