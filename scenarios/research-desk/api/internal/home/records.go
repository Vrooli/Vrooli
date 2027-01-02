package home

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Record file names inside a commission folder (FILE-CONTRACT.md §1).
const (
	CharterFile    = "README.md"
	StanceFile     = "STANCE-MESSAGE.txt"
	KernelFile     = "KERNEL.txt"
	PacketFile     = "PACKET.json"
	LaunchFile     = "LAUNCH.json"
	OperatorFile   = "OPERATOR.md"
	StateFile      = "STATE.md"
	LedgerFile     = "LEDGER.md"
	BaselineFile   = "BASELINE.json"
	SettlementFile = "SETTLEMENT.json"
	CloseoutFile   = "CLOSEOUT.json"
	// ClosureFile is the free-form closure record cohorts wrote before
	// SETTLEMENT.json existed.
	ClosureFile = "CLOSURE.json"
)

// LaunchSchema and PacketSchema are the schema ids of the two JSON records.
const (
	LaunchSchema     = "research-desk.launch/v1"
	PacketSchema     = "research-desk.packet/v1"
	SettlementSchema = "research-desk.settlement/v1"
)

// HistoricalSettlement records the commission's historical disposition.
// It is intentionally independent of the live worker/session state.
type HistoricalSettlement struct {
	Schema        string     `json:"schema"`
	CommissionID  string     `json:"commission_id"`
	Status        string     `json:"status"`
	AsOf          time.Time  `json:"as_of"`
	ActivityStart *time.Time `json:"activity_start,omitempty"`
	ActivityEnd   *time.Time `json:"activity_end,omitempty"`
	RecordedAt    time.Time  `json:"recorded_at"`
	RecordedBy    string     `json:"recorded_by"`
	Reason        string     `json:"reason"`
	Evidence      []string   `json:"evidence"`
	// Owner and Next say who acts and what the topic does next; an
	// incomplete disposition needs both (FILE-CONTRACT.md §3a).
	Owner        string `json:"owner,omitempty"`
	Next         string `json:"next,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
}

type HistoricalStatus string

// Settlement statuses. landed, incomplete and superseded are the
// dispositions closeout.py settle writes; the older four keep their recorded
// meaning (closed reads as landed, closed_partial as incomplete,
// continued_elsewhere as superseded, prepared as never started).
const (
	SettledLanded                HistoricalStatus = "landed"
	SettledIncomplete            HistoricalStatus = "incomplete"
	SettledSuperseded            HistoricalStatus = "superseded"
	HistoricalPrepared           HistoricalStatus = "prepared"
	HistoricalClosed             HistoricalStatus = "closed"
	HistoricalClosedPartial      HistoricalStatus = "closed_partial"
	HistoricalContinuedElsewhere HistoricalStatus = "continued_elsewhere"
)

// Legacy reports whether the historical-state command owns this vocabulary.
func (s HistoricalStatus) Legacy() bool {
	switch s {
	case HistoricalPrepared, HistoricalClosed, HistoricalClosedPartial, HistoricalContinuedElsewhere:
		return true
	}
	return false
}

func (s HistoricalStatus) Valid() bool {
	switch s {
	case SettledLanded, SettledIncomplete, SettledSuperseded:
		return true
	default:
		return s.Legacy()
	}
}

// Disposition is the status in the shared words: landed, incomplete,
// superseded or not-started.
func (s HistoricalStatus) Disposition() string {
	switch s {
	case HistoricalClosed:
		return string(SettledLanded)
	case HistoricalClosedPartial:
		return string(SettledIncomplete)
	case HistoricalContinuedElsewhere:
		return string(SettledSuperseded)
	case HistoricalPrepared:
		return "not-started"
	default:
		return string(s)
	}
}

// ReadHistoricalSettlement reads SETTLEMENT.json; absence is not a settlement.
func ReadHistoricalSettlement(path string) (*HistoricalSettlement, error) {
	var record HistoricalSettlement
	if err := readJSON(path, SettlementSchema, &record, func() string { return record.Schema }); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	if record.CommissionID == "" || !HistoricalStatus(record.Status).Valid() || record.AsOf.IsZero() || record.RecordedAt.IsZero() || record.RecordedBy == "" || strings.TrimSpace(record.Reason) == "" || len(record.Evidence) == 0 {
		return nil, fmt.Errorf("%s is missing required settlement fields", path)
	}
	if (record.ActivityStart == nil) != (record.ActivityEnd == nil) || (record.ActivityStart != nil && record.ActivityEnd.Before(*record.ActivityStart)) {
		return nil, fmt.Errorf("%s has an incomplete or reversed activity interval", path)
	}
	// A packet that never ran has no interval: a legacy prepared settlement,
	// or a superseded one that names the packet replacing it.
	unrun := record.Status == string(HistoricalPrepared) || (record.Status == string(SettledSuperseded) && strings.TrimSpace(record.SupersededBy) != "")
	if !unrun && record.ActivityStart == nil {
		return nil, fmt.Errorf("%s needs a cited activity interval for a completed disposition", path)
	}
	if record.Status == string(SettledIncomplete) && (strings.TrimSpace(record.Owner) == "" || strings.TrimSpace(record.Next) == "") {
		return nil, fmt.Errorf("%s records an incomplete disposition without its owner and next step", path)
	}
	return &record, nil
}

// ValidateHistoricalEvidence verifies citations stay within the research home
// and name readable regular files.
func ValidateHistoricalEvidence(researchDir string, record *HistoricalSettlement) error {
	root, err := filepath.EvalSymlinks(researchDir)
	if err != nil {
		return fmt.Errorf("resolve research home: %w", err)
	}
	for _, citation := range record.Evidence {
		if citation == "" || filepath.IsAbs(citation) || filepath.Clean(citation) != citation {
			return fmt.Errorf("%w: evidence citations must be clean paths relative to the research home", ErrInvalid)
		}
		resolved, err := filepath.EvalSymlinks(filepath.Join(researchDir, filepath.FromSlash(citation)))
		if err != nil {
			return fmt.Errorf("%w: evidence file %q cannot be read: %v", ErrInvalid, citation, err)
		}
		rel, err := filepath.Rel(root, resolved)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%w: evidence file %q is outside the research home", ErrInvalid, citation)
		}
		info, err := os.Stat(resolved)
		if err != nil || !info.Mode().IsRegular() {
			return fmt.Errorf("%w: evidence citation %q must name a regular file", ErrInvalid, citation)
		}
	}
	return nil
}

// LaunchRecord is LAUNCH.json (FILE-CONTRACT.md §3): only what cannot be
// derived from other files.
type LaunchRecord struct {
	Schema              string `json:"schema"`
	CommissionID        string `json:"commission_id"`
	LaunchedBy          string `json:"launched_by"`
	IdempotencyKey      string `json:"idempotency_key,omitempty"`
	InputRevision       string `json:"input_revision,omitempty"`
	WebConsoleSessionID string `json:"web_console_session_id,omitempty"`
	ThreadID            string `json:"thread_id,omitempty"`
	ManagerRuntime      string `json:"manager_runtime,omitempty"`
	GoalDelivery        string `json:"goal_delivery,omitempty"`
	ManagedSessionID    string `json:"managed_session_id,omitempty"`
	ManagerRunner       string `json:"manager_runner,omitempty"`
	ManagedRunID        string `json:"managed_run_id,omitempty"`
	// WebConsoleAccess is how the desk reached Web Console: "service
	// credential" or "local availability policy (no desk credential)".
	WebConsoleAccess string           `json:"web_console_access,omitempty"`
	Steps            []LaunchStep     `json:"steps"`
	Failed           *LaunchFailure   `json:"failed"`
	Discarded        *Discard         `json:"discarded"`
	Controls         []ControlEntry   `json:"controls"`
	Authority        *EffectAuthority `json:"authority,omitempty"`
	// ManagedChecks retains the owner checks offered to Agent Manager before
	// dispatch, so a retry can attribute the original acceptance.
	ManagedChecks []EffectAuthority `json:"managed_checks,omitempty"`
	// Recoveries are the desk's own acts on a halted or quota-limited goal:
	// each automatic resume and each escalation (FILE-CONTRACT.md §3,
	// SYSTEM.md §6).
	Recoveries []RecoveryEntry `json:"recoveries,omitempty"`
	// Supersedes are the commissions this launch stopped and replaced, by the
	// operator's choice; RunAlongside those it runs beside.
	Supersedes   []string `json:"supersedes,omitempty"`
	RunAlongside []string `json:"run_alongside,omitempty"`
	// SupersededBy is set on a commission a later launch replaced.
	SupersededBy string `json:"superseded_by,omitempty"`
	// NeverStarted is the operator's assertion that this commission, which
	// the desk could not prove unstarted, never started.
	NeverStarted *Assertion `json:"never_started,omitempty"`
}

// Assertion is the operator's word on a fact the desk cannot know, with
// what the desk searched.
type Assertion struct {
	At       time.Time `json:"at"`
	Evidence string    `json:"evidence"`
}

// LaunchStep is one completed step of an automatic launch.
type LaunchStep struct {
	Step string    `json:"step"`
	At   time.Time `json:"at"`
}

// LaunchFailure records the step an automatic launch stopped at.
type LaunchFailure struct {
	Step      string `json:"step"`
	Reason    string `json:"reason"`
	Cause     string `json:"cause,omitempty"`
	Operation string `json:"operation,omitempty"`
	Target    string `json:"target,omitempty"`
}

// Discard records the operator discarding a commission.
type Discard struct {
	At     time.Time `json:"at"`
	Reason string    `json:"reason"`
}

// ControlEntry records one control action typed into the session.
type ControlEntry struct {
	Action string    `json:"action"`
	At     time.Time `json:"at"`
	// Outcome says what a stop or supersede found and left: "window
	// stopped" or "no window found", and whether anything still runs.
	Outcome   string           `json:"outcome,omitempty"`
	Authority *EffectAuthority `json:"authority,omitempty"`
}

// EffectAuthority identifies the admission of the operation associated with a
// retained effect. It never holds a principal, token, or credential.
type EffectAuthority struct {
	Source         string    `json:"source"`
	ActorKind      string    `json:"actor_kind,omitempty"`
	ActorID        string    `json:"actor_id,omitempty"`
	Operation      string    `json:"operation,omitempty"`
	Target         string    `json:"target"`
	ApprovalPolicy string    `json:"approval_policy,omitempty"`
	GrantID        string    `json:"grant_id,omitempty"`
	CheckedAt      time.Time `json:"checked_at"`
}

// RecoveryEntry records one act of the desk's recovery pass on a goal that
// halted because its turn ended on an error, or that a usage limit stopped
// (Class QuotaClass, a quota stall, never a worker's): an automatic resume
// (Action "resume", typed as /goal resume) or the escalation that ends
// automatic recovery for that halt or limit (Action "escalate", nothing typed).
type RecoveryEntry struct {
	At time.Time `json:"at"`
	// TurnID is the Codex turn whose error halted or limited the goal.
	TurnID string `json:"turn_id"`
	// Class and Rule are the halt's class and matching rule in
	// packages/codex-rollout/turn_errors.json, or QuotaClass and a Quota rule.
	Class   string `json:"class"`
	Rule    string `json:"rule,omitempty"`
	Action  string `json:"action"`
	Attempt int    `json:"attempt,omitempty"`
	Outcome string `json:"outcome"`
	// GoalStatus is the goal status read back after a resume.
	GoalStatus string `json:"goal_status,omitempty"`
}

// PacketRecord is PACKET.json, written by packet.py build.
type PacketRecord struct {
	Schema          string          `json:"schema"`
	CommissionID    string          `json:"commission_id"`
	BuiltAt         string          `json:"built_at"`
	TemplateVersion string          `json:"template_version"`
	Spec            json.RawMessage `json:"spec"`
}

// PacketSpec is the subset of the packet spec the desk reads. The full spec
// is packet.py's input (FILE-CONTRACT.md §2) and is kept verbatim in
// PacketRecord.Spec.
type PacketSpec struct {
	Topics           []string `json:"topics"`
	Closeout         string   `json:"closeout"`
	StanceQuotes     []string `json:"stance_quotes"`
	AllowanceHours   int      `json:"allowance_hours"`
	SupervisorModel  string   `json:"supervisor_model"`
	SupervisorEffort string   `json:"supervisor_effort"`
	ManagerRunner    string   `json:"manager_runner"`
	ManagerRuntime   string   `json:"manager_runtime"`
	RunAlongside     []string `json:"run_alongside"`
	Supersedes       IDs      `json:"supersedes"`
}

// IDs is a spec's supersedes: a list of commission ids, read also from the
// single id or null that packets built before lists were allowed carry.
type IDs []string

// UnmarshalJSON reads null, one id or a list.
func (ids *IDs) UnmarshalJSON(data []byte) error {
	var one *string
	if err := json.Unmarshal(data, &one); err == nil {
		*ids = nil
		if one != nil && *one != "" {
			*ids = IDs{*one}
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(data, &list); err != nil {
		return fmt.Errorf("supersedes is neither a commission id nor a list of them: %w", err)
	}
	*ids = list
	return nil
}

// readJSON decodes a JSON file and checks its schema id.
func readJSON(path, schema string, into any, schemaOf func() string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	if got := schemaOf(); got != schema {
		return fmt.Errorf("%s has schema %q; expected %q", path, got, schema)
	}
	return nil
}

// ReadLaunch reads a commission's LAUNCH.json. It returns (nil, nil) when
// the file does not exist.
func ReadLaunch(path string) (*LaunchRecord, error) {
	var record LaunchRecord
	if err := readJSON(path, LaunchSchema, &record, func() string { return record.Schema }); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	return &record, nil
}

// ReadPacket reads a commission's PACKET.json and its spec subset. It returns
// (nil, nil, nil) when the file does not exist.
func ReadPacket(path string) (*PacketRecord, *PacketSpec, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	return ParsePacket(path, data)
}

// ParsePacket decodes an already captured packet without reopening its path.
func ParsePacket(path string, data []byte) (*PacketRecord, *PacketSpec, error) {
	var record PacketRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, nil, fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	if record.Schema != PacketSchema {
		return nil, nil, fmt.Errorf("%s has schema %q; expected %q", path, record.Schema, PacketSchema)
	}
	var spec PacketSpec
	if err := json.Unmarshal(record.Spec, &spec); err != nil {
		return nil, nil, fmt.Errorf("%s spec is not valid: %w", path, err)
	}
	return &record, &spec, nil
}
