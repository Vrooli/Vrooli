package workbench

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/execution"
)

type DeviceRunner interface {
	Validate(context.Context, execution.Flow, string) execution.GapReport
	RunWithLeaseConfirmed(context.Context, execution.Flow, string, string, string, bool) (execution.RunResult, error)
}

type launch struct {
	Browser  *browserOptions   `json:"browser,omitempty"`
	DeviceID string            `json:"device_id"`
	Version  int               `json:"version"`
	Inputs   map[string]string `json:"inputs"`
}
type approval struct {
	ID        string `json:"id"`
	ExpiresAt int64  `json:"expires_at"`
	Signature string `json:"signature"`
}
type confirmation struct {
	launch
	Approval  approval `json:"approval"`
	Confirmed bool     `json:"confirmed"`
}

func newReviewKey() []byte {
	key := make([]byte, 32)
	rand.Read(key)
	return key
}

// A short-lived review is bound to the local operator, exact revision, target
// and supplied inputs. No token or values need to be stored. Its ID is claimed
// atomically in the runs table before any device operation can be dispatched.
func (s *service) sign(owner, id string, req any, receipt approval) []byte {
	h := hmac.New(sha256.New, s.reviewKey)
	_ = json.NewEncoder(h).Encode([]any{owner, id, req, receipt.ID, receipt.ExpiresAt})
	return h.Sum(nil)
}

func (s *service) resolve(ctx context.Context, owner, id string, req launch) (execution.Flow, error) {
	var flow execution.Flow
	if req.Version <= 0 || strings.TrimSpace(req.DeviceID) == "" || len(req.DeviceID) > 512 {
		return flow, invalid("Choose a saved revision and a device.")
	}
	p, err := s.revision(ctx, owner, id, req.Version)
	if err != nil {
		return flow, err
	}
	if p.Kind != "device" || decodeRaw(p.Definition, &flow) != nil || len(flow.Steps) == 0 {
		return flow, invalid("Choose a device program with at least one step.")
	}
	if err := control.ValidateWebViewSteps(flow); err != nil {
		return flow, invalid(err.Error())
	}
	used := map[string]bool{}
	for i := range flow.Steps {
		step := &flow.Steps[i]
		if err := checkDeviceStep(*step, flow.RetryBudget, false); err != nil {
			return flow, err
		}
		if step.Kind == "text" {
			match := inputRef.FindStringSubmatch(step.Target)
			if match == nil || req.Inputs[match[1]] == "" || len(req.Inputs[match[1]]) > 4096 {
				return flow, invalid("Fill in every text input before testing the program.")
			}
			used[match[1]] = true
			step.Target = req.Inputs[match[1]]
		}
	}
	if len(used) != len(req.Inputs) {
		return flow, invalid("Only supply the requested program inputs.")
	}
	return flow, nil
}

var targetUnavailable = problem{404, "target_unavailable", "The selected device is unavailable. Choose an available device and validate again."}

func (s *service) review(r *http.Request, owner string) (any, error) {
	var req launch
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	id := mux.Vars(r)["id"]
	var report execution.GapReport
	out := map[string]any{}
	if req.Browser != nil {
		plan, err := s.browserPlan(r, owner, id, req)
		if err != nil {
			return nil, err
		}
		report = plan.report
		if v := req.Browser.Validation; v != nil && v.Lighthouse != "off" {
			route, _ := reviewedRoute(plan.request.FlowDefinition)
			out["audit_route"] = route
		}
		if plan.guest != nil {
			out["after_steps"] = plan.guest.flow.Steps
		}
	} else {
		flow, err := s.resolve(r.Context(), owner, id, req)
		if err != nil {
			return nil, err
		}
		runner, ok := s.device(owner, req.DeviceID)
		if !ok {
			return nil, targetUnavailable
		}
		report = runner.Validate(r.Context(), flow, req.DeviceID)
	}
	out["report"] = report
	if report.Runnable && len(report.Gaps) == 0 {
		a := approval{ID: uuid.NewString(), ExpiresAt: s.now().Add(5 * time.Minute).UnixMilli()}
		a.Signature = hex.EncodeToString(s.sign(owner, id, req, a))
		out["approval"] = a
	}
	return out, nil
}

