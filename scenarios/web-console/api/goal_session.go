package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"web-console/backends/codex"
	"web-console/internal/backend"
	"web-console/internal/sessionstore"
	"web-console/session"
	"web-console/terminal"
)

// The first harness event can arrive after the first prompt. Use the same
// launch hint as activity detection, still requiring foreground verification.
func goalSessionMetadata(m sessionstore.Metadata) sessionstore.Metadata {
	if m.AgentSessionID == "" && (m.AgentType == "" || m.AgentType == sessionstore.AgentNone) {
		m.AgentType = sessionstore.Agent(agentFromLaunchCommand(m.LaunchCommand))
	}
	return m
}

func initialGoalBinding(m sessionstore.Metadata, owner string) string {
	return goalBinding(m, owner, "")
}

func goalBinding(m sessionstore.Metadata, owner, thread string) string {
	return fmt.Sprintf("%q/%d/%q/%q/%q", m.ID, m.Created.UnixNano(), m.AgentType, owner, thread)
}

func (s *Server) goalObserve(ctx context.Context, id string) (goalObservation, error) {
	return s.goalObserveSettled(ctx, id, true)
}

func (s *Server) goalObserveSettled(ctx context.Context, id string, retryRedraw bool) (goalObservation, error) {
	var o goalObservation
	var quietAt time.Time
	var tail interface {
		InterruptedCompaction(context.Context, string) (string, error)
	}
	if !validAgentHomeID(id) || s.sessionStore == nil || s.conversations == nil {
		return o, errors.New("session or conversation history unavailable")
	}
	m, err := s.sessionStore.Get(ctx, id)
	if err != nil {
		return o, err
	}
	m = goalSessionMetadata(m)
	if m.ID != id || m.Status != sessionstore.StatusLive || m.Retired() || m.RecoveredInto != "" {
		o.Reason = "Only a live session can run a goal"
		return o, nil
	}
	if m.LaunchMode == sessionstore.LaunchModeCodexAppServer {
		states, err := s.managedCodex.ReadThreadStates(ctx, m, []string{m.NativeThreadID})
		if err != nil {
			return o, err
		}
		if len(states) != 1 || states[0].ThreadID != m.NativeThreadID || !states[0].GoalAvailable {
			return o, errors.New("Codex could not confirm the current thread goal")
		}
		st := states[0]
		o.Managed, o.Builtin = true, true
		o.Idle = st.Status == "idle" && len(st.ActiveFlags) == 0
		o.ThreadID, o.NativeOwner, o.TurnID = m.NativeThreadID, m.NativeOwner, st.ActiveTurnID
		if st.Goal != nil {
			o.NativeObjective = st.Goal.Objective
			o.NativeStatus = goalProviderStatus(st.Goal.Status)
			if o.NativeObjective == "" || o.NativeStatus == "" {
				return o, errors.New("unrecognized native goal")
			}
		}
	} else {
		supported := m.AgentType == sessionstore.AgentCodex || m.AgentType == sessionstore.AgentClaude || m.AgentType == sessionstore.AgentOpenCode
		if m.Backend != backend.Persistent || s.sessions == nil || !supported {
			o.Reason = "This session needs a connected coding harness"
			return o, nil
		}
		sess, ok := s.sessions.Get(id)
		if !ok || !goalForeground(ctx, m) {
			o.Reason = "The coding harness is no longer in the foreground"
			return o, nil
		}
		o.InputRevision = sess.InputRevision()
		o.ThreadID = m.AgentSessionID
		o.OpenCode = m.AgentType == sessionstore.AgentOpenCode
		if o.ThreadID == "" && (m.LastRolloutPath != "" || m.NativeThreadID != "") {
			return goalObservation{Reason: "Waiting for the existing conversation to reconnect."}, nil
		}
		if m.AgentType == sessionstore.AgentCodex && o.ThreadID != "" {
			home := codex.SessionHomePath(resolveSessionStateRoot(), id)
			if _, err := os.Stat(home); err != nil {
				return o, errors.New("cannot verify the session's Codex home")
			}
			o.NativeStatus, o.NativeObjective, err = goalReadCodex(ctx, home, o.ThreadID)
			if err != nil {
				return o, err
			}
		}
		o.Builtin = m.AgentType == sessionstore.AgentCodex
		o.Managed = true
		a, ok := sess.Activity()
		settled := ok && a.State == session.ActivityIdle && a.Prompt == nil && a.Confidence >= compactActivityFloor && time.Since(a.Since) >= time.Second && time.Since(a.LastOutputAt) >= time.Second
		if m.AgentType == sessionstore.AgentCodex && o.NativeStatus == "running" && goalStalledPrompt(a) {
			o.NativeStatus = "stalled"
		}
		if m.AgentType == sessionstore.AgentOpenCode && o.ThreadID == "" {
			// Before the first message there is no native status endpoint.
			// Require a settled welcome composer and no working or waiting signal.
			settled = ok && a.Prompt == nil && a.State != session.ActivityWaiting && a.State != session.ActivityWorking && time.Since(a.LastOutputAt) >= time.Second
		}
		if m.AgentType == sessionstore.AgentOpenCode && o.ThreadID != "" {
			w := s.opencodeWatcher.captureForNativeSession(o.ThreadID)
			if w == nil {
				return o, errors.New("OpenCode connection unavailable")
			}
			w.mu.Lock()
			client, claimed := w.client, w.claimed[o.ThreadID]
			w.mu.Unlock()
			if client == nil || claimed != id {
				return o, errors.New("OpenCode conversation binding changed")
			}
			states, err := client.SessionStatus(ctx)
			if err != nil {
				return o, err
			}
			st, present := states[o.ThreadID]
			tail, _ = client.(interface {
				InterruptedCompaction(context.Context, string) (string, error)
			})
			// OpenCode omits idle sessions from its busy/retry map.
			settled = ok && a.Prompt == nil && a.State != session.ActivityWaiting && (!present || st.Type == "idle") && !(a.Source == session.SourceHarnessEvent && a.State == session.ActivityWorking)
		}
		view, _ := sess.ScreenWithText(false)
		o.Idle = settled && goalEmptyComposer(view, m.AgentType)
		if o.OpenCode && !o.Idle {
			switch {
			case !ok:
				o.Reason = "Waiting for terminal activity to reconnect."
			case a.Prompt != nil || a.State == session.ActivityWaiting:
				o.Reason = "OpenCode is waiting for input. Check the terminal prompt."
			case !settled:
				o.Reason = "OpenCode still reports an active turn or retry."
			default:
				o.Reason = "Could not confirm an empty OpenCode composer. Check the terminal for an unsent draft."
			}
		}
		// A mobile keyboard resize can temporarily hide the welcome prompt.
		// Output-clock activity alone is a repaint candidate, never permission
		// to submit. Re-observe until the ordinary idle checks pass.
		if o.OpenCode && o.ThreadID == "" && !o.Idle && ok && a.Prompt == nil &&
			a.State != session.ActivityWaiting && (a.State != session.ActivityWorking || a.Source == session.SourceOutputClock) {
			if len(view.Cells) < 10 {
				o.WelcomePending = true
				o.Reason = "OpenCode's input is hidden. Dismiss the keyboard or expand the terminal and try again."
			} else if !settled {
				o.WelcomePending = true
				o.Reason = "Waiting for the OpenCode welcome screen to settle. Try again once the prompt is visible."
			}
		}
		if o.Idle && o.OpenCode && o.ThreadID != "" {
			quietAt = a.LastOutputAt.Add(time.Second)
			o.Idle = !time.Now().Before(quietAt)
			if !o.Idle {
				o.DisplayPending = true
				o.Reason = "OpenCode is idle but the terminal keeps redrawing."
			}
		}
	}
	o.InitialBinding = initialGoalBinding(m, o.NativeOwner)
	o.Binding = goalBinding(m, o.NativeOwner, o.ThreadID)
	if err := s.goalConversation(ctx, id, &o); err != nil {
		return goalObservation{}, err
	}
	if m.AgentType == sessionstore.AgentOpenCode && o.ThreadID != "" {
		eligible := o.Idle || o.DisplayPending
		s.goalOpenCodeUsage(m, &o)
		if eligible && tail != nil && !o.CreditLimited && (o.UsagePending || !o.Idle || o.OutputSequence == 0) {
			if reply, err := tail.InterruptedCompaction(ctx, o.ThreadID); err == nil && reply != "" {
				o.Idle, o.DisplayPending, o.UsagePending, o.InterruptedSummary = true, false, false, true
				o.ReplyID, o.Reason = reply, "OpenCode stopped during automatic compaction. A verified summary is required before continuing."
			}
		}
	} else if o.ThreadID != "" && o.NativeOwner == "" {
		s.compactionMgr().terminalUsage(&o, terminalGoalSession(m))
	}
	if o.ThreadID == "" && o.Sequence != 0 {
		return goalObservation{Reason: "Waiting for the existing conversation to reconnect."}, nil
	}
	// A tmux clock, resize or animated footer can repaint forever. Sample
	// native state and the empty composer twice instead of resetting a
	// silence timer for every byte of terminal output.
	if retryRedraw && o.DisplayPending {
		select {
		case <-ctx.Done():
			return goalObservation{}, ctx.Err()
		case <-time.After(min(time.Second, max(150*time.Millisecond, time.Until(quietAt)))):
		}
		next, err := s.goalObserveSettled(ctx, id, false)
		if err != nil {
			return goalObservation{}, err
		}
		return settleGoalDisplay(o, next), nil
	}
	return o, nil
}

