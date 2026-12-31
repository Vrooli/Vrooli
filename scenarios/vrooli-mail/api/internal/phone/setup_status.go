package phone

import (
	"context"
	"time"
)

// Setup step statuses. These strings are part of the published setup-status
// contract and must not change once a UX consumes them.
const (
	StepDone    = "done"
	StepTodo    = "todo"
	StepBlocked = "blocked"
)

// Setup step identifiers. These match the guided-setup step vocabulary the
// UX consumes (ui/src/features/channels/steps.ts). Stable contract values.
const (
	StepMacSignedIn         = "mac_signed_in"
	StepFullDiskAccess      = "full_disk_access"
	StepForwarding          = "forwarding"
	StepForwardingCode      = "forwarding_code"
	StepShortcutsAutomation = "shortcuts_automation"
	StepShortcutsWebhook    = "shortcuts_webhook"
	StepKDEConnectPair      = "kde_connect_pair"
	StepSMSAccess           = "sms_access"
	StepCodeReceived        = "code_received"
)

// SetupStep is one guided-setup step.
type SetupStep struct {
	ID     string
	Status string
	Detail string
}

// SetupStatus is the guided-setup contract the UX consumes. Field names are
// stable once published.
type SetupStatus struct {
	Platform          string
	Steps             []SetupStep
	MessagesSignedIn  bool
	ForwardingEnabled bool
	FDAGranted        bool
	LastMessageAt     int64
	Ready             bool
}

// ReaderStatus is a host-readiness snapshot reported by a reader run on the
// macOS node. It carries no message content.
type ReaderStatus struct {
	Platform          string
	NodeID            string
	ReportedUnixMS    int64
	ReaderAvailable   bool
	MessagesSignedIn  bool
	ForwardingEnabled bool
	FDAGranted        bool
	LastMessageUnixMS int64
	Detail            string
}

// ReaderStatusStore persists the latest reader diagnosis per platform.
type ReaderStatusStore struct {
	DB  SQLExecutor
	Now func() time.Time
}

