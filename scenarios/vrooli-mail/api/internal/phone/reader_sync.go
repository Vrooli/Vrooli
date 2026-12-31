package phone

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// The reader is a CLI verb that runs ON the phone's bridge node (the macOS
// machine whose Messages database holds the phone's messages). The node cannot
// reach this API — it is localhost-bound — so the control plane dispatches the
// verb through Vrooli Bridge, receives the reader's stdout, and ingests it
// here. Nothing about the node's transport lives in this package: the Relay
// seam is the only dependency, and production supplies the bridge relay.
const (
	// ReaderScenario owns the reader verb; the bridge admits the verb from this
	// scenario's CLI manifest (governance effect read, run_eligible true).
	ReaderScenario = "vrooli-mail"
	// ReaderCommand is the admitted CLI verb the node runs.
	ReaderCommand = "vrooli-mail phone reader"

	// ReaderSyncDefaultLimit bounds how many recent messages one sync reads.
	ReaderSyncDefaultLimit = 50
	// ReaderSyncMaxLimit is the reader's own hard ceiling.
	ReaderSyncMaxLimit = 200
	// ReaderSyncDefaultTimeout bounds one relay dispatch end to end.
	ReaderSyncDefaultTimeout = 90 * time.Second

	// RelayOutcomeCompleted is the bridge relay outcome that means the node ran
	// the command and its stdout was returned. Anything else is a failure: the
	// caller must never treat a partial or refused run as a clean read.
	RelayOutcomeCompleted = "RELAY_CALL_OUTCOME_COMPLETED"
)

// RelayResult is the outcome of one relayed command. Data is the command's
// stdout; the caller owns parsing it.
type RelayResult struct {
	Outcome   string
	ExitCode  int32
	Data      []byte
	Route     string
	LatencyMS uint64
}

// RelayRequest asks the bridge to run one admitted command on a node.
type RelayRequest struct {
	NodeID   string
	Scenario string
	Command  string
	Args     []string
	Timeout  time.Duration
}

// Relay dispatches one admitted command to a bridge node. It is the single
// transport seam the reader sync depends on; tests supply a fake that returns a
// captured reader report.
type Relay interface {
	Call(ctx context.Context, req RelayRequest) (RelayResult, error)
}

// ReaderDiagnosis is the host-readiness half of the reader's report. It carries
// no message content.
type ReaderDiagnosis struct {
	ReaderAvailable   bool  `json:"reader_available"`
	MessagesSignedIn  bool  `json:"messages_signed_in"`
	ForwardingEnabled bool  `json:"forwarding_enabled"`
	FDAGranted        bool  `json:"fda_granted"`
	LastMessageUnixMS int64 `json:"last_message_unix_ms"`
	// SelfNumber is the device's own phone number, as derived by the reader
	// from chat.db. It is empty when the reader could not derive one.
	SelfNumber string `json:"self_number"`
	Detail     string `json:"detail"`
}

// ReaderMessage is one message the reader read from the node. Body is captured
// text and is untrusted.
type ReaderMessage struct {
	MessageID      string `json:"message_id"`
	Source         string `json:"source"`
	Sender         string `json:"sender"`
	ReceivedUnixMS int64  `json:"received_unix_ms"`
	Body           string `json:"body"`
	Platform       string `json:"platform"`
}

// ReaderOutput is the reader's stdout JSON. Diagnosis is a pointer so a payload
// with no diagnosis object is rejected rather than read as a clean report.
type ReaderOutput struct {
	Diagnosis *ReaderDiagnosis `json:"diagnosis"`
	Messages  []ReaderMessage  `json:"messages"`
}

var (
	// ErrReaderSyncUnconfigured means the phone channel has no bridge node to
	// read from. It fails closed and names the configuration that is missing.
	ErrReaderSyncUnconfigured = errors.New("phone reader sync is not configured: set VROOLI_MAIL_PHONE_NODE_ID to the bridge node that hosts the macOS reader")
	// ErrReaderSyncUnavailable means the node could not be reached, the relay
	// did not complete, or its report could not be read. The store is untouched.
	ErrReaderSyncUnavailable = errors.New("phone reader sync could not complete through the phone's bridge node")
	// ErrReaderSyncInvalid means the request named an account the channel cannot
	// resolve. It is a caller-side mistake, not a node problem.
	ErrReaderSyncInvalid = errors.New("phone reader sync request is invalid")
	// ErrReaderSyncFailed means the node answered with a usable report but it
	// could not be stored.
	ErrReaderSyncFailed = errors.New("phone reader sync could not ingest the reader's report")
)