// Bind a manual confirmation to this pane, conversation and input only.
// This fingerprint is a concurrency check, never an authorization credential.
func (o goalObservation) displayKey() string {
	return goalPromptDigest(fmt.Sprintf("%q/%d/%q/%d", o.Binding, o.Sequence, o.ReplyID, o.InputRevision))
}

func settleGoalDisplay(first, next goalObservation) goalObservation {
	if first.displayKey() != next.displayKey() {
		next.Idle, next.DisplayPending = false, false
		next.Reason = "The conversation changed while checking the terminal. Review the latest message."
	} else if next.DisplayPending && !first.UsagePending && !next.UsagePending &&
		((next.ReplyID != "" && next.OutputSequence > next.UserSequence && next.OutputSequence == next.Sequence) ||
			(first.CreditLimited && next.CreditLimited)) {
		next.Idle, next.DisplayPending, next.Reason = true, false, ""
	}
	return next
}

func (o *goalObservation) confirmDisplay(key string) bool {
	if key == "" || !o.OpenCode || o.ThreadID == "" || o.displayKey() != key {
		return false
	}
	if o.DisplayPending && !o.UsagePending {
		o.Idle, o.DisplayPending, o.Reason = true, false, ""
		o.DisplayConfirmed = true
	}
	return o.Idle
}

