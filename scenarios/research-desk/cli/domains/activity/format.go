package activity

import (
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"

	"research-desk/cli/domains/render"

	apiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/agent-manager/v1/api"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/activity"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/research-desk/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

var stateWords = []string{"live", "halted", "paused", "limited", "stopped", "prepared", "unknown", "ended"}

func stateWord(s activityv1.CommissionState) string {
	return strings.ToLower(strings.TrimPrefix(s.String(), "COMMISSION_STATE_"))
}

func stateFromWord(word string) (activityv1.CommissionState, bool) {
	value, ok := activityv1.CommissionState_value["COMMISSION_STATE_"+strings.ToUpper(strings.TrimSpace(word))]
	return activityv1.CommissionState(value), ok && value != 0
}

func topicList(c *activityv1.CommissionSummary) string {
	if len(c.Topics) == 0 {
		return render.Evidence(c.TopicsEvidence)
	}
	names := make([]string, 0, len(c.Topics))
	for _, ref := range c.Topics {
		names = append(names, ref.Topic)
	}
	return strings.Join(names, ", ")
}

func stateLabel(c *activityv1.CommissionSummary) string {
	label := stateWord(c.State)
	if s := c.GetHistoricalSettlement(); s != nil && s.GetStatus() != "" {
		label += " (settled " + s.GetStatus() + ")"
	}
	if c.Stalled {
		label += " (stalled)"
	}
	if h := c.Halt; h != nil {
		label += " (" + h.ErrorClass + ")"
	}
	return label
}

// haltLine says what the desk's recovery does about a halt: the next
// automatic resume, or the escalation to the steward.
func haltLine(h *activityv1.TurnHalt) string {
	line := ""
	if h.RecoveryAction == "resume" {
		line = fmt.Sprintf("recovery: automatic resume %d of %d at %s", h.Attempts+1, h.MaxAttempts, render.When(h.NextAttemptAt))
	} else {
		line = "recovery: the steward decides; " + h.Escalation
		if h.Escalated {
			line += " (escalation recorded in LAUNCH.json)"
		}
	}
	if h.LastOutcome != "" {
		line += " · last: " + h.LastOutcome
	}
	return line
}

// commissionLine is one commission on one line.
func commissionLine(c *activityv1.CommissionSummary) string {
	last := "-"
	if c.LastWrite.GetEvidence().GetKnown() {
		last = render.When(c.LastWrite.Value)
	}
	return fmt.Sprintf("%-40s %-18s last write %s · topics: %s", c.Id, stateLabel(c), last, topicList(c))
}

func (h *handlers) nowReport(_ cliapp.OperationContext, msg *activityv1.GetOverviewResponse) cliapp.ListReport {
	counts := make([]string, 0, len(msg.StateCounts))
	for _, sc := range msg.StateCounts {
		counts = append(counts, fmt.Sprintf("%d %s", sc.Count, stateWord(sc.State)))
	}
	report := cliapp.ListReport{
		Summary: []string{
			"Commissions: " + strings.Join(counts, ", ") + ".",
			"Research home: " + msg.ResearchHome + " (read " + render.When(msg.GeneratedAt) + ")",
		},
		ResultsHeading: "Manager windows, waiting answers and overlaps",
		RetrievalHints: []string{"`commission <id>` — one commission with its evidence", "`commissions --state <state>` — every commission in a state"},
	}
	for _, c := range msg.Running {
		report.Results = append(report.Results, commissionLine(c), "    "+c.StateRule+" · claim: "+render.Text(c.Claim))
		if c.Halt != nil {
			report.Results = append(report.Results, "    "+haltLine(c.Halt))
		}
		for _, flag := range c.Flags {
			report.Results = append(report.Results, "    FLAG "+flag)
		}
	}
	for _, w := range msg.AnswersWaiting {
		report.Results = append(report.Results, fmt.Sprintf("ANSWERED, waiting %s: %s = %s (%s)%s", render.When(w.AnsweredAt), w.ItemId, orDash(w.Answer), w.Owner, answerNote(w)))
	}
	for _, o := range msg.OpenOverlaps {
		report.Results = append(report.Results, fmt.Sprintf("open on the same topic now, %s: %s", o.Topic, strings.Join(o.CommissionIds, ", ")))
	}
	report.Results = append(report.Results, render.Unreadable(msg.Unreadable)...)
	for _, lens := range msg.Lenses {
		switch {
		case lens.Name == "web-console access":
			report.Summary = append(report.Summary, lens.Reason)
		case lens.Name == "courier":
			report.Summary = append(report.Summary, "Courier: "+lens.Reason)
		case !lens.Available && lens.Command != "":
			report.Results = append(report.Results, fmt.Sprintf("lens %s unavailable: %s (next: %s)", lens.Name, lens.Reason, lens.Command))
		case !lens.Available:
			report.Results = append(report.Results, fmt.Sprintf("lens %s unavailable: %s", lens.Name, lens.Reason))
		}
	}
	return report
}

func (h *handlers) commissionsReport(_ cliapp.OperationContext, msg *activityv1.ListCommissionsResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d commission(s), newest last write first.", len(msg.Commissions))},
		ResultsHeading: "Commissions",
		ListShaped:     true,
		ResultCount:    len(msg.Commissions),
		RetrievalHints: []string{"`commission <id>` — sources, sessions and read sets"},
	}
	for _, c := range msg.Commissions {
		report.Results = append(report.Results, commissionLine(c))
		for _, flag := range c.Flags {
			report.Results = append(report.Results, "    FLAG "+flag)
		}
	}
	return report
}