// ParseReaderOutput decodes the reader's JSON report. Unknown fields are
// tolerated so a reader that grows a field does not break ingestion; a missing
// diagnosis object is not.
func ParseReaderOutput(data []byte) (ReaderOutput, error) {
	var out ReaderOutput
	if err := json.NewDecoder(bytes.NewReader(data)).Decode(&out); err != nil {
		return ReaderOutput{}, fmt.Errorf("%w: reader report is not valid JSON: %v", ErrReaderSyncUnavailable, err)
	}
	if out.Diagnosis == nil {
		return ReaderOutput{}, fmt.Errorf("%w: reader report has no diagnosis", ErrReaderSyncUnavailable)
	}
	return out, nil
}

// SyncResult reports what one sync read and stored. It never carries a message
// body or a code.
type SyncResult struct {
	AccountID         string
	NodeID            string
	ReaderAvailable   bool
	MessagesRead      int
	MessagesIngested  int
	MessagesDuplicate int
	// AccountAddress is the account's address after the sync. When the reader
	// discovered the device's own number and the account had no real address,
	// the sync corrects the address to it, and this is that number.
	AccountAddress string
}

// SyncService runs the macOS reader on the phone's bridge node and ingests its
// report: the diagnosis updates the stored host readiness, and each message is
// captured and deduplicated by message id.
//
// It never stores a verification code as a credential. Codes arrive as ordinary
// captured text and are extracted on demand by PhoneCodeService, which is why
// the reader is dispatched with code redaction off.
type SyncService struct {
	Relay    Relay
	Accounts Repository
	Messages MessageStore
	Statuses ReaderStatusStore
	// NodeID is the bridge node that hosts the reader (VROOLI_MAIL_PHONE_NODE_ID).
	NodeID  string
	Timeout time.Duration
	Now     func() time.Time
}

func (s SyncService) now() time.Time {
	if s.Now == nil {
		return time.Now()
	}
	return s.Now()
}

// Configured reports whether the sync has everything it needs to run. It is the
// single question the API asks to decide between running and failing closed.
func (s SyncService) Configured() bool {
	return s.Relay != nil && s.Accounts != nil && s.Messages.DB != nil && s.Statuses.DB != nil && strings.TrimSpace(s.NodeID) != ""
}