func (s *Server) goalConversation(ctx context.Context, id string, o *goalObservation) error {
	page := ConversationPageQuery{Limit: 64}
	for {
		state, more, err := s.conversations.repository.ListSessionPage(ctx, id, page)
		if err != nil {
			return err
		}
		for i := len(state.Events) - 1; i >= 0; i-- {
			e := state.Events[i]
			if e.ThreadID != "" {
				continue
			}
			if p := e.NativeProvenance; p != nil && o.ThreadID != "" && p.SessionID != "" && p.SessionID != o.ThreadID {
				continue
			}
			if terminalCompactionRow(e) {
				continue
			}
			if o.Sequence == 0 {
				o.Sequence = e.Sequence
			}
			switch e.Kind {
			case "tool_call":
				o.Tools++
			case "message", "":
				if e.Role == "user" {
					if p := e.NativeProvenance; p != nil && p.SessionID == o.ThreadID && o.ThreadID != "" {
						o.UserSequence = e.Sequence
						o.UserAt = e.CreatedAt
						o.UserDigest = goalPromptDigest(e.Text)
					}
					return nil
				}
				if e.Role == "assistant" && o.OutputSequence == 0 && strings.TrimSpace(e.Text) != "" {
					o.OutputSequence, o.Output = e.Sequence, e.Text
					o.ReplyAt = e.CreatedAt
					if p := e.NativeProvenance; p != nil {
						o.ReplyID = p.MessageID
						if o.TurnID == "" {
							o.TurnID = p.TurnID
						}
					}
				}
			}
		}
		if !more || len(state.Events) == 0 {
			return nil
		}
		page.BeforeSequence = state.Events[0].Sequence
	}
}