func (s *service) run(r *http.Request, owner string) (any, error) {
	var req confirmation
	if err := decode(r.Body, &req); err != nil {
		return nil, err
	}
	id := mux.Vars(r)["id"]
	a := req.Approval
	signature, err := hex.DecodeString(a.Signature)
	if !req.Confirmed || err != nil || a.ExpiresAt <= s.now().UnixMilli() || !hmac.Equal(signature, s.sign(owner, id, req.launch, a)) {
		return nil, problem{428, "review_required", "Review the current revision, device and inputs before running."}
	}
	if req.Browser != nil {
		return s.runBrowser(r, owner, id, req)
	}
	flow, err := s.resolve(r.Context(), owner, id, req.launch)
	if err != nil {
		return nil, err
	}
	// A reviewed guest can disappear or be released before confirmation.
	// Resolve the exact ID again. Never fall back to the physical registry.
	runner, ok := s.device(owner, req.DeviceID)
	if !ok {
		// The private receipt still belongs to the operator after a guest ends.
		prior, err := s.readRun(r.Context(), owner, a.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, targetUnavailable
		}
		return prior, err
	}
	return s.executeNative(r.Context(), owner, id, req, flow, runner)
}

func (s *service) executeNative(request context.Context, owner, id string, req confirmation, flow execution.Flow, runner DeviceRunner) (run, error) {
	a := req.Approval
	result, err := beginNative(request, s.db, owner, a.ID, id, req.Version, req.DeviceID, s.now().UnixMilli())
	if err != nil {
		return run{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return run{}, err
	}
	if n == 0 {
		return s.readRun(request, owner, a.ID)
	}
	// Never borrow a session from the browser. The lease owner acquires and
	// releases its own operation and refuses competing human or agent input.
	outcome, runErr := runner.RunWithLeaseConfirmed(request, flow, req.DeviceID, "workbench:"+owner, "", true)
	return s.finishNative(request, owner, a.ID, flow, outcome, runErr)
}

type statementRunner interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

func beginNative(ctx context.Context, db statementRunner, owner, review, id string, version int, target string, now int64) (sql.Result, error) {
	return db.ExecContext(ctx, `INSERT INTO workbench_runs
        (owner,id,program_id,version,device_id,status,started_at)
        VALUES(?,?,?,?,?,'running',?) ON CONFLICT(owner,id) DO NOTHING`, owner, review, id, version, target, now)
}

func (s *service) finishNative(request context.Context, owner, review string, flow execution.Flow, outcome execution.RunResult, runErr error) (run, error) {
	summary, status := summarize(flow.Steps, outcome, runErr)
	data, err := json.Marshal(summary)
	if err != nil {
		return run{}, err
	}
	// Save the known outcome even if a disconnected client cancelled the run.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(request), 5*time.Second)
	defer cancel()
	updated, err := s.db.ExecContext(ctx, `UPDATE workbench_runs SET status=?,finished_at=?,execution_id=?,summary=?
        WHERE owner=? AND id=? AND status='running'`, status, s.now().UnixMilli(), outcome.RunID, string(data), owner, review)
	if err != nil {
		return run{}, problem{500, "unconfirmed", "The run started but its final status could not be saved. Check the device before trying again."}
	}
	if n, e := updated.RowsAffected(); e != nil || n != 1 {
		return run{}, conflict("The native receipt is unavailable.")
	}
	return s.readRun(ctx, owner, review)
}

type stepSummary struct {
	Kind         string   `json:"kind,omitempty"`
	ID           string   `json:"id"`
	Status       string   `json:"status"`
	FailureClass string   `json:"failure_class,omitempty"`
	Attempts     int      `json:"attempts,omitempty"`
	EvidenceIDs  []string `json:"evidence_ids,omitempty"`
}
type evidenceSummary struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Redacted bool   `json:"redacted"`
}
type runSummary struct {
	Steps    []stepSummary     `json:"steps"`
	Evidence []evidenceSummary `json:"evidence"`
	Failure  string            `json:"failure,omitempty"`
}