// Sync dispatches the reader and ingests its report for one account.
func (s SyncService) Sync(ctx context.Context, accountID string, limit int) (SyncResult, error) {
	if !s.Configured() {
		return SyncResult{}, ErrReaderSyncUnconfigured
	}
	account, err := s.resolveAccount(ctx, accountID)
	if err != nil {
		return SyncResult{}, err
	}
	if limit <= 0 {
		limit = ReaderSyncDefaultLimit
	}
	if limit > ReaderSyncMaxLimit {
		limit = ReaderSyncMaxLimit
	}
	timeout := s.Timeout
	if timeout <= 0 {
		timeout = ReaderSyncDefaultTimeout
	}
	nodeID := strings.TrimSpace(s.NodeID)

	relayed, err := s.Relay.Call(ctx, RelayRequest{
		NodeID:   nodeID,
		Scenario: ReaderScenario,
		Command:  ReaderCommand,
		// Codes must be UNREDACTED here: the store answers WaitForPhoneCode from
		// captured bodies, and it treats a body as untrusted text, never as a
		// credential.
		Args:    []string{"--json", "--limit", strconv.Itoa(limit), "--redact-codes", "false"},
		Timeout: timeout,
	})
	if err != nil {
		return SyncResult{}, fmt.Errorf("%w: %v", ErrReaderSyncUnavailable, err)
	}
	if relayed.Outcome != RelayOutcomeCompleted || relayed.ExitCode != 0 {
		return SyncResult{}, fmt.Errorf("%w: relay outcome %s (exit %d)", ErrReaderSyncUnavailable, relayed.Outcome, relayed.ExitCode)
	}

	report, err := ParseReaderOutput(relayed.Data)
	if err != nil {
		return SyncResult{}, err
	}

	// Store the host readiness first: even when no message is captured, the
	// setup status should describe the Mac accurately.
	if err := s.Statuses.Save(ctx, ReaderStatus{
		Platform:          PlatformIOS,
		NodeID:            nodeID,
		ReportedUnixMS:    s.now().UnixMilli(),
		ReaderAvailable:   report.Diagnosis.ReaderAvailable,
		MessagesSignedIn:  report.Diagnosis.MessagesSignedIn,
		ForwardingEnabled: report.Diagnosis.ForwardingEnabled,
		FDAGranted:        report.Diagnosis.FDAGranted,
		LastMessageUnixMS: report.Diagnosis.LastMessageUnixMS,
		Detail:            report.Diagnosis.Detail,
	}); err != nil {
		return SyncResult{}, fmt.Errorf("%w: store reader status: %v", ErrReaderSyncFailed, err)
	}

	out := SyncResult{
		AccountID:       account.ID,
		NodeID:          nodeID,
		ReaderAvailable: report.Diagnosis.ReaderAvailable,
		MessagesRead:    len(report.Messages),
		AccountAddress:  account.Address,
	}

	// The account address is the channel's own number. When it is empty or still
	// a placeholder and the reader derived the device's real number from
	// chat.db, correct it here. This is the only place the address is written
	// from the reader, and it never touches the account's credential binding.
	if self := strings.TrimSpace(report.Diagnosis.SelfNumber); self != "" && addressIsPlaceholder(account.Address) {
		if err := s.Accounts.SetAddress(ctx, account.ID, self); err != nil {
			return out, fmt.Errorf("%w: set account address: %v", ErrReaderSyncFailed, err)
		}
		out.AccountAddress = self
	}

	for _, item := range report.Messages {
		message := Message{
			AccountID:      account.ID,
			MessageID:      strings.TrimSpace(item.MessageID),
			Source:         strings.TrimSpace(item.Source),
			Sender:         strings.TrimSpace(item.Sender),
			ReceivedUnixMS: item.ReceivedUnixMS,
			Body:           strings.TrimSpace(item.Body),
			Platform:       NormalizePlatform(item.Platform),
		}
		if message.MessageID == "" || message.Sender == "" || message.Body == "" {
			// The reader never returns an empty identity, sender, or body; skip
			// rather than fail the whole sync on one malformed row.
			continue
		}
		inserted, err := s.Messages.IngestNew(ctx, message)
		if err != nil {
			return out, fmt.Errorf("%w: capture message: %v", ErrReaderSyncFailed, err)
		}
		if inserted {
			out.MessagesIngested++
		} else {
			out.MessagesDuplicate++
		}
	}
	return out, nil
}

// placeholderAddressPrefix is the reserved 555-01xx fictional range the phone
// channel was seeded with before it knew the device's real number. Any address
// in it, or an empty one, is a placeholder the reader may correct.
const placeholderAddressPrefix = "+1555"

// addressIsPlaceholder reports whether an account address carries no real
// number: it is empty, or still in the reserved fictional 555-01xx range.
func addressIsPlaceholder(address string) bool {
	trimmed := strings.TrimSpace(address)
	return trimmed == "" || strings.HasPrefix(trimmed, placeholderAddressPrefix)
}

// resolveAccount returns the account captured messages belong to. An explicit
// id must exist; an empty id is allowed only when exactly one account is
// registered, so a single-phone installation needs no extra configuration.
func (s SyncService) resolveAccount(ctx context.Context, accountID string) (Account, error) {
	if id := strings.TrimSpace(accountID); id != "" {
		account, err := s.Accounts.Get(ctx, id)
		if err != nil {
			return Account{}, fmt.Errorf("%w: no such phone account", ErrReaderSyncInvalid)
		}
		return account, nil
	}
	all, err := s.Accounts.List(ctx)
	if err != nil {
		return Account{}, fmt.Errorf("%w: list phone accounts: %v", ErrReaderSyncFailed, err)
	}
	if len(all) != 1 {
		return Account{}, fmt.Errorf("%w: %d phone accounts are registered; pass an account id", ErrReaderSyncInvalid, len(all))
	}
	return all[0], nil
}