func goalProviderStatus(status string) string {
	switch status {
	case "active":
		return "running"
	case "paused":
		return "paused"
	case "blocked", "budgetLimited", "usageLimited", "budget_limited", "usage_limited", "stalled":
		return "stalled"
	case "complete":
		return "completed"
	}
	return ""
}

// Read one exact thread. A missing database is normal before the first goal.
func goalReadCodex(ctx context.Context, home, thread string) (string, string, error) {
	path := filepath.Join(home, "goals_1.sqlite")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", "", nil
	} else if err != nil {
		return "", "", err
	}
	uri := (&url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro"}).String()
	db, err := sql.Open("sqlite", uri)
	if err != nil {
		return "", "", err
	}
	defer db.Close()
	var status, objective string
	err = db.QueryRowContext(ctx, "SELECT status, objective FROM thread_goals WHERE thread_id = ?", thread).Scan(&status, &objective)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	if err != nil {
		return "", "", err
	}
	if goalProviderStatus(status) == "" || strings.TrimSpace(objective) == "" {
		return "", "", errors.New("unrecognized Codex goal")
	}
	return goalProviderStatus(status), objective, nil
}

func goalForeground(ctx context.Context, m sessionstore.Metadata) bool {
	cmd, err := tmuxPaneCurrentCommand(ctx, m.ID)
	if err != nil {
		return false
	}
	name := filepath.Base(strings.TrimSpace(string(cmd)))
	if name == string(m.AgentType) {
		return true
	}
	// npm's Codex wrapper can remain the foreground process. Require its
	// actual Codex child to belong to this pane before accepting node.
	if name == "node" && m.AgentType == sessionstore.AgentCodex {
		return goalCodexProcess(m.ID)
	}
	return false
}

func goalStalledPrompt(a session.Activity) bool {
	return a.Prompt != nil && a.Prompt.Kind == "resumable_interruption" && strings.Contains(a.Prompt.Text, "Goal stalled (/goal resume)")
}

// A wide OpenCode pane draws sidebar text on the same rows as the
// composer. Only exclude it when the box ends in a continuous lower rule
// followed by a gutter. Leave unrecognized layouts intact.
func goalOpenCodeRow(view terminal.ScreenView) []terminal.Cell {
	y := view.Cursor.Y
	row := view.Cells[y]
	if y+3 >= len(view.Cells) || len(row) < 6 || row[2].Rune != '┃' || view.Cursor.X != 5 {
		return row
	}
	border := view.Cells[y+3]
	if len(border) != len(row) || border[2].Rune != '╹' {
		return row
	}
	end := 3
	for end < len(border) && border[end].Rune == '▀' {
		end++
	}
	if end < 20 || end+2 >= len(row) {
		return row
	}
	for i := end; i < end+2; i++ {
		if (row[i].Rune != 0 && row[i].Rune != ' ') || (border[i].Rune != 0 && border[i].Rune != ' ') {
			return row
		}
	}
	return row[:end]
}