func (h *handlers) commissionReport(_ cliapp.OperationContext, msg *activityv1.GetCommissionResponse) cliapp.ListReport {
	c := msg.Commission
	lines := []string{
		"title:          " + render.Text(c.Title),
		"folder:         " + c.Folder,
		"state:          " + stateLabel(c) + " — " + c.StateRule,
	}
	if m := c.ObservedManager; m != nil {
		lines = append(lines, "observed run:   "+m.RunId, "engine session: "+m.SessionId)
	}
	if h := c.Halt; h != nil {
		lines = append(lines,
			"halted by:      "+h.Message,
			"  error class:  "+h.ErrorClass+" — "+h.Meaning+" (rule "+orDash(h.Rule)+", codex_error_info "+orDash(h.CodexErrorInfo)+")",
			"  "+haltLine(h),
			"  read from:    "+h.Source+" at "+render.When(h.At),
		)
	}
	for _, flag := range c.Flags {
		lines = append(lines, "FLAG:           "+flag)
	}
	for _, e := range c.StateEvidence {
		lines = append(lines, "  evidence:     "+render.Evidence(e))
	}
	lines = append(lines,
		"claim:          "+render.Text(c.Claim),
		"started:        "+render.Time(c.Started),
		"allowance end:  "+render.Time(c.AllowanceEnd),
		"last write:     "+render.Time(c.LastWrite),
	)
	if c.LaunchedBy != "" {
		lines = append(lines, "launched by:    "+c.LaunchedBy)
	}
	if len(c.Topics) == 0 {
		lines = append(lines, "topics:         "+render.Evidence(c.TopicsEvidence))
	}
	for _, ref := range c.Topics {
		lines = append(lines, fmt.Sprintf("topic:          %s  (%s: %s)", ref.Topic, ref.Basis, ref.Source))
	}
	for _, m := range msg.Matches {
		kind := strings.ToLower(strings.TrimPrefix(m.Kind.String(), "MATCH_KIND_"))
		window := "window closed"
		if m.WindowOpen {
			window = "window open"
		}
		goal := m.GoalStatus
		if goal == "" {
			goal = "no goal row"
		}
		lines = append(lines, fmt.Sprintf("session:        %s %s %s thread %s · goal %s · %s · %s  [%s]", kind, m.Basis, m.WebConsoleSessionId, m.ThreadId, goal, window, render.When(m.At), m.Source))
	}
	if len(msg.Matches) == 0 {
		lines = append(lines, "session:        none names this commission")
	}
	for _, run := range msg.Runs {
		checkpoint := "no CHECKPOINT.md"
		if run.Checkpoint != nil {
			checkpoint = fmt.Sprintf("CHECKPOINT.md %s", render.When(run.Checkpoint.Modified))
		}
		lines = append(lines, fmt.Sprintf("run folder:     %s · %s", run.Path, checkpoint))
	}
	lines = append(lines, "ceilings:       "+render.Evidence(msg.Ceilings))
	for _, set := range msg.ReadSets {
		lines = append(lines, fmt.Sprintf("read set:       %s %d bytes, about %d tokens, %d file(s)", set.Role, set.Bytes, set.EstimatedTokens, len(set.Files)))
		for _, flag := range set.Flags {
			lines = append(lines, "  flag:         "+flag)
		}
	}
	lines = append(lines, "steering:       "+render.Flag(msg.Steering, "the charter tells the scheduler to read OPERATOR.md", "not enabled; direction will not be read until `enable-steering "+c.Id+"`"))
	lines = append(lines, "decisions:      "+render.Flag(msg.Decisions, "the charter leaves delivery to the desk", "its scheduler delivers needs-you items itself; the courier waits two hours for `Delivered:`"))
	for _, e := range msg.OperatorEntries {
		lines = append(lines, "operator:       "+render.Entry(e))
	}
	for _, u := range msg.OperatorUnparsedHeadings {
		lines = append(lines, fmt.Sprintf("operator:       OPERATOR.md line %d is not an entry heading, so its entry is not shown: %s", u.Line, u.Text))
	}
	for _, e := range msg.RecordErrors {
		lines = append(lines, "record error:   "+e)
	}
	lines = append(lines, render.Unreadable(msg.Unreadable)...)
	for _, f := range msg.Files {
		lines = append(lines, fmt.Sprintf("file:           %-24s %8d bytes  %s", f.Name, f.Bytes, render.When(f.Modified)))
	}
	return cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("Commission %s is %s.", c.Id, stateLabel(c))},
		ResultsHeading: "Evidence",
		Results:        lines,
	}
}