func (s ReaderStatusStore) Save(ctx context.Context, st ReaderStatus) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO phone_reader_status (platform, node_id, reported_unix_ms, reader_available, messages_signed_in, forwarding_enabled, fda_granted, last_message_unix_ms, detail)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(platform) DO UPDATE SET node_id=excluded.node_id, reported_unix_ms=excluded.reported_unix_ms, reader_available=excluded.reader_available, messages_signed_in=excluded.messages_signed_in, forwarding_enabled=excluded.forwarding_enabled, fda_granted=excluded.fda_granted, last_message_unix_ms=excluded.last_message_unix_ms, detail=excluded.detail`,
		NormalizePlatform(st.Platform), st.NodeID, st.ReportedUnixMS, boolInt(st.ReaderAvailable), boolInt(st.MessagesSignedIn), boolInt(st.ForwardingEnabled), boolInt(st.FDAGranted), st.LastMessageUnixMS, st.Detail)
	return err
}

func (s ReaderStatusStore) Get(ctx context.Context, platform string) (ReaderStatus, bool, error) {
	var st ReaderStatus
	var available, signedIn, forwarding, fda int
	err := s.DB.QueryRowContext(ctx, `SELECT platform, node_id, reported_unix_ms, reader_available, messages_signed_in, forwarding_enabled, fda_granted, last_message_unix_ms, detail FROM phone_reader_status WHERE platform = ?`, NormalizePlatform(platform)).
		Scan(&st.Platform, &st.NodeID, &st.ReportedUnixMS, &available, &signedIn, &forwarding, &fda, &st.LastMessageUnixMS, &st.Detail)
	if err != nil {
		return ReaderStatus{}, false, nil
	}
	st.ReaderAvailable = available == 1
	st.MessagesSignedIn = signedIn == 1
	st.ForwardingEnabled = forwarding == 1
	st.FDAGranted = fda == 1
	return st, true, nil
}

func boolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

// SetupInputs are the facts BuildSetupStatus composes into per-step state.
type SetupInputs struct {
	Platform          string
	AccountRegistered bool
	IngestConfigured  bool
	Reader            *ReaderStatus
	LastMessageAtMS   int64
	Now               time.Time
}

// BuildSetupStatus composes the published setup-status contract. The step
// vocabulary is the UX's guided-setup vocabulary: the iOS path drives
// readiness from the macOS reader (Messages sign-in, Full Disk Access, Text
// Message Forwarding) and the no-Mac/Android paths from a forwarder webhook.
func BuildSetupStatus(in SetupInputs) SetupStatus {
	platform := NormalizePlatform(in.Platform)
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	recent := in.LastMessageAtMS > 0 && now.UnixMilli()-in.LastMessageAtMS <= int64(24*time.Hour/time.Millisecond)

	out := SetupStatus{Platform: platform}
	if in.Reader != nil {
		out.MessagesSignedIn = in.Reader.MessagesSignedIn
		out.ForwardingEnabled = in.Reader.ForwardingEnabled
		out.FDAGranted = in.Reader.FDAGranted
		if in.Reader.LastMessageUnixMS > 0 {
			out.LastMessageAt = in.Reader.LastMessageUnixMS / 1000
		}
	}
	if in.LastMessageAtMS > 0 {
		if secs := in.LastMessageAtMS / 1000; secs > out.LastMessageAt {
			out.LastMessageAt = secs
		}
	}

	readerAvailable := in.Reader != nil && in.Reader.ReaderAvailable
	readerDetail := "macOS reader unavailable"
	if in.Reader != nil && in.Reader.Detail != "" {
		readerDetail = in.Reader.Detail
	}

	if platform == PlatformIOS {
		out.Steps = append(out.Steps,
			SetupStep{ID: StepMacSignedIn, Status: readerSignal(in.Reader != nil, readerAvailable, out.MessagesSignedIn), Detail: readerStepDetail(in.Reader != nil, readerAvailable, out.MessagesSignedIn, readerDetail, "Messages signed in", "sign in to Messages on the Mac")},
			SetupStep{ID: StepFullDiskAccess, Status: readerSignal(in.Reader != nil, readerAvailable, out.FDAGranted), Detail: readerStepDetail(in.Reader != nil, readerAvailable, out.FDAGranted, readerDetail, "chat.db readable", "grant Full Disk Access to the reader")},
			SetupStep{ID: StepForwarding, Status: doneIf(out.ForwardingEnabled), Detail: detailIf(out.ForwardingEnabled, "Text Message Forwarding evidenced", "enable Text Message Forwarding on the paired iPhone")},
			SetupStep{ID: StepForwardingCode, Status: doneIf(out.ForwardingEnabled), Detail: detailIf(out.ForwardingEnabled, "forwarded SMS code received", "forwarded SMS has not been seen yet")},
			SetupStep{ID: StepShortcutsAutomation, Status: doneIf(recent), Detail: detailIf(recent, "a message arrived through a forwarder", "no forwarded message received yet")},
			SetupStep{ID: StepShortcutsWebhook, Status: doneIf(in.IngestConfigured), Detail: detailIf(in.IngestConfigured, "inbound webhook configured", "configure the inbound forwarder webhook")},
		)
	} else {
		out.Steps = append(out.Steps,
			SetupStep{ID: StepKDEConnectPair, Status: doneIf(recent), Detail: detailIf(recent, "phone messages reach the desktop", "pair the phone or install a forwarder")},
			SetupStep{ID: StepSMSAccess, Status: doneIf(in.IngestConfigured || recent), Detail: detailIf(in.IngestConfigured || recent, "message access confirmed", "configure a forwarder webhook")},
		)
	}
	out.Steps = append(out.Steps, SetupStep{ID: StepCodeReceived, Status: doneIf(recent), Detail: detailIf(recent, "recent message captured", "no message captured in the last 24 hours")})

	out.Ready = true
	for _, step := range out.Steps {
		if step.Status != StepDone {
			out.Ready = false
			break
		}
	}
	return out
}

// readerSignal reports a reader-derived step. A missing reader report is
// blocked (the service cannot witness the Mac at all); an unavailable reader
// is blocked with its own reason; otherwise the boolean decides.
func readerSignal(hasReport, available, ok bool) string {
	if !hasReport || !available {
		return StepBlocked
	}
	return doneIf(ok)
}

func readerStepDetail(hasReport, available, ok bool, blockedDetail, done, todo string) string {
	if !hasReport {
		return "no reader report from the macOS node; run the reader diagnostic"
	}
	if !available {
		return blockedDetail
	}
	return detailIf(ok, done, todo)
}

func doneIf(ok bool) string {
	if ok {
		return StepDone
	}
	return StepTodo
}

func detailIf(ok bool, done, todo string) string {
	if ok {
		return done
	}
	return todo
}