func goalEmptyComposer(view terminal.ScreenView, agent sessionstore.Agent) bool {
	y := view.Cursor.Y
	if y < 0 || y >= len(view.Cells) {
		return false
	}
	row := view.Cells[y]
	if agent == sessionstore.AgentOpenCode {
		row = goalOpenCodeRow(view)
		// OpenCode draws its prompt inside a vertical bar, without a chevron.
		var line strings.Builder
		firstText := -1
		for i, cell := range row {
			if firstText < 0 && cell.Rune != 0 && cell.Rune != '┃' && !unicode.IsSpace(cell.Rune) {
				firstText = i
			}
			if cell.Rune != 0 {
				line.WriteRune(cell.Rune)
			}
		}
		raw := strings.TrimSpace(line.String())
		text := strings.Trim(raw, " │┃▏▎")
		// OpenCode's welcome page indents the input and appends a
		// rotating example. Only accept a muted hint at the insertion point.
		x := view.Cursor.X
		if text != raw && x >= 0 && x < len(row) && row[x].Rune == 'A' &&
			(strings.HasPrefix(text, "Ask anything… \"") || strings.HasPrefix(text, "Ask for anything… \"")) &&
			strings.HasPrefix(raw, "┃") && firstText == x {
			// On narrow screens the hint ends at the four-column inset,
			// sometimes before the closing quote. Require the same muted style.
			if !strings.HasSuffix(text, "\"") && !(x == 5 && x+len([]rune(text)) == len(row)-4) {
				return false
			}
			style := row[x].SGR
			return style.Faint || (style.FG != 0 && x > 0 && style.FG != row[x-1].SGR.FG)
		}
		if text == raw || view.Cursor.X > 5 {
			return false
		}
		// A draft that starts like the placeholder is still a draft.
		return text == "" || text == "Ask anything…" || text == "Ask anything..." || text == "Ask for anything…" || text == "Ask for anything..."
	}
	state := readComposer(view.Cells[y : y+1])
	return state.Found && state.Text == "" && view.Cursor.X <= 5
}