func (h *handlers) topicsReport(_ cliapp.OperationContext, msg *activityv1.ListTopicsResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d topic(s), newest research write (run folders) first.", len(msg.Topics))},
		ResultsHeading: "Topics",
		ListShaped:     true,
		ResultCount:    len(msg.Topics),
	}
	for _, t := range msg.Topics {
		last := researchWrite(t.LastResearchWrite)
		check := render.Evidence(t.MissionCheck.GetEvidence())
		if mc := t.MissionCheck; mc.GetEvidence().GetKnown() {
			check = fmt.Sprintf("%s · %d open, %d active, %d landed", mc.Mode, mc.Open, mc.Active, mc.Landed)
			if len(mc.Errors) > 0 {
				check += fmt.Sprintf(" · %d mission error(s)", len(mc.Errors))
			}
		}
		running := ""
		for _, group := range []struct {
			word string
			ids  []string
		}{{"live", t.LiveCommissionIds}, {"paused", t.PausedCommissionIds}, {"limited", t.LimitedCommissionIds}, {"halted", t.HaltedCommissionIds}} {
			if len(group.ids) > 0 {
				running += " · " + group.word + ": " + strings.Join(group.ids, ", ")
			}
		}
		report.Results = append(report.Results, fmt.Sprintf("%-40s research written %s · %d commission(s)%s", t.Topic, last, len(t.CommissionIds), running), "    mission: "+check)
		if m := t.Mission; m != nil {
			report.Results = append(report.Results, "    mission edited "+render.When(m.Modified)+" · "+m.Path)
		}
		if workspace := t.WorkspaceFiles; workspace != nil {
			for _, optional := range []struct {
				name string
				file *sharedv1.FileFact
				fact *sharedv1.Evidence
			}{{"current view", workspace.CurrentView.GetFile(), workspace.CurrentView.GetEvidence()}, {"tools", workspace.Tools.GetFile(), workspace.Tools.GetEvidence()}} {
				if optional.file != nil {
					report.Results = append(report.Results, "    "+optional.name+": "+optional.file.Path)
				} else if optional.fact != nil && !optional.fact.Known {
					report.Results = append(report.Results, "    "+optional.name+" unknown: "+optional.fact.Reason)
				}
			}
			for _, file := range workspace.FeedbackFiles {
				report.Results = append(report.Results, "    feedback: "+file.Path)
			}
			if workspace.FeedbackTruncated {
				report.Results = append(report.Results, "    feedback: listing is partial")
			}
			if workspace.FeedbackEvidence != nil && !workspace.FeedbackEvidence.Known && workspace.FeedbackEvidence.Reason != "" {
				report.Results = append(report.Results, "    feedback unknown: "+workspace.FeedbackEvidence.Reason)
			}
			report.Results = append(report.Results, capabilityLines(workspace.Capabilities, workspace.CapabilitiesEvidence)...)
		}
		if r := t.LastReview; r != nil {
			report.Results = append(report.Results, "    reviewed "+render.When(r.GetFile().GetModified())+" in "+r.ReviewId+" · "+r.GetFile().GetPath())
		}
	}
	if home := capabilityLines(msg.HomeCapabilities, msg.HomeCapabilitiesEvidence); len(home) > 0 {
		report.Results = append(append(report.Results, "research home (manager)"), home...)
	}
	return report
}

// capabilityLines lists research skills and programs by the prefix id that
// Prompt Manager and Program Runtime resolve, with what stops each resolving.
func capabilityLines(items []*activityv1.ResearchCapability, fact *sharedv1.Evidence) []string {
	var lines []string
	if fact != nil && !fact.Known && fact.Reason != "" {
		lines = append(lines, "    skills and programs unknown: "+fact.Reason)
	}
	for _, item := range items {
		kind := "skill"
		if item.Kind == activityv1.CapabilityKind_CAPABILITY_KIND_PROGRAM {
			kind = "program"
		}
		lines = append(lines, fmt.Sprintf("    %s %s · %s", kind, item.Id, item.Path))
		for _, problem := range item.Problems {
			lines = append(lines, "      problem: "+problem)
		}
	}
	return lines
}

