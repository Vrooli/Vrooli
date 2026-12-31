package ai

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	base "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	timeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

const (
	analysisPath    = "/api/v1/studio/analysis"
	analysisRole    = "device-control.diagnose"
	analysisCeiling = 50_000 // provider cost in USD micro-units
	analysisTokens  = 384
)

type executionReader interface {
	GetExecution(context.Context, uuid.UUID) (*database.ExecutionIndex, error)
	GetExecutionTimelineProto(context.Context, uuid.UUID) (*timeline.ExecutionTimeline, error)
}

type analysisStore interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type RunAnalysis struct {
	Account    Account
	Executions executionReader
	DB         analysisStore
	Gateway    *gatewayRolePromptClient
}

type analysisQuery struct {
	ID     string `json:"execution_id"`
	Issue  string `json:"issue"`
	Locale string `json:"locale"`
}

type analysisRequest struct {
	Payer  string `json:"expected_payer,omitempty"`
	Issuer string `json:"expected_issuer,omitempty"`
	analysisQuery
	Fingerprint string `json:"fingerprint"`
	Source      string `json:"source"`
	Limit       int64  `json:"max_cost_micros"`
}

// Facts are the entire evidence disclosure. Never concatenate a page title,
// selector, agent goal, URL, screenshot, node name or error into a prompt.
type analysisFacts struct {
	Action  string `json:"action"`
	Issue   string `json:"issue"`
	Step    int    `json:"step"`
	Steps   int    `json:"steps"`
	Elapsed int64  `json:"elapsed_ms"`
	Locale  string `json:"locale"`
}

type analysisSource struct {
	Source  string `json:"source"`
	Ceiling int64  `json:"max_cost_micros"`
}

type analysisPreview struct {
	Facts        analysisFacts    `json:"facts"`
	Fingerprint  string           `json:"fingerprint"`
	Sources      []analysisSource `json:"sources"`
	OutputTokens int              `json:"output_tokens"`
}

func (a RunAnalysis) Mount(mux *http.ServeMux, owner, account func(http.Handler) http.Handler) {
	bind := func(path string, h http.Handler) {
		mux.Handle("POST "+path, owner(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			if len(r.Header.Values("Authorization")) > 0 {
				accountError(w, 403, "access_denied")
				return
			}
			h.ServeHTTP(w, r)
		})))
	}
	bind(analysisPath+"/receipt", account(http.HandlerFunc(a.receipt)))
	bind(analysisPath+"/preview", http.HandlerFunc(a.preview))
	bind(analysisPath, PrivacyConsentContextMiddleware(OnlineOnly(account)(http.HandlerFunc(a.analyze))))
}

func (q analysisQuery) valid() bool {
	id, err := uuid.Parse(q.ID)
	if err != nil || id == uuid.Nil || id.String() != q.ID {
		return false
	}
	switch q.Locale {
	case "en", "ja", "ar":
	default:
		return false
	}
	switch q.Issue {
	case "unavailable", "navigation", "missing_element", "hidden", "disabled", "obstructed", "ambiguous", "expectation", "wait", "timeout", "unknown":
		return true
	}
	return false
}