// Only the submission path waits. Polling the goal badge stays read-only
// with respect to the terminal and never holds up a first submission.
func waitGoalWelcome(ctx context.Context, id string, initial goalObservation, observe func(context.Context, string) (goalObservation, error)) (goalObservation, error) {
	o := initial
	if !o.WelcomePending {
		return o, nil
	}
	wait, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for o.WelcomePending {
		select {
		case <-wait.Done():
			return o, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		next, err := observe(wait, id)
		if err != nil {
			return o, err
		}
		if next.Binding == "" || next.Binding != initial.Binding || next.InputRevision != initial.InputRevision || next.ThreadID != "" || next.Sequence != 0 {
			return goalObservation{}, goalInvalid("The conversation changed while OpenCode was starting. Review it before sending the goal.")
		}
		o = next
	}
	return o, nil
}

func (s *Server) goalRecheck(ctx context.Context, id string, expected goalObservation) (goalObservation, error) {
	current, err := s.goalObserve(ctx, id)
	if err == nil && expected.OpenCode && expected.ThreadID == "" {
		current, err = waitGoalWelcome(ctx, id, current, s.goalObserve)
	}
	if err != nil {
		return current, err
	}
	if current.InputRevision != expected.InputRevision || current.Binding == "" || current.Binding != expected.Binding || current.NativeStatus != expected.NativeStatus || current.NativeObjective != expected.NativeObjective {
		return current, errors.New("session or goal changed before delivery")
	}
	if expected.DisplayConfirmed && !current.confirmDisplay(expected.displayKey()) {
		return current, errors.New("OpenCode changed after display confirmation")
	}
	return current, ctx.Err()
}

func (s *Server) goalSend(ctx context.Context, id string, expected goalObservation, prompt string) error {
	if strings.TrimSpace(prompt) == "" {
		return errors.New("empty goal prompt")
	}
	o, err := s.goalRecheck(ctx, id, expected)
	if err != nil {
		return err
	}
	// Native summary completion can precede the terminal repaint. Only wait
	// before admitting input, and keep validating the original turn.
	if expected.Compact && !o.Idle {
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		for !o.Idle && o.Managed && o.Sequence == expected.Sequence && o.ReplyID == expected.ReplyID {
			select {
			case <-wait.Done():
				return wait.Err()
			case <-time.After(250 * time.Millisecond):
			}
			o, err = s.goalRecheck(wait, id, expected)
			if err != nil {
				return err
			}
		}
	}
	if !o.Managed || !o.Idle || o.Sequence != expected.Sequence || o.ReplyID != expected.ReplyID || o.NativeStatus == "running" {
		return errors.New("the conversation changed or is no longer idle")
	}
	if o.NativeOwner != "" {
		_, _, err = s.managedCodex.DeliverPrompt(ctx, id, o.NativeOwner, o.ThreadID, "", prompt)
		return err
	}
	return s.goalType(ctx, id, o, prompt, false)
}

func (s *Server) goalNative(ctx context.Context, id string, expected goalObservation, action, objective string) error {
	o, err := s.goalRecheck(ctx, id, expected)
	if err != nil {
		return err
	}
	if !o.Builtin {
		return errors.New("native goals unavailable")
	}
	status, command, origin := "active", "/goal resume", codex.GoalOriginAutomatic
	switch action {
	case "start":
		if !o.Idle || o.Sequence != expected.Sequence || strings.TrimSpace(objective) == "" || (o.NativeStatus != "" && o.NativeStatus != "completed" && o.NativeStatus != "paused") {
			return errors.New("Codex is busy or already has a goal")
		}
		command, origin = "/goal "+objective, codex.GoalOriginUserDirected
	case "stop", "pause":
		// Stop ends local supervision. Pausing the provider prevents subsequent
		// turns without claiming completion or destroying the user's history.
		status, command = "paused", "/goal pause"
	case "resume":
		if o.NativeStatus != "paused" && o.NativeStatus != "stalled" {
			return errors.New("goal is not paused or stalled")
		}
	default:
		return errors.New("unsupported goal action")
	}
	if action != "start" && (o.NativeObjective == "" || objective != o.NativeObjective || o.NativeStatus == "completed") {
		return errors.New("native goal objective changed")
	}
	if status == "paused" && o.NativeStatus == "paused" {
		return nil
	}
	if o.NativeOwner != "" {
		_, err = s.managedCodex.SetGoal(ctx, id, o.NativeOwner, o.ThreadID, objective, status, origin, nil)
		return err
	}
	if action == "start" {
		switch strings.ToLower(strings.TrimSpace(objective)) {
		case "pause", "resume", "clear", "stop", "status":
			return errors.New("objective is a reserved Codex command")
		}
	}
	if err := s.goalType(ctx, id, o, command, true); err != nil {
		return err
	}
	deadline, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		current, err := s.goalObserve(deadline, id)
		if err != nil {
			return err
		}
		if current.Binding != o.Binding && !(action == "start" && o.ThreadID == "" && current.InitialBinding == o.Binding && current.ThreadID != "") {
			return errors.New("session changed during native goal delivery")
		}
		// Reissuing an already completed objective needs a fresh active
		// observation. Its old row cannot confirm this submission.
		justCompleted := status == "active" && current.NativeStatus == "completed" && (o.NativeStatus != "completed" || o.NativeObjective != objective)
		if current.NativeObjective == objective && (current.NativeStatus == goalProviderStatus(status) || justCompleted) {
			return nil
		}
		select {
		case <-deadline.Done():
			return errors.New("Codex did not confirm the requested goal status")
		case <-time.After(250 * time.Millisecond):
		}
	}
}