func (h *handlers) changesReport(_ cliapp.OperationContext, msg *activityv1.GetChangesResponse) cliapp.ListReport {
	report := cliapp.ListReport{Summary: []string{"Since " + render.When(msg.Since) + ": " + msg.Baseline + "."}, ResultsHeading: "Changes"}
	for _, l := range msg.Ledger {
		cut := ""
		if l.Truncated {
			cut = " (cut at 16 KiB)"
		}
		if l.FromDatedHeadings {
			report.Results = append(report.Results, fmt.Sprintf("ledger %s: %d bytes under headings dated after then%s", l.Path, len(l.Text), cut))
			continue
		}
		report.Results = append(report.Results, fmt.Sprintf("ledger %s: %d new bytes%s", l.Path, len(l.Text), cut))
	}
	for _, line := range msg.ShowcaseLines {
		report.Results = append(report.Results, "showcase: "+line)
	}
	for _, s := range msg.StatusChanges {
		report.Results = append(report.Results, fmt.Sprintf("workstream %s %s: %s -> %s", s.Topic, s.Workstream, s.Before, s.After))
	}
	for _, f := range msg.Checkpoints {
		report.Results = append(report.Results, "checkpoint: "+f.Path+" "+render.When(f.Modified))
	}
	report.Results = append(report.Results, fmt.Sprintf("%d file(s) written", len(msg.Files)))
	report.Results = append(report.Results, render.Unreadable(msg.Unreadable)...)
	if msg.Truncated {
		report.Results = append(report.Results, "the file walk stopped at its cap; more files may have changed")
	}
	for _, n := range msg.NotShown {
		report.Results = append(report.Results, "not shown: "+n)
	}
	return report
}

// researchWrite says when a topic's run folders were last written, by which
// commission, and what that means when it is paused or ended.
func researchWrite(w *activityv1.ResearchWrite) string {
	at := w.GetAt()
	if !at.GetEvidence().GetKnown() {
		return render.Evidence(at.GetEvidence())
	}
	out := render.When(at.GetValue())
	if w.GetCommissionId() != "" {
		out += " by " + w.GetCommissionId()
	}
	if w.GetNote() != "" {
		out += " (" + w.GetNote() + ")"
	}
	return out
}