func summarize(expected []execution.Step, out execution.RunResult, err error) (runSummary, string) {
	status := out.Disposition
	summary := runSummary{Steps: []stepSummary{}, Evidence: []evidenceSummary{}}
	pending := make(map[string]string, len(expected))
	for _, step := range expected {
		pending[step.ID] = step.Kind
	}
	failed := false
	for _, step := range out.Chapters {
		kind, required := pending[step.ID]
		if required && step.Disposition == "passed" {
			delete(pending, step.ID)
		}
		if step.Disposition == "failed" {
			failed = true
		}
		summary.Steps = append(summary.Steps, stepSummary{Kind: kind, ID: step.ID, Status: step.Disposition, FailureClass: step.FailureClass, Attempts: step.Attempts, EvidenceIDs: step.EvidenceIDs})
	}
	for _, ev := range out.Evidence {
		summary.Evidence = append(summary.Evidence, evidenceSummary{ev.ID, ev.Kind, ev.RedactionVerified && !ev.OptedOut})
	}
	switch {
	case err != nil:
		status = "not_evaluated"
		switch {
		case errors.Is(err, context.Canceled):
			summary.Failure = "cancelled"
		case errors.Is(err, context.DeadlineExceeded):
			summary.Failure = "timeout"
		default:
			summary.Failure = "dispatch"
		}
	case out.Incomplete || status == "" || out.RunID == "" || status == "passed" && (len(expected) == 0 || len(pending) > 0 || failed):
		status = "not_evaluated"
		summary.Failure = "incomplete"
	}
	return summary, status
}

type run struct {
	ID          string      `json:"id"`
	ProgramID   string      `json:"program_id"`
	Version     int         `json:"version"`
	Name        string      `json:"name"`
	DeviceID    string      `json:"device_id"`
	ExecutionID string      `json:"execution_id,omitempty"`
	Status      string      `json:"status"`
	StartedAt   int64       `json:"started_at"`
	FinishedAt  *int64      `json:"finished_at,omitempty"`
	Summary     *runSummary `json:"summary,omitempty"`
}

const runsSQL = ` SELECT r.id,r.program_id,r.version,p.name,r.device_id,COALESCE(r.execution_id,''),r.status,r.started_at,r.finished_at `
const runJoin = ` FROM workbench_runs r JOIN workbench_revisions p ON p.owner=r.owner AND p.id=r.program_id AND p.version=r.version WHERE r.owner=? `

func (v *run) fields() []any {
	return []any{&v.ID, &v.ProgramID, &v.Version, &v.Name, &v.DeviceID, &v.ExecutionID, &v.Status, &v.StartedAt, &v.FinishedAt}
}
func (v *run) expire(now time.Time) {
	// The owner caps device operations at five minutes plus cleanup. A crash
	// before a final receipt must never look like an indefinitely live run.
	if v.Status == "running" && now.Sub(time.UnixMilli(v.StartedAt)) > 7*time.Minute {
		v.Status = "not_evaluated"
	}
}
func (s *service) readRun(ctx context.Context, owner, id string) (run, error) {
	var v run
	var raw *string
	err := s.db.QueryRowContext(ctx, runsSQL+",r.summary"+runJoin+"AND r.id=?", owner, id).Scan(append(v.fields(), &raw)...)
	if err != nil {
		return v, err
	}
	v.expire(s.now())
	if raw != nil {
		err = json.Unmarshal([]byte(*raw), &v.Summary)
	}
	return v, err
}
func (s *service) report(r *http.Request, owner string) (any, error) {
	return s.readRun(r.Context(), owner, mux.Vars(r)["id"])
}
func (s *service) runs(r *http.Request, owner string) (any, error) {
	rows, err := s.db.QueryContext(r.Context(), runsSQL+runJoin+"ORDER BY r.started_at DESC, r.id", owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []run{}
	now := s.now()
	for rows.Next() {
		var v run
		if err := rows.Scan(v.fields()...); err != nil {
			return nil, err
		}
		v.expire(now)
		out = append(out, v)
	}
	return map[string]any{"runs": out}, rows.Err()
}