func (s *Server) goalType(ctx context.Context, id string, o goalObservation, text string, command bool) error {
	if strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) >= 0 {
		return errors.New("unsafe terminal control character")
	}
	if !command && strings.HasPrefix(strings.TrimSpace(text), "/") {
		return errors.New("goal prompts cannot invoke slash commands")
	}
	m, err := s.sessionStore.Get(ctx, id)
	if err != nil {
		return err
	}
	recordedAgent := m.AgentType
	m = goalSessionMetadata(m)
	sess, ok := s.sessions.Get(id)
	if !ok || m.Status != sessionstore.StatusLive || m.Retired() || m.AgentSessionID != o.ThreadID || !goalForeground(ctx, m) {
		return errors.New("coding harness changed")
	}
	a, ok := sess.Activity()
	view, _ := sess.ScreenWithText(false)
	stalled := command && goalStalledPrompt(a)
	if !ok || (!stalled && (a.Prompt != nil || a.State == session.ActivityWaiting)) || !goalEmptyComposer(view, m.AgentType) {
		return errors.New("the harness needs input or has an unsent draft")
	}
	// Command-only launches can have no recorded agent until the first turn.
	// Capture must see the foreground-confirmed harness before that turn.
	if recordedAgent != m.AgentType {
		if err := s.sessionStore.UpdateAgentInfo(ctx, id, sessionstore.AgentInfo{AgentType: m.AgentType}); err != nil {
			return err
		}
	}
	in := session.InputText(text).WithSource("goal")
	if !command || strings.ContainsAny(text, "\n\t") {
		in = in.AsPaste()
	}
	if command && text == "/compact" && a.State != session.ActivityIdle {
		return errors.New("terminal no longer idle")
	}
	if err := sess.SendInputAtRevision(in, o.InputRevision); err != nil {
		return err
	}
	// A successful PTY write only acknowledges the paste. The UI can
	// repaint later, especially while reconnecting a detached pane.
	if err := waitGoalPaste(ctx, func() (bool, error) {
		if sess.InputRevision() != o.InputRevision+1 {
			return false, errGoalInputChanged
		}
		a, ok := sess.Activity()
		if !ok || (!goalStalledPrompt(a) && (a.Prompt != nil || a.State == session.ActivityWaiting)) {
			return false, errGoalNeedsInput
		}
		view, _ := sess.ScreenWithText(false)
		return !goalEmptyComposer(view, m.AgentType), nil
	}); err != nil {
		return err
	}
	latest, err := s.sessionStore.Get(ctx, id)
	if err != nil {
		return err
	}
	latest = goalSessionMetadata(latest)
	current, ok := s.sessions.Get(id)
	if !ok || current != sess || latest.Retired() || latest.AgentSessionID != o.ThreadID || latest.AgentType != m.AgentType || latest.Status != sessionstore.StatusLive || !goalForeground(ctx, latest) {
		return errGoalHarnessChanged
	}
	a, ok = sess.Activity()
	view, _ = sess.ScreenWithText(false)
	if !ok || (!goalStalledPrompt(a) && (a.Prompt != nil || a.State == session.ActivityWaiting)) || goalEmptyComposer(view, m.AgentType) {
		return errGoalNeedsInput
	}
	if command && text == "/compact" && (a.State == session.ActivityWorking || s.compactionMgr().drv.Composer(id).Text != "/compact") {
		return errors.New("compact command changed before submission")
	}
	return sess.SendInputAtRevision(session.InputRaw([]byte("\r")).WithSource("goal"), o.InputRevision+1)
}