func orDash(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

// answerNote says what starts the executor, or that a live window will drain the entry.
func answerNote(w *activityv1.AnswerWaiting) string {
	if w.LiveWindowReads {
		return "; a live window reads it at its next review"
	}
	if w.ItemId == "" || w.Owner == "" {
		return "; inspect the inbox for the missing decision ID or owner"
	}
	return "; preview executor instructions with needs_you.py spawn " + w.ItemId + " --level " + w.Owner
}

func (h *handlers) runTreeReport(_ cliapp.OperationContext, msg *activityv1.GetCommissionRunTreeResponse) cliapp.ListReport {
	resolution := strings.ToLower(strings.TrimPrefix(msg.GetBindingState().String(), "COMMISSION_RUN_BINDING_STATE_"))
	readState := strings.ToLower(strings.TrimPrefix(msg.GetTreeReadState().String(), "COMMISSION_RUN_TREE_READ_STATE_"))
	lines := []string{
		"commission: " + msg.GetCommissionId(),
		"root binding: " + resolution,
		"tree read: " + readState,
	}
	var rows []string
	if msg.GetRootRunId() != "" {
		lines = append(lines, "root run: "+msg.GetRootRunId())
	}
	if msg.GetCandidateCount() > 0 {
		lines = append(lines, fmt.Sprintf("root candidates: %d", msg.GetCandidateCount()))
	}
	if msg.GetReason() != "" {
		lines = append(lines, "reason: "+msg.GetReason())
	}
	if msg.GetObservedAt() != nil {
		lines = append(lines, "observed at: "+render.When(msg.GetObservedAt()))
	}
	count := 0
	if tree := msg.GetTree(); tree != nil {
		lines = append(lines, fmt.Sprintf("tree: %d run(s), max child depth %d, truncated=%t", tree.GetNodeCount(), tree.GetMaxChildDepth(), tree.GetTruncated()))
		lines = append(lines, "usage_mode is the model/provider usage profile; supervisor mode is retained in Research Desk decisions.")
		appendRunTreeNodes(&rows, tree.GetRoot(), 0)
		count = len(rows)
	}
	return cliapp.ListReport{Summary: lines, ResultsHeading: "Run hierarchy", Results: rows, ListShaped: true, ResultCount: count}
}

func (h *handlers) supervisionHierarchyReport(_ cliapp.OperationContext, msg *activityv1.GetCommissionSupervisionHierarchyResponse) cliapp.ListReport {
	lines := []string{
		"commission: " + msg.GetCommissionId(),
		"root binding: " + strings.ToLower(strings.TrimPrefix(msg.GetBindingState().String(), "COMMISSION_RUN_BINDING_STATE_")),
		"tree read: " + strings.ToLower(strings.TrimPrefix(msg.GetTreeReadState().String(), "COMMISSION_RUN_TREE_READ_STATE_")),
	}
	if msg.GetRootRunId() != "" {
		lines = append(lines, "manager run: "+msg.GetRootRunId())
	}
	if tree := msg.GetTree(); tree == nil {
		lines = append(lines, "tree completeness: unknown")
	} else {
		completeness := "complete"
		if tree.GetTruncated() {
			completeness = "incomplete"
		}
		lines = append(lines, fmt.Sprintf("tree completeness: %s (%d runs, truncated=%t)", completeness, tree.GetNodeCount(), tree.GetTruncated()))
	}
	if msg.GetReason() != "" {
		lines = append(lines, "reason: "+msg.GetReason())
	}
	if msg.GetObservedAt() != nil {
		lines = append(lines, "observed at: "+render.When(msg.GetObservedAt()))
	}
	var rows []string
	for _, actor := range msg.GetActors() {
		parent := actor.GetParentRunId()
		if parent == "" {
			parent = "(commission root)"
		}
		rows = append(rows, fmt.Sprintf("actor %s | parent %s | actor home %s | retained episode count %d%s",
			valueOrUnknown(actor.GetActorRunId()), parent,
			valueOrUnknown(actor.GetActorHomeReadState()), len(actor.GetEpisodes()), reasonSuffix(actor.GetReason())))
		for _, episode := range actor.GetEpisodes() {
			row := fmt.Sprintf("  episode %s | Research Desk role %s | subject %s | subject run %s (%s) | supervisor mode %s | status %s",
				valueOrUnknown(episode.GetEpisode()), valueOrUnknown(episode.GetRole()), valueOrUnknown(episode.GetSubject()),
				valueOrUnknown(episode.GetSubjectRunId()), strings.ToLower(strings.TrimPrefix(episode.GetSubjectBindingState().String(), "SUPERVISION_SUBJECT_BINDING_STATE_")),
				valueOrUnknown(episode.GetMode()), valueOrUnknown(episode.GetStatus()))
			rows = append(rows, row)
			if episode.GetFrom() == nil || episode.GetTo() == nil || !episode.GetFrom().AsTime().Before(episode.GetTo().AsTime()) {
				rows = append(rows, "    episode wall interval: unknown")
			} else {
				wall := episode.GetTo().AsTime().Sub(episode.GetFrom().AsTime())
				rows = append(rows, fmt.Sprintf("    episode wall interval: [%s, %s) = %s",
					formatUTCWindowBound(episode.GetFrom()), formatUTCWindowBound(episode.GetTo()), wall.Round(time.Second)))
			}
			dwell := episode.GetModeDwell()
			if dwell == nil || dwell.GetState() != "available" {
				rows = append(rows, "    mode dwell: unknown"+reasonSuffix(dwell.GetReason()))
			} else {
				rows = append(rows, fmt.Sprintf("    cumulative mode dwell: %d seconds across %d episode(s) (allocation %s, remaining %s, allocation state %s)",
					dwell.GetElapsedSeconds(), dwell.GetEpisodeCount(), optionalInt64(dwell.AllocationSeconds), optionalInt64(dwell.RemainingSeconds), valueOrUnknown(dwell.GetAllocationState())))
			}
			root := episode.GetTree().GetRoot()
			if root == nil {
				rows = append(rows, "    Agent Manager effort: unknown"+reasonSuffix(episode.GetReason()))
			} else {
				rows = append(rows, "    Agent Manager effort: "+formatEffortMillis(root.EffortActiveMs, root.GetEffortCoverage())+
					"; coverage="+unknownLabel(root.GetEffortCoverage())+" freshness="+unknownLabel(root.GetEffortFreshness()))
			}
			if subject := episode.GetSubjectNode(); subject != nil {
				rows = append(rows, "    direct child Agent Manager effort: "+formatEffortMillis(subject.EffortActiveMs, subject.GetEffortCoverage())+
					"; coverage="+unknownLabel(subject.GetEffortCoverage())+" freshness="+unknownLabel(subject.GetEffortFreshness()))
			}
		}
	}
	return cliapp.ListReport{Summary: lines, ResultsHeading: "Commission supervision hierarchy", Results: rows, ListShaped: true, ResultCount: len(rows)}
}

func reasonSuffix(reason string) string {
	if reason == "" {
		return ""
	}
	return " (" + reason + ")"
}

func optionalInt64(value *int64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("%d seconds", *value)
}

func (h *handlers) runTreeEffortWindowReport(_ cliapp.OperationContext, msg *activityv1.GetCommissionRunTreeEffortWindowResponse) cliapp.ListReport {
	resolution := strings.ToLower(strings.TrimPrefix(msg.GetBindingState().String(), "COMMISSION_RUN_BINDING_STATE_"))
	readState := strings.ToLower(strings.TrimPrefix(msg.GetTreeReadState().String(), "COMMISSION_RUN_TREE_READ_STATE_"))
	lines := []string{
		"commission: " + msg.GetCommissionId(),
		"root binding: " + resolution,
		"tree read: " + readState,
		"window: [" + formatUTCWindowBound(msg.GetFrom()) + ", " + formatUTCWindowBound(msg.GetTo()) + ")",
	}
	if msg.GetRootRunId() != "" {
		lines = append(lines, "root run: "+msg.GetRootRunId())
	}
	if msg.GetCandidateCount() > 0 {
		lines = append(lines, fmt.Sprintf("root candidates: %d", msg.GetCandidateCount()))
	}
	if msg.GetReason() != "" {
		lines = append(lines, "reason: "+msg.GetReason())
	}
	if msg.GetObservedAt() != nil {
		lines = append(lines, "observed at: "+render.When(msg.GetObservedAt()))
	}
	var rows []string
	if tree := msg.GetTree(); tree != nil {
		lines = append(lines, fmt.Sprintf("tree: %d run(s), max child depth %d, truncated=%t", tree.GetNodeCount(), tree.GetMaxChildDepth(), tree.GetTruncated()))
		lines = append(lines, "aggregate active effort: "+formatEffortMillis(tree.EffortActiveMs, tree.GetEffortCoverage())+"; coverage="+unknownLabel(tree.GetEffortCoverage())+" freshness="+unknownLabel(tree.GetEffortFreshness()))
		if tree.GetEffortReason() != "" {
			lines = append(lines, "effort reason: "+tree.GetEffortReason())
		}
		lines = append(lines, "usage_mode is the model/provider usage profile; supervisor mode and episode attribution are not provided by this runtime read.")
		appendEffortTreeNodes(&rows, tree.GetRoot(), 0)
	}
	return cliapp.ListReport{Summary: lines, ResultsHeading: "Run hierarchy effort", Results: rows, ListShaped: true, ResultCount: len(rows)}
}

func (h *handlers) supervisionEpisodeEffortReport(ctx cliapp.OperationContext, msg *activityv1.GetSupervisionEpisodeManagerEffortWindowResponse) cliapp.ListReport {
	resolution := strings.ToLower(strings.TrimPrefix(msg.GetBindingState().String(), "COMMISSION_RUN_BINDING_STATE_"))
	readState := strings.ToLower(strings.TrimPrefix(msg.GetTreeReadState().String(), "COMMISSION_RUN_TREE_READ_STATE_"))
	actorHomeSelector := ctx.Flag("actor-run-id")
	if actorHomeSelector == "" {
		actorHomeSelector = "commission root"
	}
	lines := []string{
		"commission: " + msg.GetCommissionId(),
		"actor home selector: " + actorHomeSelector,
		"episode: " + msg.GetEpisode(),
		"subject: " + msg.GetSubject(),
		"role: " + msg.GetRole(),
		"supervisor mode: " + msg.GetMode(),
		"episode status: " + msg.GetStatus(),
		"manager root binding: " + resolution,
		"actor binding: " + strings.ToLower(strings.TrimPrefix(msg.GetActorBindingState().String(), "SUPERVISION_ACTOR_BINDING_STATE_")),
		"tree read: " + readState,
		"subject run binding: " + strings.ToLower(strings.TrimPrefix(msg.GetSubjectBindingState().String(), "SUPERVISION_SUBJECT_BINDING_STATE_")),
		"window: [" + formatUTCWindowBound(msg.GetFrom()) + ", " + formatUTCWindowBound(msg.GetTo()) + ")",
	}
	if msg.GetSubjectRunId() != "" {
		lines = append(lines, "subject run: "+msg.GetSubjectRunId())
	}
	if msg.GetManagerRunId() != "" {
		lines = append(lines, "manager run: "+msg.GetManagerRunId())
	}
	if msg.GetActorRunId() != "" {
		lines = append(lines, "actor run: "+msg.GetActorRunId())
	}
	if msg.GetCandidateCount() > 0 {
		lines = append(lines, fmt.Sprintf("root candidates: %d", msg.GetCandidateCount()))
	}
	if msg.GetReason() != "" {
		lines = append(lines, "reason: "+msg.GetReason())
	}
	if msg.GetObservedAt() != nil {
		lines = append(lines, "observed at: "+render.When(msg.GetObservedAt()))
	}
	lines = appendModeDwellSummary(lines, msg.GetModeDwell())
	var rows []string
	if tree := msg.GetTree(); tree != nil {
		root := tree.GetRoot()
		if root != nil {
			lines = append(lines, "actor active effort: "+formatEffortMillis(root.EffortActiveMs, root.GetEffortCoverage())+
				"; coverage="+unknownLabel(root.GetEffortCoverage())+" freshness="+unknownLabel(root.GetEffortFreshness()))
			if root.GetEffortReason() != "" {
				lines = append(lines, "actor effort reason: "+root.GetEffortReason())
			}
		}
		lines = append(lines, "Descendant effort is shown as context; it is not attributed to the acting supervisor or the episode mode.")
		if subject := msg.GetSubjectNode(); subject != nil {
			lines = append(lines, "direct report active effort: "+formatEffortMillis(subject.EffortActiveMs, subject.GetEffortCoverage())+
				"; coverage="+unknownLabel(subject.GetEffortCoverage())+" freshness="+unknownLabel(subject.GetEffortFreshness()))
			if subject.GetEffortReason() != "" {
				lines = append(lines, "direct report effort reason: "+subject.GetEffortReason())
			}
		}
		appendEffortTreeNodes(&rows, root, 0)
	}
	return cliapp.ListReport{Summary: lines, ResultsHeading: "Episode run hierarchy", Results: rows, ListShaped: true, ResultCount: len(rows)}
}

func appendModeDwellSummary(lines []string, dwell *activityv1.SupervisionModeDwell) []string {
	if dwell == nil {
		return append(lines, "cumulative mode dwell: unknown (not reported)")
	}
	state := valueOrUnknown(dwell.GetState())
	lines = append(lines, "cumulative mode dwell: state="+state)
	if dwell.GetGoal() != "" {
		lines = append(lines, "cumulative mode dwell goal: "+dwell.GetGoal())
	}
	if dwell.GetMode() != "" {
		lines = append(lines, "cumulative mode dwell mode: "+dwell.GetMode())
	}
	if state == "available" {
		lines = append(lines,
			"cumulative mode dwell elapsed: "+formatDwellSeconds(dwell.GetElapsedSeconds()),
			fmt.Sprintf("cumulative mode dwell episodes: %d", dwell.GetEpisodeCount()),
			"cumulative mode dwell fallback: "+optionalBoolLabel(dwell.FallbackUsed),
			"cumulative mode dwell overdue: "+boolLabel(dwell.GetOverdue()),
		)
	} else {
		lines = append(lines,
			"cumulative mode dwell elapsed: unknown",
			"cumulative mode dwell episodes: unknown",
			"cumulative mode dwell fallback: "+optionalBoolLabel(dwell.FallbackUsed),
			"cumulative mode dwell overdue: unknown",
		)
	}
	lines = append(lines,
		"cumulative mode dwell allocation: "+optionalDwellSeconds(dwell.AllocationSeconds),
		"cumulative mode dwell remaining: "+optionalDwellSeconds(dwell.RemainingSeconds),
		"cumulative mode dwell allocation state: "+valueOrUnknown(dwell.GetAllocationState()),
	)
	if dwell.GetReason() != "" {
		lines = append(lines, "cumulative mode dwell reason: "+dwell.GetReason())
	}
	if state == "available" && dwell.OverrunSeconds != nil {
		lines = append(lines, "cumulative mode dwell overrun: "+formatDwellSeconds(dwell.GetOverrunSeconds()))
	}
	return lines
}

func valueOrUnknown(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}

func optionalDwellSeconds(value *int64) string {
	if value == nil {
		return "unknown"
	}
	return formatDwellSeconds(*value)
}

func optionalBoolLabel(value *bool) string {
	if value == nil {
		return "unknown"
	}
	return boolLabel(*value)
}

func boolLabel(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func formatDwellSeconds(seconds int64) string {
	return (time.Duration(seconds) * time.Second).String()
}

func formatUTCWindowBound(ts *timestamppb.Timestamp) string {
	if ts == nil || ts.CheckValid() != nil {
		return "unknown"
	}
	return ts.AsTime().UTC().Format(time.RFC3339)
}

func appendEffortTreeNodes(lines *[]string, node *apiv1.RunTreeNode, depth int) {
	if node == nil {
		return
	}
	goal := node.GetGoalId()
	if !node.GetGoalIdentityKnown() || goal == "" {
		goal = "unknown"
	}
	usage := node.GetUsageModeId()
	if usage == "" || node.GetUsageModeSource() == "unknown" {
		usage = "unknown"
	} else {
		usage += "(" + node.GetUsageModeSource() + ":" + node.GetUsageModeRelation() + ")"
	}
	line := fmt.Sprintf("%s%s goal_id=%s usage_mode=%s active_effort=%s freshness=%s coverage=%s",
		strings.Repeat("  ", depth), node.GetRunId(), goal, usage,
		formatEffortMillis(node.EffortActiveMs, node.GetEffortCoverage()), unknownLabel(node.GetEffortFreshness()), unknownLabel(node.GetEffortCoverage()))
	if node.GetEffortReason() != "" {
		line += " (" + node.GetEffortReason() + ")"
	}
	*lines = append(*lines, line)
	for _, child := range node.GetChildren() {
		appendEffortTreeNodes(lines, child, depth+1)
	}
}

func formatEffortMillis(value *int64, coverage string) string {
	if value == nil || coverage == "" || coverage == "unknown" {
		return "unknown"
	}
	suffix := ""
	if coverage == "partial" {
		suffix = "+"
	}
	return (time.Duration(*value) * time.Millisecond).String() + suffix
}

func appendRunTreeNodes(lines *[]string, node *apiv1.RunTreeNode, depth int) {
	if node == nil {
		return
	}
	goal := node.GetGoalId()
	if !node.GetGoalIdentityKnown() || goal == "" {
		goal = "unknown"
	}
	usage := node.GetUsageModeId()
	if usage == "" || node.GetUsageModeSource() == "unknown" {
		usage = "unknown"
	} else {
		usage += "(" + node.GetUsageModeSource() + ":" + node.GetUsageModeRelation() + ")"
	}
	line := fmt.Sprintf("%s%s goal_id=%s usage_mode=%s active=%s wall=%s ledger=%s/%s",
		strings.Repeat("  ", depth), node.GetRunId(), goal, usage,
		formatRunMillis(node.ActiveMs, node.GetMeasurementCoverage()), formatRunMillis(node.WallMs, node.GetMeasurementCoverage()),
		unknownLabel(node.GetLedgerFreshness()), unknownLabel(node.GetMeasurementCoverage()))
	if node.GetMeasurementReason() != "" {
		line += " (" + node.GetMeasurementReason() + ")"
	}
	*lines = append(*lines, line)
	for _, child := range node.GetChildren() {
		appendRunTreeNodes(lines, child, depth+1)
	}
}

func formatRunMillis(value *int64, coverage string) string {
	if value == nil || coverage == "" || coverage == "unknown" {
		return "unknown"
	}
	suffix := ""
	if coverage == "partial" {
		suffix = "+"
	}
	return (time.Duration(*value) * time.Millisecond).String() + suffix
}

func unknownLabel(value string) string {
	if value == "" {
		return "unknown"
	}
	return value
}

func (h *handlers) childResultReport(_ cliapp.OperationContext, m *activityv1.GetManagedChildResultResponse) cliapp.ListReport {
	state := func(s activityv1.ChildEvidenceState) string {
		if s == activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_UNSPECIFIED {
			return "unknown"
		}
		return strings.ToLower(strings.TrimPrefix(s.String(), "CHILD_EVIDENCE_STATE_"))
	}
	valid := "unknown"
	if m.ReportValid != nil {
		valid = fmt.Sprint(*m.ReportValid)
	}
	report := cliapp.ListReport{Summary: []string{
		fmt.Sprintf("Commission %s · child %s · contract %s", m.CommissionId, m.ChildRunId, m.ContractId),
		fmt.Sprintf("lineage=%s binding=%s result=%s report_valid=%s", state(m.LineageState), state(m.BindingState), state(m.ResultState), valid),
		fmt.Sprintf("gates=%s artifacts=%s conformance=%s", state(m.GateEvidenceState), state(m.ArtifactEvidenceState), state(m.ConformanceState)),
	}, ResultsHeading: "Independent outcomes and evidence gaps"}
	for _, gate := range m.GateReceiptVerifications {
		report.Results = append(report.Results, strings.TrimSpace(fmt.Sprintf("check=%s target=%q evidence=%s result=%s %s",
			gate.CheckId, gate.Target, state(gate.State), unknownLabel(gate.Result), gate.Reason)))
	}
	for _, artifact := range m.ArtifactVerifications {
		if artifact.State != activityv1.ChildEvidenceState_CHILD_EVIDENCE_STATE_VERIFIED {
			report.Results = append(report.Results, strings.TrimSpace(fmt.Sprintf("artifact=%s evidence=%s %s",
				artifact.Ref, state(artifact.State), artifact.Reason)))
		}
	}
	for _, v := range m.DimensionEvidenceVerifications {
		report.Results = append(report.Results, strings.TrimSpace(fmt.Sprintf("%s evidence=%s landing=%s %s", v.DimensionId, state(v.State), orDash(v.LandingResult), v.Reason)))
	}
	report.Results = append(report.Results, m.Reasons...)
	return report
}
