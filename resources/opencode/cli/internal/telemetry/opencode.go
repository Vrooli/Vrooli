// Package telemetry reads measured harness telemetry from OpenCode's session
// store. It is a read-only adapter: it maps the store's concrete schema into the
// harnesscontract's normalized records and never writes to the database.
//
// Keeping the schema knowledge here is deliberate. The contract package models
// harness behaviour; this package is the one place that knows where OpenCode
// stores it, so a schema change is a localized repair rather than a change to
// every measurement consumer.
package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"

	_ "modernc.org/sqlite"
)

// DefaultLimit bounds one read so an older, very large session store cannot make
// an operator command unbounded.
const DefaultLimit = 50000

// Options selects the telemetry window.
type Options struct {
	Path      string
	Since     time.Time
	Until     time.Time
	SessionID string
	Limit     int
}

// DefaultPath returns the conventional OpenCode session database path. The
// OPENCODE_DB environment variable wins so a test or an operator can point at a
// copy without touching the live store.
func DefaultPath(getenv func(string) string) string {
	if getenv != nil {
		if path := strings.TrimSpace(getenv("OPENCODE_DB")); path != "" {
			return path
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	if getenv != nil {
		if dataHome := strings.TrimSpace(getenv("XDG_DATA_HOME")); dataHome != "" {
			return filepath.Join(dataHome, "opencode", "opencode.db")
		}
	}
	return filepath.Join(home, ".local", "share", "opencode", "opencode.db")
}

// Read loads the telemetry window. A missing database is an error; an empty
// window is not.
func Read(ctx context.Context, options Options) (harnesscontract.Telemetry, error) {
	path := strings.TrimSpace(options.Path)
	if path == "" {
		return harnesscontract.Telemetry{}, fmt.Errorf("OpenCode session database path is required")
	}
	if _, err := os.Stat(path); err != nil {
		return harnesscontract.Telemetry{}, fmt.Errorf("open OpenCode session database %s: %w", path, err)
	}
	limit := options.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	until := options.Until
	if until.IsZero() {
		until = time.Now()
	}
	since := options.Since
	if since.IsZero() {
		since = until.AddDate(0, 0, -30)
	}

	if since.After(until) {
		return harnesscontract.Telemetry{}, fmt.Errorf("OpenCode window start is after its end")
	}
	db, err := sql.Open("sqlite", readOnlyDSN(path))
	if err != nil {
		return harnesscontract.Telemetry{}, fmt.Errorf("open OpenCode session database: %w", err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)

	telemetry := harnesscontract.Telemetry{}
	if err := readTurns(ctx, db, options, since, until, limit, &telemetry); err != nil {
		return harnesscontract.Telemetry{}, err
	}
	if err := readSessions(ctx, db, options, since, until, limit, &telemetry); err != nil {
		return harnesscontract.Telemetry{}, err
	}
	return telemetry, nil
}

func readOnlyDSN(path string) string {
	// mode=ro prevents every write path. query_only is a second guard in case a
	// driver or pragma path ignores the URI mode.
	location := url.URL{Scheme: "file", Path: path}
	values := location.Query()
	values.Set("mode", "ro")
	values.Add("_pragma", "query_only(1)")
	values.Add("_pragma", "busy_timeout(3000)")
	location.RawQuery = values.Encode()
	return location.String()
}

func readTurns(ctx context.Context, db *sql.DB, options Options, since, until time.Time, limit int, telemetry *harnesscontract.Telemetry) error {
	// A compaction row carries no model or agent of its own; the session owns
	// them. Joining here keeps the compaction attributed to the identity that
	// actually paid for it instead of an "unknown" bucket.
	query := `SELECT m.session_id, m.type, m.data, s.agent, s.model
		FROM session_message m
		LEFT JOIN session_v2 s ON s.id = m.session_id AND s.time_updated <= ?
		WHERE m.type IN ('assistant', 'compaction')
		  AND m.time_created >= ? AND m.time_created <= ? AND m.time_updated <= ?
		  AND (? = '' OR m.session_id = ?)
		ORDER BY m.time_created DESC
		LIMIT ?`
	rows, err := db.QueryContext(ctx, query, until.UnixMilli(), since.UnixMilli(), until.UnixMilli(), until.UnixMilli(), strings.TrimSpace(options.SessionID), strings.TrimSpace(options.SessionID), limit)
	if err != nil {
		return fmt.Errorf("read OpenCode session messages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var sessionID, kind, data string
		var sessionAgent, sessionModel sql.NullString
		if err := rows.Scan(&sessionID, &kind, &data, &sessionAgent, &sessionModel); err != nil {
			return fmt.Errorf("scan OpenCode session message: %w", err)
		}
		var message sessionMessage
		if err := json.Unmarshal([]byte(data), &message); err != nil {
			continue // A partially-written record is not a reason to lose the window.
		}
		model, provider := decodeModel(sessionModel.String)
		switch kind {
		case "assistant":
			turn := message.turn(sessionID)
			inheritIdentity(&turn.Agent, &turn.Model, &turn.Provider, sessionAgent.String, model, provider)
			telemetry.Turns = append(telemetry.Turns, turn)
		case "compaction":
			compaction := message.compaction(sessionID)
			inheritIdentity(&compaction.Agent, &compaction.Model, &compaction.Provider, sessionAgent.String, model, provider)
			telemetry.Compactions = append(telemetry.Compactions, compaction)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read OpenCode session messages: %w", err)
	}
	return nil
}

func readSessions(ctx context.Context, db *sql.DB, options Options, since, until time.Time, limit int, telemetry *harnesscontract.Telemetry) error {
	// A session row contains lifetime totals. Only include snapshots fully
	// inside the window. Individual turns are selected independently.
	query := `SELECT id, parent_id, agent, model, cost,
			tokens_input, tokens_output, tokens_reasoning, tokens_cache_read, tokens_cache_write,
			time_created, time_updated
		FROM session_v2
		WHERE time_created >= ? AND time_created <= ? AND time_updated <= ?
		  AND (? = '' OR id = ?)
		ORDER BY time_updated DESC
		LIMIT ?`
	rows, err := db.QueryContext(ctx, query, since.UnixMilli(), until.UnixMilli(), until.UnixMilli(), strings.TrimSpace(options.SessionID), strings.TrimSpace(options.SessionID), limit)
	if err != nil {
		return fmt.Errorf("read OpenCode sessions: %w", err)
	}
	defer rows.Close()
	compactions := map[string]int{}
	for _, compaction := range telemetry.Compactions {
		compactions[compaction.SessionID]++
	}
	for rows.Next() {
		var (
			id                       string
			modelJSON                sql.NullString
			parentID, agent          sql.NullString
			cost                     float64
			input, output, reasoning int
			cacheRead, cacheWrite    int
			created, updated         int64
		)
		if err := rows.Scan(&id, &parentID, &agent, &modelJSON, &cost, &input, &output, &reasoning, &cacheRead, &cacheWrite, &created, &updated); err != nil {
			return fmt.Errorf("scan OpenCode session: %w", err)
		}
		model, provider := decodeModel(modelJSON.String)
		telemetry.Sessions = append(telemetry.Sessions, harnesscontract.SessionRecord{
			ID:          id,
			ParentID:    parentID.String,
			Agent:       agent.String,
			Model:       model,
			Provider:    provider,
			Cost:        cost,
			Compactions: compactions[id],
			Usage: harnesscontract.Usage{
				InputTokens:       input,
				OutputTokens:      output,
				ReasoningTokens:   reasoning,
				CachedInputTokens: cacheRead,
				CacheWriteTokens:  cacheWrite,
			},
			CreatedAt: time.UnixMilli(created),
			UpdatedAt: time.UnixMilli(updated),
		})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("read OpenCode sessions: %w", err)
	}
	return nil
}

type sessionMessage struct {
	Time struct {
		Created    int64 `json:"created"`
		FirstToken int64 `json:"firstToken"`
		Streamed   int64 `json:"streamed"`
		Completed  int64 `json:"completed"`
	} `json:"time"`
	Agent   string      `json:"agent"`
	Model   modelRef    `json:"model"`
	Content []part      `json:"content"`
	Finish  string      `json:"finish"`
	Error   *messageErr `json:"error"`
	Cost    float64     `json:"cost"`
	Tokens  tokenCounts `json:"tokens"`
	Status  string      `json:"status"`
	Reason  string      `json:"reason"`
}

type modelRef struct {
	ID         string `json:"id"`
	ProviderID string `json:"providerID"`
}

type part struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Name  string `json:"name"`
	State *struct {
		Metadata struct {
			Exit json.RawMessage `json:"exit"`
		} `json:"metadata"`
		Status string      `json:"status"`
		Error  *messageErr `json:"error"`
	} `json:"state"`
	Time struct {
		Created   int64 `json:"created"`
		Ran       int64 `json:"ran"`
		Completed int64 `json:"completed"`
	} `json:"time"`
}

type messageErr struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type tokenCounts struct {
	Input     int `json:"input"`
	Output    int `json:"output"`
	Reasoning int `json:"reasoning"`
	Cache     struct {
		Read  int `json:"read"`
		Write int `json:"write"`
	} `json:"cache"`
}

func (m sessionMessage) turn(sessionID string) harnesscontract.TurnRecord {
	model, provider := modelName(m.Model)
	record := harnesscontract.TurnRecord{
		SessionID:       sessionID,
		Agent:           m.Agent,
		Model:           model,
		Provider:        provider,
		FinishReason:    m.Finish,
		Error:           errorMessage(m.Error),
		ErrorType:       errorType(m.Error),
		Usage:           m.usage(),
		ReasoningTokens: m.Tokens.Reasoning,
		Cost:            m.Cost,
		DurationMS:      m.durationMS(),
		At:              time.UnixMilli(m.Time.Created),
	}
	earliestTool, latestTool := int64(0), int64(0)
	for _, content := range m.Content {
		switch content.Type {
		case "text":
			if strings.TrimSpace(content.Text) != "" {
				record.HasText = true
			}
		case "tool":
			call := harnesscontract.ToolCallRecord{Name: content.Name, Status: "completed"}
			if content.State != nil {
				if content.State.Status != "" {
					call.Status = content.State.Status
				}
				call.Error = errorMessage(content.State.Error)
				call.ErrorType = errorType(content.State.Error)
				// OpenCode marks a finished shell invocation completed even
				// when the process failed. Keep provider errors distinct.
				if call.Status == "completed" && content.State.Error == nil && (call.Name == "shell" || call.Name == "bash") {
					var code int
					if json.Unmarshal(content.State.Metadata.Exit, &code) == nil && code != 0 {
						call.Status, call.ErrorType = "error", "shell_exit"
						call.Error = fmt.Sprintf("%s exited with code %d", call.Name, code)
					}
				}
			}
			if duration, start, end := content.toolWindow(); duration > 0 {
				call.DurationMS = duration
				if earliestTool == 0 || start < earliestTool {
					earliestTool = start
				}
				if end > latestTool {
					latestTool = end
				}
			}
			record.ToolCalls = append(record.ToolCalls, call)
		}
	}
	record.HasToolCalls = len(record.ToolCalls) > 0
	record.Phases = m.phases(earliestTool, latestTool)
	return record
}

// toolWindow returns the observed execution duration and boundary for one tool
// part. A running tool has a start and sometimes a `ran` timestamp but no
// completion; the latest observed boundary is used so an in-flight tool does
// not erase the phase.
func (p part) toolWindow() (duration, start, end int64) {
	start = p.Time.Created
	switch {
	case p.Time.Completed >= start && start > 0:
		end = p.Time.Completed
	case p.Time.Ran >= start && start > 0:
		end = p.Time.Ran
	default:
		return 0, 0, 0
	}
	return end - start, start, end
}

// phases computes the disjoint latency breakdown from the harness's own
// timestamps. Missing timestamps yield nil rather than a fabricated zero: an
// unmeasured turn must stay distinguishable from a zero-latency one.
func (m sessionMessage) phases(earliestTool, latestTool int64) *harnesscontract.TurnPhases {
	created, first, streamed, completed := m.Time.Created, m.Time.FirstToken, m.Time.Streamed, m.Time.Completed
	if created <= 0 || first < created {
		return nil
	}
	phases := &harnesscontract.TurnPhases{FirstTokenMS: first - created}
	if completed < first {
		// An in-flight turn still has a meaningful first-token and streaming
		// measurement. Reporting them is honest; fabricating a completion or a
		// zero duration is not.
		if streamed >= first {
			phases.GenerationMS = streamed - first
			return phases
		}
		return nil
	}
	if earliestTool > 0 && latestTool >= earliestTool {
		if earliestTool > first {
			phases.GenerationMS = earliestTool - first
		}
		phases.ToolMS = latestTool - earliestTool
		if completed >= latestTool {
			phases.SettlementMS = completed - latestTool
		}
		return phases
	}
	phases.GenerationMS = completed - first
	return phases
}

func (m sessionMessage) compaction(sessionID string) harnesscontract.CompactionRecord {
	model, provider := modelName(m.Model)
	return harnesscontract.CompactionRecord{
		SessionID: sessionID,
		Agent:     m.Agent,
		Model:     model,
		Provider:  provider,
		Status:    m.Status,
		Reason:    m.Reason,
		Error:     errorMessage(m.Error),
		ErrorType: errorType(m.Error),
		Usage:     m.usage(),
		Cost:      m.Cost,
		At:        time.UnixMilli(m.Time.Created),
	}
}

// durationMS is the end-to-end time the harness recorded for the turn. An
// in-flight or malformed row has no completion time and reports zero, never a
// negative duration.
func (m sessionMessage) durationMS() int64 {
	if m.Time.Created <= 0 || m.Time.Completed <= m.Time.Created {
		return 0
	}
	return m.Time.Completed - m.Time.Created
}

func (m sessionMessage) usage() harnesscontract.Usage {
	return harnesscontract.Usage{
		InputTokens:       m.Tokens.Input,
		CachedInputTokens: m.Tokens.Cache.Read,
		CacheWriteTokens:  m.Tokens.Cache.Write,
		OutputTokens:      m.Tokens.Output,
		ReasoningTokens:   m.Tokens.Reasoning,
	}
}

func errorMessage(err *messageErr) string {
	if err == nil {
		return ""
	}
	if strings.TrimSpace(err.Message) != "" {
		return err.Message
	}
	return err.Type
}

func errorType(err *messageErr) string {
	if err == nil {
		return ""
	}
	return err.Type
}

func modelName(ref modelRef) (string, string) {
	return harnesscontract.NormalizeModelID(ref.ID, ref.ProviderID)
}

// inheritIdentity fills fields a message does not carry from its session. The
// message wins when present; the session is the fallback, never an override.
func inheritIdentity(agent, model, provider *string, sessionAgent, sessionModel, sessionProvider string) {
	if strings.TrimSpace(*agent) == "" {
		*agent = strings.TrimSpace(sessionAgent)
	}
	if strings.TrimSpace(*model) == "" {
		*model = strings.TrimSpace(sessionModel)
	}
	if strings.TrimSpace(*provider) == "" {
		*provider = strings.TrimSpace(sessionProvider)
	}
}

func decodeModel(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return "", ""
	}
	var ref modelRef
	if err := json.Unmarshal([]byte(raw), &ref); err != nil {
		return raw, ""
	}
	return modelName(ref)
}