func (s *Server) goalCompaction(ctx context.Context, id string, o goalObservation, request string) (string, error) {
	if request == "" {
		current, err := s.goalRecheck(ctx, id, o)
		if err != nil || !current.Idle || !current.Managed || current.Sequence != o.Sequence || current.ReplyID != o.ReplyID || current.Terminal.Transcript != o.Terminal.Transcript || current.ContextTokens != o.ContextTokens {
			return "", errors.New("session changed before compaction")
		}
	}
	if o.Terminal.Transcript != "" {
		return s.compactionMgr().terminalGoalCompaction(o, request, func() error { return s.goalType(ctx, id, o, "/compact", true) })
	}
	return s.nativeGoalCompaction(ctx, id, o, request)
}

func (s *Server) nativeGoalCompaction(ctx context.Context, id string, o goalObservation, request string) (string, error) {
	if s.opencodeWatcher == nil || o.ThreadID == "" || o.ReplyID == "" {
		return "", errors.New("missing OpenCode binding")
	}
	w := s.opencodeWatcher.captureForNativeSession(o.ThreadID)
	if w == nil {
		return "", errors.New("OpenCode owner unavailable")
	}
	w.mu.Lock()
	owner, native := w.claimed[o.ThreadID], w.client
	w.mu.Unlock()
	if owner != id {
		return "", errors.New("OpenCode conversation binding changed")
	}
	client, ok := native.(interface {
		CompactionForReply(context.Context, string, string) (string, error)
		CompactionState(context.Context, string, string) (string, error)
	})
	if !ok {
		return "", errors.New("native compaction unsupported")
	}
	if request != "" {
		return client.CompactionState(ctx, o.ThreadID, request)
	}
	return client.CompactionForReply(ctx, o.ThreadID, o.ReplyID)
}

// A projection can lag native session capture. Never lend the next or
// previous reply's tools or usage to the decision awaiting this message.
func (s *Server) goalOpenCodeUsage(m sessionstore.Metadata, o *goalObservation) {
	o.Tools = 0
	// A stale projection must not turn a pressure decision into an
	// unmeasured continuation. A matched reply with no counts is distinct.
	o.UsagePending = o.OutputSequence != 0
	u, ok := s.opencodeWatcher.ContextUsage(o.ThreadID)
	if ok && u.StepPending {
		o.Idle, o.DisplayPending = false, false
		o.Reason = "OpenCode is still processing this turn."
	}
	if ok && u.CreditProvider != "" {
		o.CreditLimited = true
		// The native error is a terminal assistant step without text. Do not
		// evaluate prior progress or reuse its pressure reading on manual retry.
		o.UsagePending = false
		return
	}
	if ok && !u.StepPending && o.ReplyID != "" && o.ReplyID == u.ReplyID {
		o.UsagePending = false
		o.Tools, o.OutputTokens, o.ContextTokens, o.Model = u.Tools, u.Output, u.Context, u.ReplyModel
		if desc, err := sessionstore.ParseLaunchDescriptor(m.LaunchDescriptorJSON); err == nil {
			o.ContextLimit = int64(desc.ContextLimitTokens)
			if o.Model == "" {
				o.Model = desc.Model
			}
		}
	}
}

// Only expose fixed diagnostics to callers. Provider failures can contain
// private transcript fragments and must stay out of goal history.
var (
	errGoalInputChanged   = errors.New("Another input arrived after the paste. Inspect the draft before resuming.")
	errGoalNeedsInput     = errors.New("The terminal needs attention. Inspect the prompt and draft before resuming.")
	errGoalHarnessChanged = errors.New("The terminal changed after the paste. Check the original conversation.")
	errGoalPasteTimeout   = errors.New("The pasted prompt was not visible in time. Check the draft before resuming.")
)

func waitGoalPaste(ctx context.Context, staged func() (bool, error)) error {
	// Allow the terminal to finish its paste handling before submitting.
	timer := time.NewTimer(450 * time.Millisecond)
	defer timer.Stop()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return errGoalPasteTimeout
		case <-timer.C:
			if ready, err := staged(); ready || err != nil {
				return err
			}
			timer.Reset(100 * time.Millisecond)
		}
	}
}