func analysisDigest(value any) string {
	data, _ := json.Marshal(value)
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

var failedStep = regexp.MustCompile(`(?i)^step ([0-9]+) failed:`)

func (a RunAnalysis) evidence(ctx context.Context, q analysisQuery) (analysisPreview, bool) {
	id, err := uuid.Parse(q.ID)
	if err != nil {
		return analysisPreview{}, false
	}
	run, err := a.Executions.GetExecution(ctx, id)
	if err != nil || run == nil || run.ID != id || run.Status != database.ExecutionStatusFailed {
		return analysisPreview{}, false
	}
	facts := analysisFacts{Action: "start", Issue: q.Issue, Locale: q.Locale}
	if run.CompletedAt != nil && !run.StartedAt.IsZero() {
		facts.Elapsed = max(0, run.CompletedAt.Sub(run.StartedAt).Milliseconds())
	}
	records, err := a.Executions.GetExecutionTimelineProto(ctx, id)
	if err != nil || records == nil || records.GetExecutionId() != q.ID {
		return analysisPreview{}, false
	}
	facts.Steps = len(records.GetEntries())
	failure := -1
	if match := failedStep.FindStringSubmatch(run.ErrorMessage); match != nil {
		failure, _ = strconv.Atoi(match[1])
	}
	for index, item := range records.GetEntries() {
		if item.GetAggregates().GetStatus() != base.StepStatus_STEP_STATUS_FAILED {
			continue
		}
		if facts.Step != 0 && int(item.GetStepIndex()) != failure {
			continue
		}
		facts.Step = index + 1
		facts.Action = strings.ToLower(strings.TrimPrefix(item.GetAction().GetType().String(), "ACTION_TYPE_"))
		if int(item.GetStepIndex()) == failure {
			break
		}
	}
	// Local analysis is always an explicit route. A credit request still
	// requires the current account, grant, server principal and live reservation.
	sources := []analysisSource{{"local", 0}}
	if a.Gateway.resolveCreditCallerAuthorization != nil {
		sources = append(sources, analysisSource{"vrooli-credits", analysisCeiling})
	}
	fingerprint := analysisDigest([]any{q.ID, run.UpdatedAt.UTC(), facts, analysisInstruction, analysisSchema, analysisRole, analysisTokens})
	return analysisPreview{Facts: facts, Fingerprint: fingerprint, Sources: sources, OutputTokens: analysisTokens}, true
}

func (a RunAnalysis) preview(w http.ResponseWriter, r *http.Request) {
	var q analysisQuery
	if !accountInput(w, r, &q) {
		return
	}
	if !q.valid() {
		accountError(w, 400, "invalid_request")
		return
	}
	view, ok := a.evidence(r.Context(), q)
	if !ok {
		accountError(w, 409, "stale_evidence")
		return
	}
	accountJSON(w, 200, view)
}

func (a RunAnalysis) analyze(w http.ResponseWriter, r *http.Request) {
	var in analysisRequest
	if !accountInput(w, r, &in) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	operation, err := uuid.Parse(key)
	if !in.valid() || len(r.Header.Values("Idempotency-Key")) != 1 || err != nil || operation == uuid.Nil || operation.String() != key ||
		!((in.Source == "local" && in.Limit == 0) || (in.Source == "vrooli-credits" && in.Limit > 0 && in.Limit <= analysisCeiling)) {
		accountError(w, 400, "invalid_request")
		return
	}
	ctx := r.Context()
	route, err := ResolveGatewayRoute(ctx, in.Source)
	if err != nil || route.Source != in.Source || (route.MaxCostMicros != 0 && route.MaxCostMicros != in.Limit) {
		accountError(w, 403, "access_denied")
		return
	}
	if !a.Account.matchesPayer(ctx, in) {
		accountError(w, 403, "payer_changed")
		return
	}
	route.MaxCostMicros = in.Limit
	view, ok := a.evidence(ctx, in.analysisQuery)
	if !ok || in.Fingerprint != view.Fingerprint {
		accountError(w, 409, "stale_evidence")
		return
	}
	digest := analysisDigest([]any{in, monetization.UserIdentityFromContext(ctx)})
	claim, err := a.DB.ExecContext(ctx, `INSERT INTO browser_run_analysis(operation_id,execution_id,request_digest) VALUES(?,?,?) ON CONFLICT(operation_id) DO NOTHING`, key, in.ID, digest)
	if err != nil {
		accountError(w, 503, "unavailable")
		return
	}
	affected, err := claim.RowsAffected()
	if err != nil {
		accountError(w, 503, "unavailable")
		return
	}
	if affected == 0 {
		a.recover(w, r, key, digest)
		return
	}

	status, output := a.request(ctx, key, route, view.Facts)
	// Finish a receipt even when the viewer goes to sleep during dispatch.
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	data, err := json.Marshal(output)
	if err != nil {
		unknownAnalysis(w, key)
		return
	}
	result, err := a.DB.ExecContext(save, `UPDATE browser_run_analysis SET status_code=?,response_json=? WHERE operation_id=? AND status_code IS NULL`, status, string(data), key)
	if err != nil {
		unknownAnalysis(w, key)
		return
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		unknownAnalysis(w, key)
		return
	}
	accountJSON(w, status, output)
}

func unknownAnalysis(w http.ResponseWriter, key string) {
	accountJSON(w, 502, map[string]string{"reason": "outcome_unknown", "operation_id": key})
}

func (a RunAnalysis) recover(w http.ResponseWriter, r *http.Request, key, digest string) {
	var stored string
	var data sql.NullString
	var code sql.NullInt64
	err := a.DB.QueryRowContext(r.Context(), `SELECT request_digest,status_code,response_json FROM browser_run_analysis WHERE operation_id=?`, key).Scan(&stored, &code, &data)
	if err != nil {
		unknownAnalysis(w, key)
		return
	}
	if stored != digest {
		accountError(w, 409, "stale_evidence")
		return
	}
	if !code.Valid || !data.Valid || !json.Valid([]byte(data.String)) {
		unknownAnalysis(w, key)
		return
	}
	accountJSON(w, int(code.Int64), json.RawMessage(data.String))
}

// The credit route defaults to the authenticated user's LPBS account. When
// an embedding app selects a payer, verify it with the very bearer used by
// the Gateway. Never substitute the default for another selected account.
func (a Account) matchesPayer(ctx context.Context, in analysisRequest) bool {
	if in.Payer == "" && in.Issuer == "" {
		return true
	}
	if in.Source != "vrooli-credits" || in.Payer == "" || in.Issuer == "" || in.Issuer != a.issuer() {
		return false
	}
	token := monetization.AccessTokenFromContext(ctx)
	if token == "" || monetization.UserIdentityFromContext(ctx) == "" {
		return false
	}
	var list struct {
		Default  string `json:"default_business_account_id"`
		Accounts []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"accounts"`
	}
	status, _, _ := accountCall(ctx, a.issuer(), "/api/v1/business-accounts", http.MethodGet, token, nil, &list)
	if status != 200 || list.Default != in.Payer {
		return false
	}
	for _, account := range list.Accounts {
		if account.ID == in.Payer && account.Role == "owner" {
			return true
		}
	}
	return false
}

// A lost response may be checked without requesting another consent grant,
// recreating a reservation or dispatching inference.
func (a RunAnalysis) receipt(w http.ResponseWriter, r *http.Request) {
	var in analysisRequest
	if !accountInput(w, r, &in) {
		return
	}
	key := r.Header.Get("Idempotency-Key")
	id, err := uuid.Parse(key)
	if err != nil || id == uuid.Nil || id.String() != key || !in.valid() || in.Payer == "" || !a.Account.matchesPayer(r.Context(), in) {
		accountError(w, 403, "access_denied")
		return
	}
	a.recover(w, r, key, analysisDigest([]any{in, monetization.UserIdentityFromContext(r.Context())}))
}
