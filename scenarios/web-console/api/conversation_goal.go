package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"
)

func goalPromptDigest(text string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))))
	return hex.EncodeToString(sum[:])
}

type goalObservation struct {
	InterruptedSummary                                                                    bool
	DisplayPending, DisplayConfirmed                                                      bool
	CreditLimited                                                                         bool
	ReplyAt, UserAt                                                                       time.Time
	WelcomePending                                                                        bool
	OpenCode                                                                              bool
	UserSequence                                                                          int64
	UsagePending                                                                          bool
	Terminal                                                                              compactSession
	ReplyID, Model                                                                        string
	OutputTokens, ContextTokens, ContextLimit                                             int64
	Compact                                                                               bool
	InitialBinding, UserDigest                                                            string
	InputRevision                                                                         uint64
	Binding, Reason, NativeStatus, NativeObjective, Output, TurnID, NativeOwner, ThreadID string
	Managed, Builtin, Idle                                                                bool
	Sequence, OutputSequence                                                              int64
	Tools                                                                                 int
}

type goalRequest struct {
	DisplayConfirmation string        `json:"displayConfirmation,omitempty"`
	Settings            *goalSettings `json:"settings,omitempty"`
	Checklist           []goalItem    `json:"checklist,omitempty"`
	LinkID              string        `json:"linkId,omitempty"`
	Action              string        `json:"action"`
	Revision            int64         `json:"revision"`
	Mode                string        `json:"mode"`
	Objective           string        `json:"objective"`
	Message             string        `json:"message"`
}
type goalEvent struct {
	At     time.Time `json:"at"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}
type goalCheck struct {
	Label    string `json:"label"`
	Detail   string `json:"detail"`
	Verified bool   `json:"verified"`
}
type conversationGoal struct {
	ParentID  string       `json:"parentId,omitempty"`
	Settings  goalSettings `json:"settings"`
	Checklist []goalItem   `json:"checklist,omitempty"`
	Links     []goalLink   `json:"links,omitempty"`
	Mode      string       `json:"mode"`
	Objective string       `json:"objective"`
	Status    string       `json:"status"`
	Turns     int          `json:"turns"`
	Reason    string       `json:"reason"`
	UpdatedAt time.Time    `json:"updatedAt"`
	History   []goalEvent  `json:"history"`
	Checks    []goalCheck  `json:"checks,omitempty"`
}

func (r goalRecord) progress(o goalObservation) string {
	if r.Goal == nil || r.Goal.Mode != "managed" || r.Goal.Status != "running" {
		return ""
	}
	switch {
	case r.Reconnecting || r.RecoveryThread != "":
		return "Reconnecting"
	case r.Pending != nil:
		return "Confirming delivery"
	case r.Compaction != nil && r.Compaction.AwaitingQuiet:
		return "Waiting for idle"
	case r.Compaction != nil:
		return "Compacting context"
	case o.Idle && o.UsagePending:
		return "Checking context usage"
	case o.Idle && (o.InterruptedSummary || o.OutputSequence > r.After && (o.TurnID == "" || o.TurnID != r.LastTurn)):
		return "Checking reply"
	case o.Idle && !r.AwaitingReplySince.IsZero():
		return "Waiting for reply"
	}
	return ""
}

type goalState struct {
	Progress string            `json:"progress,omitempty"`
	Recent   []goalEvent       `json:"recent,omitempty"`
	CanTrack bool              `json:"canTrack,omitempty"`
	Revision int64             `json:"revision"`
	Managed  bool              `json:"managed"`
	Builtin  bool              `json:"builtin"`
	Reason   string            `json:"reason,omitempty"`
	Goal     *conversationGoal `json:"goal,omitempty"`
}
type pendingGoalCompaction struct {
	Retried                 bool
	Edited                  bool
	Terminal, AwaitingQuiet bool
	Request, Reply          string
	Sequence                int64
	InputRevision           uint64
	Started                 time.Time
	Decision                goalDecision
}
type goalReceipt struct {
	Digest  string
	Started time.Time
}

type goalRecord struct {
	RefreshObjective                               bool
	LinkOwner                                      string
	Pending                                        *goalReceipt `json:",omitempty"`
	Steering                                       string
	Compaction                                     *pendingGoalCompaction `json:",omitempty"`
	AwaitingReplySince                             time.Time
	IdleRetry, Repaired                            bool
	SubmissionDigest, RecoveryThread, RecoveryPane string
	SubmittedAt                                    time.Time
	Reconnecting                                   bool
	FirstPromptDigest                              string
	Goal                                           *conversationGoal
	Binding, PreviousOutput, LastTurn, Intent      string
	PreviousTools                                  int
	After                                          int64
	Revision                                       int64
}

func (r *goalRecord) note(status, action, detail string) {
	r.Reconnecting = false
	g := r.Goal
	g.Status = status
	g.Reason = detail
	g.UpdatedAt = time.Now().UTC()
	g.History = append([]goalEvent{{g.UpdatedAt, action, detail}}, g.History...)
	if len(g.History) > 100 {
		g.History = g.History[:100]
	}
}
func (r *goalRecord) active() bool {
	return r.Goal != nil && r.Goal.Status != "completed" && r.Goal.Status != "stopped"
}

type goalDB interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
type conversationGoals struct {
	childBinding  func(context.Context, string, string) (string, error)
	launchLink    func(context.Context, string, goalRule, string) (string, error)
	validateLink  func(context.Context, string, goalRule) error
	compact       func(context.Context, string, goalObservation, string) (string, error)
	recoverThread func(context.Context, string, goalObservation, string, time.Time) string
	db            goalDB
	observe       func(context.Context, string) (goalObservation, error)
	send          func(context.Context, string, goalObservation, string) error
	native        func(context.Context, string, goalObservation, string, string) error
	decide        func(context.Context, goalDecisionInput) (goalDecision, error)
	locks         sync.Map
}

func newConversationGoals(s *Server) *conversationGoals {
	return &conversationGoals{childBinding: s.goalChildBinding, launchLink: s.launchGoalLink, validateLink: s.validateGoalLink, compact: s.goalCompaction, recoverThread: s.recoverGoalThread, db: s.db, observe: s.goalObserve, send: s.goalSend, native: s.goalNative, decide: decideConversationGoal}
}

var errGoalConflict = errors.New("Goal changed. Refresh and try again.")

func (c *conversationGoals) load(ctx context.Context, id string) (goalRecord, error) {
	var raw string
	var r goalRecord
	err := c.db.QueryRowContext(ctx, "SELECT record FROM conversation_goals WHERE session_id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, err
	}
	err = json.Unmarshal([]byte(raw), &r)
	return r, err
}
func (c *conversationGoals) save(ctx context.Context, id string, r *goalRecord) error {
	prev := r.Revision
	r.Revision++
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	active := r.Goal.Status == "running" || r.Intent != "" || r.awaitingLateReceipt()
	var res sql.Result
	if prev == 0 {
		res, err = c.db.ExecContext(ctx, "INSERT INTO conversation_goals(session_id,revision,active,record) VALUES(?,?,?,?) ON CONFLICT(session_id) DO NOTHING", id, r.Revision, active, string(raw))
	} else {
		res, err = c.db.ExecContext(ctx, "UPDATE conversation_goals SET revision=?, active=?, record=? WHERE session_id=? AND revision=?", r.Revision, active, string(raw), id, prev)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n != 1 {
		return errGoalConflict
	}
	return err
}
func goalError(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}
func (s *Server) handleConversationGoal(w http.ResponseWriter, req *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if s.goals == nil {
		goalError(w, 503, "Goal controls unavailable.")
		return
	}
	var q goalRequest
	if req.Method == "POST" {
		dec := json.NewDecoder(http.MaxBytesReader(w, req.Body, 256<<10))
		dec.DisallowUnknownFields()
		if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF || q.Action == "" {
			goalError(w, 400, "Invalid goal request.")
			return
		}
	}
	ctx, cancel := context.WithTimeout(req.Context(), 25*time.Second)
	defer cancel()
	state, err := s.goals.process(ctx, mux.Vars(req)["id"], q, false)
	if err != nil {
		var invalid goalInvalid
		var redraw goalDisplayConflict
		switch {
		case errors.As(err, &redraw):
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": redraw.Error(), "displayConfirmation": string(redraw)})
		case errors.As(err, &invalid):
			goalError(w, 409, string(invalid))
		case errors.Is(err, errGoalConflict):
			goalError(w, 409, err.Error())
		default:
			goalError(w, 503, "Could not confirm the goal state. Refresh before retrying.")
		}
		return
	}
	json.NewEncoder(w).Encode(state)
}

type goalDisplayConflict string

func (goalDisplayConflict) Error() string {
	return "OpenCode is idle but the terminal keeps redrawing. No message was sent."
}

type goalInvalid string

func (e goalInvalid) Error() string { return string(e) }

func (c *conversationGoals) process(ctx context.Context, id string, q goalRequest, tick bool) (goalState, error) {
	// A polling read must not make a pause or stop fail spuriously.
	var state goalState
	done := make(chan struct{})
	for {
		previous, busy := c.locks.LoadOrStore(id, done)
		if !busy {
			break
		}
		if tick {
			return state, nil
		}
		select {
		case <-ctx.Done():
			return state, ctx.Err()
		case <-previous.(chan struct{}):
		}
	}
	defer close(done)
	defer c.locks.Delete(id)
	r, err := c.load(ctx, id)
	if err != nil {
		return state, err
	}
	if tick && !r.active() && r.Intent == "" {
		return state, nil
	}
	o, err := c.observe(ctx, id)
	if err == nil && q.Action == "start" && q.Revision == r.Revision && !r.active() {
		o, err = waitGoalWelcome(ctx, id, o, c.observe)
	}
	if err != nil {
		if !r.active() {
			return state, err
		}
		o = goalObservation{Reason: "Conversation unavailable."}
	}
	state.Managed, state.Builtin, state.Reason = o.Managed, o.Builtin, o.Reason
	if r.active() && r.Intent == "" && r.Goal.Mode == "managed" && r.Goal.Turns == 1 && r.FirstPromptDigest == "" && r.Pending == nil {
		if r.RecoveryThread != "" && o.InitialBinding == r.RecoveryPane && o.ThreadID == r.RecoveryThread && o.UserDigest == r.SubmissionDigest {
			r.Binding, r.RecoveryThread, r.RecoveryPane = o.Binding, "", ""
			r.note(r.Goal.Status, "Conversation restored", "Matched the original goal submission and visible continuation in the new OpenCode chat.")
			if err := c.save(ctx, id, &r); err != nil {
				return state, err
			}
		}
		if r.RecoveryThread == "" && c.recoverThread != nil && o.Binding == r.Binding && o.Idle && o.Sequence <= r.After && ((tick && r.Goal.Status == "running" && time.Since(r.Goal.UpdatedAt) > 2*time.Minute) || (q.Action == "recover" && r.Goal.Status == "stalled" && q.Revision == r.Revision)) {
			digest, sent := r.SubmissionDigest, r.SubmittedAt
			if digest == "" && q.Action == "recover" && len(r.Goal.History) > 0 {
				d, e := c.decide(ctx, goalDecisionInput{Initial: true, Objective: r.Goal.Objective})
				if e == nil && d.Prompt != "" {
					digest, sent = goalPromptDigest(d.Prompt), r.Goal.History[len(r.Goal.History)-1].At
				}
			}
			if thread := c.recoverThread(ctx, id, o, digest, sent); thread != "" {
				r.SubmissionDigest, r.RecoveryThread, r.RecoveryPane = digest, thread, o.InitialBinding
				r.note("running", "Restoring conversation", "Waiting for the matching OpenCode transcript. No prompt was resent.")
				err = c.save(ctx, id, &r)
				state.Goal, state.Revision = r.Goal, r.Revision
				state.Progress = r.progress(o)
				return state, err
			}
		}
	}
	if q.Action == "recover" {
		return state, goalInvalid("Could not verify a matching OpenCode conversation. No message was sent.")
	}
	if r.Pending != nil && r.active() && r.Goal.Mode == "managed" && r.Goal.Status != "paused" && q.Action == "" {
		err = c.checkReceipt(ctx, id, &r, o, tick)
		state.Goal, state.Revision = r.Goal, r.Revision
		state.Progress = r.progress(o)
		return state, err
	}
	if err = c.reconcile(ctx, id, &r, o); err != nil {
		return state, err
	}
	if q.Action != "" {
		if q.Revision != r.Revision {
			return state, errGoalConflict
		}
		err = c.act(ctx, id, &r, o, q)
	} else if tick && r.RecoveryThread == "" && !r.Reconnecting && r.FirstPromptDigest == "" && r.active() && r.Goal.Status == "running" && r.Goal.Mode == "managed" {
		err = c.advance(ctx, id, &r, o)
	}
	state.Goal, state.Revision = r.Goal, r.Revision
	state.Progress = r.progress(o)
	// Older records attributed a provider error with no text to usage lag.
	// Explain current evidence on read without mutating the decision history.
	if o.CreditLimited && r.active() && o.Binding == r.Binding && r.Goal.Mode == "managed" && r.Goal.Status == "stalled" {
		state.Goal.Reason = goalCreditReason
	}
	state.CanTrack = !o.CreditLimited && r.canTrack(o)
	if state.CanTrack {
		// Project native evidence for the recovery choice. Merely opening
		// the drawer must not adopt that turn or change the revision.
		if !o.ReplyAt.IsZero() && o.OutputSequence > o.UserSequence && o.Idle && !o.UsagePending {
			event := goalEvent{At: o.ReplyAt, Action: "Agent replied", Detail: "Resume from this reply without resending your message."}
			text := strings.TrimSpace(o.Output)
			line := strings.TrimSpace(text[strings.LastIndex(text, "\n")+1:])
			if next, ok := strings.CutPrefix(line, "GOAL-STATUS: continue - "); ok && next != "" {
				event.Action = "Agent requested another turn"
				event.Detail = next
			}
			state.Recent = append(state.Recent, event)
		}
		if !o.UserAt.IsZero() {
			state.Recent = append(state.Recent, goalEvent{At: o.UserAt, Action: "You added guidance"})
		}
	}
	return state, err
}
func (c *conversationGoals) reconcile(ctx context.Context, id string, r *goalRecord, o goalObservation) error {
	if r.Intent == "branch" {
		for i := range r.Goal.Links {
			if r.Goal.Links[i].Status == "starting" {
				r.Goal.Links[i].Status = "failed"
			}
		}
		r.Intent = ""
		r.note("stalled", "Review linked session", "Session creation was interrupted. Check the group before continuing.")
		return c.save(ctx, id, r)
	}
	if r.Intent != "" {
		r.Intent = ""
		r.note("stalled", "Review delivery", "Previous delivery was interrupted. Check the transcript before resuming.")
		return c.save(ctx, id, r)
	}
	if r.RecoveryThread != "" && r.Goal.Status == "running" {
		if time.Since(r.Goal.UpdatedAt) < 2*time.Minute {
			return nil
		}
		r.note("stalled", "Transcript unavailable", "Could not confirm the restored conversation.")
		return c.save(ctx, id, r)
	}
	// The terminal and native watchers may reconnect after the goal worker.
	// Never dispatch during this grace period or extend it on repeated reads.
	if r.active() && r.Goal.Status == "running" {
		missing := o.Binding == "" || (o.Binding == r.Binding && r.Goal.Mode == "builtin" && o.NativeStatus == "" && r.FirstPromptDigest == "")
		if missing {
			if !r.Reconnecting {
				r.note("running", "Reconnecting", "Waiting up to two minutes for the original conversation. Follow-ups are suspended.")
				r.Reconnecting = true
				return c.save(ctx, id, r)
			}
			if time.Since(r.Goal.UpdatedAt) < 2*time.Minute {
				return nil
			}
		} else if r.Reconnecting && (o.Binding == r.Binding || (r.FirstPromptDigest != "" && o.InitialBinding == r.Binding)) {
			r.note("running", "Reconnected", "Conversation available again. Checking for a settled reply.")
			if err := c.save(ctx, id, r); err != nil {
				return err
			}
		}
	}
	// A fresh terminal has no native ID until its first submission. Bind once,
	// only on the same terminal generation and independently observed input.
	if r.active() && r.FirstPromptDigest != "" && o.InitialBinding == r.Binding {
		if o.ThreadID != "" && ((r.Goal.Mode == "managed" && o.UserDigest == r.FirstPromptDigest) ||
			(r.Goal.Mode == "builtin" && o.NativeObjective == r.Goal.Objective && o.NativeStatus != "")) {
			r.Binding, r.FirstPromptDigest = o.Binding, ""
			return c.save(ctx, id, r)
		}
		if (o.UserDigest == "" && o.NativeObjective == "") && time.Since(r.Goal.UpdatedAt) < 2*time.Minute {
			return nil
		}
		if r.Goal.Status == "running" {
			r.note("stalled", "Review delivery", "Could not confirm the first goal in this conversation.")
			return c.save(ctx, id, r)
		}
		return nil
	}
	if r.active() && (o.Binding == "" || o.Binding != r.Binding) {
		if r.Goal.Status == "running" {
			r.note("stalled", "Conversation unavailable", "The original conversation or owner could not be confirmed.")
			return c.save(ctx, id, r)
		}
		return nil
	}
	if o.NativeStatus != "" && o.NativeObjective != "" && o.Binding != "" {
		if r.active() && r.Goal.Mode == "managed" {
			if o.NativeStatus == "running" && r.Goal.Status == "running" {
				r.note("stalled", "Built-in goal active", "Pause the built-in goal before continuing.")
				return c.save(ctx, id, r)
			}
			return nil
		}
		if r.Goal != nil && r.Goal.Mode == "builtin" && r.Goal.Objective == o.NativeObjective && r.Binding == o.Binding {
			if r.Goal.Status == o.NativeStatus || r.Goal.Status == "stopped" && o.NativeStatus == "paused" {
				return nil
			}
		} else {
			if !r.active() && o.NativeStatus != "running" && (r.Goal != nil || o.NativeStatus != "paused") {
				return nil
			}
			*r = goalRecord{Revision: r.Revision, Binding: o.Binding, Goal: &conversationGoal{Mode: "builtin", Objective: o.NativeObjective}}
		}
		r.note(o.NativeStatus, "Built-in goal", "Harness reports the goal is "+o.NativeStatus+".")
		return c.save(ctx, id, r)
	}
	if r.active() && r.Goal.Mode == "builtin" && r.Goal.Status == "running" {
		r.note("stalled", "Readback missing", "Could not confirm built-in goal status.")
		return c.save(ctx, id, r)
	}
	return nil
}
func (c *conversationGoals) act(ctx context.Context, id string, r *goalRecord, o goalObservation, q goalRequest) error {
	if q.Action == "start" {
		if r.active() {
			return errGoalConflict
		}
		if strings.TrimSpace(q.Objective) == "" || len(q.Objective) > 65536 {
			return goalInvalid("Enter a goal up to 64 KiB.")
		}
		if o.Binding == "" || !(q.Mode == "managed" && o.Managed || q.Mode == "builtin" && o.Builtin) {
			return goalInvalid("This mode is unavailable in this conversation.")
		}
		*r = goalRecord{Revision: r.Revision, Binding: o.Binding, Goal: &conversationGoal{Mode: q.Mode, Objective: q.Objective}}
	} else if !r.active() {
		return errGoalConflict
	}
	g := r.Goal
	if q.Action == "resume" || q.Action == "guide" || q.Action == "branch" {
		for _, l := range g.Links {
			if l.Rule.Action == "transfer" && l.SessionID != "" {
				child, err := c.load(ctx, l.SessionID)
				if err != nil {
					return err
				}
				if child.active() && child.Goal.ParentID == id && child.Goal.Status == "running" {
					return goalInvalid("The linked goal is running. Pause it before continuing here.")
				}
			}
		}
		if g.ParentID != "" {
			parent, err := c.load(ctx, g.ParentID)
			if err != nil {
				return err
			}
			if parent.active() && parent.Goal.Status == "running" {
				return goalInvalid("The original goal is running. Pause it before continuing here.")
			}
		}
	}
	switch q.Action {
	case "configure", "edit":
		return c.editGoal(ctx, id, r, q)
	case "branch", "dismiss":
		return c.actLink(ctx, id, r, o, q)
	case "pause":
		if g.Status != "running" {
			return errGoalConflict
		}
	case "track":
		if !r.canTrack(o) {
			return errGoalConflict
		}
		return c.acceptReceipt(ctx, id, r, o)
	case "resume":
		if g.Status == "running" {
			return errGoalConflict
		}
	case "guide":
		if r.Compaction != nil && (g.Status == "running" || g.Status == "paused") {
			return goalInvalid("A summary is pending. Resume if paused and wait for the follow-up before guiding again.")
		}
		if g.Mode != "managed" || strings.TrimSpace(q.Message) == "" || len(q.Message) > 65536 {
			return goalInvalid("Enter guidance for the managed goal.")
		}
	case "complete":
		if g.Mode != "managed" || g.Status != "stalled" {
			return errGoalConflict
		}
		if len(g.Checks) == 0 {
			return goalInvalid("There is no completion claim to review.")
		} else {
			for i := range g.Checks {
				g.Checks[i].Verified = true
				g.Checks[i].Label = "Reviewed result"
			}
		}
		r.note("completed", "Completed", "Marked complete after review.")
		return c.save(ctx, id, r)
	case "start", "stop":
	default:
		return goalInvalid("Unknown goal action.")
	}
	if g.Mode == "managed" && (q.Action == "pause" || q.Action == "stop") {
		if q.Action == "stop" {
			r.Pending = nil
		}
		if q.Action == "pause" {
			r.note("paused", "Paused", "No further follow-ups. Any current turn can finish.")
		} else {
			r.note("stopped", "Stopped", "No further follow-ups will be sent.")
		}
		return c.save(ctx, id, r)
	}
	if r.RecoveryThread != "" || (r.FirstPromptDigest != "" && q.Action != "stop") || o.Binding == "" || r.Binding != o.Binding {
		return goalInvalid("The original conversation is unavailable.")
	}
	if q.Action == "start" || q.Action == "guide" || q.Action == "resume" {
		if q.DisplayConfirmation != "" && !o.confirmDisplay(q.DisplayConfirmation) {
			return goalInvalid("OpenCode changed. Check the conversation before trying again.")
		}
		if o.DisplayPending && !o.UsagePending && r.Pending == nil && g.Mode == "managed" && !(q.Action == "resume" && (g.Status == "paused" || r.canTrack(o))) {
			return goalDisplayConflict(o.displayKey())
		}
	}
	if q.Action == "start" && !o.Idle {
		if o.OpenCode && o.Reason != "" {
			return goalInvalid(o.Reason)
		}
		return goalInvalid("Wait for the current turn to finish first.")
	}
	if g.Mode == "builtin" {
		if !o.Builtin {
			return goalInvalid("Built-in controls unavailable.")
		}
		if q.Action == "stop" && o.NativeStatus == "" && o.NativeObjective == "" {
			r.note("stopped", "Stopped", "The harness has no active goal.")
			return c.save(ctx, id, r)
		}
		return c.deliver(ctx, id, r, o, q.Action, g.Objective)
	}
	if !o.Managed || o.NativeStatus == "running" {
		return goalInvalid("Managed delivery is unavailable.")
	}
	if q.Action == "resume" && r.canTrack(o) {
		return c.acceptReceipt(ctx, id, r, o)
	}
	if q.Action == "guide" && r.Pending != nil && g.Status == "running" {
		return goalInvalid("Waiting for OpenCode to confirm the last message. Check the conversation before sending more guidance.")
	}
	if q.Action == "resume" && g.Status == "paused" {
		r.note("running", "Resumed", "Watching for the next settled turn.")
		return c.save(ctx, id, r)
	}
	if !o.Idle {
		if o.OpenCode && o.Reason != "" {
			return goalInvalid(o.Reason)
		}
		return goalInvalid("Wait for the current turn to finish first.")
	}
	if q.Action != "start" && o.UsagePending {
		return goalInvalid("Waiting for usage for this reply. No follow-up was sent.")
	}
	input := goalDecisionInput{Initial: true, Objective: g.Objective, Steering: r.Steering}
	if q.Action == "guide" {
		input.Steering = q.Message
	}
	if q.Action != "start" {
		input.Harness = o.decisionHarness()
		input.Output, input.Model, input.ContextLimit, input.ContextTokens = o.Output, o.Model, o.ContextLimit, o.ContextTokens
	}
	d, err := c.decide(ctx, r.decisionInput(input))
	if err != nil || strings.TrimSpace(d.Prompt) == "" {
		return goalInvalid("Agent Manager is unavailable. No message was sent.")
	}
	r.Steering = input.Steering
	if o.InterruptedSummary && q.Action != "start" {
		d.Compact = true
	}
	d.Action = q.Action
	// A manual continuation after an earlier stall can reuse the failure
	// receipt, but always use the current decision and prompt.
	if p := r.Compaction; p != nil && g.Status == "stalled" && d.Compact && c.compact != nil && !p.Terminal && p.Request != "" && p.Reply == o.ReplyID && p.Sequence == o.Sequence && canDeferGoalSummary(o, d) {
		if state, err := c.compact(ctx, id, o, p.Request); err == nil && state == "summary_output_limit" {
			r.IdleRetry, r.PreviousOutput, r.PreviousTools = false, "", 0
			return c.deferGoalSummary(ctx, id, r, o, d)
		}
	}
	r.Compaction = nil
	r.IdleRetry, r.PreviousOutput, r.PreviousTools = false, "", 0
	if q.Action == "start" {
		return c.deliver(ctx, id, r, o, q.Action, d.Prompt)
	}
	return c.applyGoalDecision(ctx, id, r, o, d)
}
