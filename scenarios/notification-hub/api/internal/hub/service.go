// Package hub owns the notification lifecycle. Transport handlers, CLI
// clients, and background workers all call this package; none of them make
// routing or delivery decisions themselves.
package hub

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"notification-hub/internal/dbvalue"
)

const (
	TestRecipientID      = "recipient-e1-disposable"
	TestRecipientSubject = "e1-fixture@notification-hub.invalid"
	TestNotificationID   = "notification-e1-disposable"
	TestAskID            = "ask-e1-disposable"

	MaxAttempts       = 3
	DefaultDedupeWind = 5 * time.Minute
	// EventSaturationLimit bounds repeated notifications for one fingerprint
	// even when they arrive outside the shorter duplicate-collapse window.
	EventSaturationLimit  = 3
	EventSaturationWindow = time.Hour
	PendingSweepAfter     = 2 * time.Minute
)

var (
	ErrInvalidArgument = errors.New("invalid notification argument")
	ErrNotFound        = errors.New("notification not found")
	ErrExpired         = errors.New("ask deadline expired")
)

type Clock interface{ Now() time.Time }

type PushSubscription struct {
	ID, Endpoint, P256DH, Auth, Origin string
	// UserAgent labels the device in settings and in the app-delivery device
	// picker. It is taken from the registering request, never trusted for routing.
	UserAgent string
}

// PushMessage is the payload a browser receives. Tag collapses repeats of
// one notification; URL is the page the notification opens, relative to the
// UI's service-worker scope ("" opens the app root). Icon is an absolute,
// browser-loadable URL to the SOURCE scenario's app icon ("" lets the browser
// fall back to its own default rather than notification-hub's own icon).
type PushMessage struct {
	Title, Body, Tag, URL, Icon string
	// Navigate is set only for a scenario's own app (app delivery): the
	// absolute in-app URL a tap opens. Senders then use the Declarative Web
	// Push envelope, which iOS shows and opens without running a worker.
	Navigate string
	// Awaiting is how many asks await the recipient when the message is sent,
	// for the service worker to set the app badge to. nil when it could not be
	// counted; 0 is a real count and clears the badge. Only the hub's own app
	// gets it: another app's badge is not the hub's count.
	Awaiting *int
}

// PushSender is intentionally narrow. Production wires the RFC 8291 sender;
// tests inject deterministic senders that can fail or succeed per attempt.
type PushSender interface {
	Send(context.Context, PushSubscription, PushMessage) (string, error)
}

// SubscriptionGone is implemented by transports when a provider has
// permanently retired an endpoint (HTTP 404/410 for Web Push).
type SubscriptionGone interface {
	error
	Gone() bool
}

// RemoteDelivery is the only seam the hub needs from the fleet. Bridge owns
// machine lineage, authorization, durable dispatch, and remote run waiting;
// the hub owns the notification body and receipt shape.
type RemoteDelivery interface {
	Deliver(context.Context, string, Notification, string) (string, error)
	ChannelsStatus(context.Context, string, string) (ChannelStatus, error)
}

// ChannelDelivery delegates one-shot delivery to Switchboard's shared
// descriptor and adapter registry. Notification-hub does not own a second
// implementation for conversational channels.
type ChannelDelivery interface {
	Send(context.Context, string, string, string, string) (string, error)
}

// Preferences is the delivery-time seam into the per-recipient notification
// preferences and the observed source/category catalog. *preferences.Storage
// satisfies it. The hub keeps it as an interface so tests can inject a stub and
// so a nil value leaves behavior unchanged (no catalog write, no suppression).
type Preferences interface {
	ObserveCatalog(ctx context.Context, source, category, now string) error
	GetPreference(ctx context.Context, recipientKey, source, category, scopeKey string) (PreferenceDecision, error)
	UrgencyAtLeast(have, min string) bool
}

// PreferenceDecision is the resolved per-recipient decision for one
// source/category.
type PreferenceDecision struct {
	Enabled    bool
	MinUrgency string
}

type unavailablePush struct{}

func (unavailablePush) Send(context.Context, PushSubscription, PushMessage) (string, error) {
	return "", errors.New("web push sender is not configured")
}

type Service struct {
	db                *database.RoutedDB
	clock             *swappableClock
	log               *log.Logger
	mu                sync.RWMutex
	push              PushSender
	email             EmailSender
	desktop           DesktopSender
	remote            RemoteDelivery
	channel           ChannelDelivery
	defaultRecipient  string
	recipientResolver func(context.Context) string
	ownerFallback     string
	webPushPublicKey  string
	worker            chan dispatchItem
	askDefaultFloor   time.Duration
	resolutions       askResolutions
	askChanges        askChangeFeed
	// beforeAnswerCommit runs between an answer's validation and its storage; tests
	// use it to revise the ask in that window.
	beforeAnswerCommit  atomic.Pointer[func()]
	attachments         attachmentState
	life                serviceLifecycle
	lastRetention       atomic.Int64
	processLocks        [processLockStripes]sync.Mutex
	preferences         Preferences
	nativeConsentReader NativeConsentReader
	// iconURL resolves a browser-loadable URL to the source scenario's app
	// icon for a push notification. Production sets a default in New; tests may
	// stub it. A nil resolver (or a "" return) leaves the icon off the payload.
	iconURL      func(ctx context.Context, sourceScenario string) string
	iconBaseMu   sync.Mutex
	iconBaseByID map[string]string
	// appEligibility checks a scenario's permanent public address for app
	// delivery (app_delivery.go). Nil keeps every device on Chimesail.
	appEligibility      AppEligibility
	appEligibilityCache *appEligibilityCache
	// pushBudget limits device delivery only; durable writes are never rejected.
	pushBudget   *pushBudget
	pushMu       sync.Mutex
	noDevicePush map[string]struct{}
	// semantic is an optional embedding leg for relatedness. Nil keeps the
	// deterministic lexical read; every caller degrades to it on failure.
	semanticMu     sync.RWMutex
	embedder       Embedder
	semanticLogMu  sync.Mutex
	lastSemanticAt time.Time
}

// SetEmbedder installs the optional semantic leg. It is safe to call before or
// after the service starts serving; a nil embedder restores lexical only.
func (s *Service) SetEmbedder(embedder Embedder) {
	s.semanticMu.Lock()
	s.embedder = embedder
	s.semanticMu.Unlock()
}

func (s *Service) currentEmbedder() Embedder {
	s.semanticMu.RLock()
	defer s.semanticMu.RUnlock()
	return s.embedder
}

// dispatchItem carries the request's routed database lease only for test-mode
// requests. Production work always runs on the service-owned worker context.
type dispatchItem struct {
	id  string
	ctx context.Context
}

// BrandResolver is the optional capability the preferences seam exposes to
// read a source's declared icon/deep-link branding at delivery time. It is
// split from Preferences so a nil or minimal seam (tests) carries no branding
// dependency, mirroring ObservedBrander.
type BrandResolver interface {
	ResolveBrand(ctx context.Context, source string) (displayName, icon, deepLinkBase string, ok bool)
}

// SetPreferences wires the per-recipient preference and catalog seam. A nil
// argument clears it and restores the unpreferenced behavior.
func (s *Service) SetPreferences(p Preferences) {
	s.mu.Lock()
	s.preferences = p
	s.mu.Unlock()
}

func (s *Service) prefs() Preferences {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.preferences
}

// SetIconResolver replaces the per-source icon-URL resolver. A nil argument
// restores the production default. Tests inject a deterministic stub so no
// discovery or branding lookup happens.
func (s *Service) SetIconResolver(resolve func(ctx context.Context, sourceScenario string) string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if resolve == nil {
		resolve = s.defaultIconURL
	}
	s.iconURL = resolve
}

func (s *Service) resolveIconURL(ctx context.Context, sourceScenario string) string {
	s.mu.RLock()
	resolve := s.iconURL
	s.mu.RUnlock()
	if resolve == nil {
		return ""
	}
	return resolve(ctx, sourceScenario)
}

// resolveDisplayName returns the source scenario's human display name from the
// branding seam, or "" when none resolves (tests, or an unknown source). It is
// the title fallback when a producer sent no headline. (On iOS every
// notification shows the hub's own app icon regardless of the icon we send;
// producers name their subject in the title/body instead of a source prefix.)
func (s *Service) resolveDisplayName(ctx context.Context, sourceScenario string) string {
	sourceScenario = strings.TrimSpace(sourceScenario)
	if sourceScenario == "" {
		return ""
	}
	if p := s.prefs(); p != nil {
		if resolver, ok := p.(BrandResolver); ok {
			if name, _, _, found := resolver.ResolveBrand(ctx, sourceScenario); found {
				return strings.TrimSpace(name)
			}
		}
	}
	return ""
}

// pushTitle is the producer's headline, unprefixed. A source prefix spent
// most of the space iOS shows before truncating, and the operator asked for
// titles that say what happened rather than who said it. The source name is
// only a fallback for a producer that sent no title.
func pushTitle(displayName, title string) string {
	if title = strings.TrimSpace(title); title != "" {
		return title
	}
	return strings.TrimSpace(displayName)
}

// statusPushBody describes optional steering when a briefing uses its
// internal prompt as the notification body. Preserve authored summaries.
func statusPushBody(body, question, template string, questions int) string {
	if body != question || questions != 0 {
		return body
	}
	switch template {
	case "daily-briefing":
		return "See what’s moving, what’s blocked, and what’s planned. Reply only if you want to change the plan."
	case "opportunity-roadmap":
		return "See what’s up next and what’s on hold. Reply only if you want to change the priorities."
	default:
		return body
	}
}

// decisionPushCopy keeps the action visible in the limited space available
// on a phone. The stored notification retains its original title and body.
func decisionPushCopy(title, body, question string, approved bool) (string, string) {
	if !approved {
		return "Decision available", body
	}
	subject, generated := strings.CutPrefix(title, "Decision needed: ")
	if title == "Decision required" || title == "Decision needed" ||
		(generated && (subject == question ||
			(strings.HasSuffix(subject, "…") && strings.HasPrefix(question, strings.TrimSpace(strings.TrimSuffix(subject, "…")))))) {
		title = question
	}
	firstLine, remainder, _ := strings.Cut(body, "\n")
	if title == question && strings.TrimSpace(firstLine) == question {
		body = strings.TrimSpace(remainder)
		if body == "" {
			body = "Open to review your choices."
		}
	}
	return title, body
}

// defaultIconURL resolves the source scenario's PWA app icon to an absolute,
// browser-loadable URL. The icon PATH comes from the source's declared icon
// field: an http(s) value is a full per-source override returned verbatim; a
// "/"-prefixed value is a path on the source's base; a bare slug or empty
// value defaults to the canonical PWA icon. The BASE is the operator-facing
// external URL (tunnel-preferring), falling back to the declared deep-link
// base. An unresolvable base yields "" so the browser shows its own default
// rather than a dead localhost URL. Resolved bases are cached per source to
// avoid a discovery call per delivery.
func (s *Service) defaultIconURL(ctx context.Context, sourceScenario string) string {
	sourceScenario = strings.TrimSpace(sourceScenario)
	if sourceScenario == "" {
		return ""
	}
	var iconField, deepLinkBase string
	if p := s.prefs(); p != nil {
		if resolver, ok := p.(BrandResolver); ok {
			if _, icon, base, found := resolver.ResolveBrand(ctx, sourceScenario); found {
				iconField = strings.TrimSpace(icon)
				deepLinkBase = strings.TrimSpace(base)
			}
		}
	}
	// A full per-source override short-circuits base resolution.
	if strings.HasPrefix(iconField, "http://") || strings.HasPrefix(iconField, "https://") {
		return iconField
	}
	path := "/public/icon-192.png"
	if strings.HasPrefix(iconField, "/") {
		path = iconField
	}
	base := s.iconBaseFor(ctx, sourceScenario)
	if base == "" {
		base = deepLinkBase
	}
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + path
}

// iconBaseFor resolves and caches the external base URL for a source. A cached
// value (including a cached empty string after a failed resolution within this
// process) avoids a discovery round trip per delivery.
func (s *Service) iconBaseFor(ctx context.Context, sourceScenario string) string {
	s.iconBaseMu.Lock()
	defer s.iconBaseMu.Unlock()
	if s.iconBaseByID == nil {
		s.iconBaseByID = map[string]string{}
	}
	if base, ok := s.iconBaseByID[sourceScenario]; ok {
		return base
	}
	base, err := discovery.ResolveExternalURLForNotice(ctx, sourceScenario)
	if err != nil {
		base = ""
	}
	base = strings.TrimSpace(base)
	s.iconBaseByID[sourceScenario] = base
	return base
}

// observeCatalog records a notification's source/category in the catalog
// best-effort. A nil seam or any catalog error is swallowed: the notification
// is already durable and must not fail because the catalog write did.
func (s *Service) observeCatalog(ctx context.Context, n Notification, now string) {
	p := s.prefs()
	if p == nil || strings.TrimSpace(n.SourceScenario) == "" {
		return
	}
	if err := p.ObserveCatalog(ctx, n.SourceScenario, n.Category, now); err != nil {
		s.log.Printf("observe notification catalog for %s/%s: %v", n.SourceScenario, n.Category, err)
		return
	}
	// Best-effort: infer branding for a newly-observed source from its
	// service.json. A seam that does not implement the inference hook (or a
	// source that does not resolve to a real scenario) leaves branding empty,
	// which the catalog read filters out.
	if brander, ok := p.(ObservedBrander); ok {
		brander.InferObservedBranding(ctx, n.SourceScenario, now)
	}
}

// ObservedBrander is the optional capability the preferences seam exposes to
// resolve display branding for an observed source. It is split from Preferences
// so a nil or minimal seam (tests) carries no branding dependency.
type ObservedBrander interface {
	InferObservedBranding(ctx context.Context, source, now string)
}

func New(db *database.RoutedDB, clock Clock, logger *log.Logger) *Service {
	if clock == nil {
		clock = systemClock{}
	}
	if logger == nil {
		logger = log.Default()
	}
	s := &Service{db: db, clock: newSwappableClock(clock), log: logger, push: unavailablePush{}, email: unavailableEmail{}, desktop: unavailableDesktop{}, worker: make(chan dispatchItem, 128), iconBaseByID: map[string]string{}, pushBudget: newPushBudget(), noDevicePush: make(map[string]struct{}), life: newServiceLifecycle()}
	s.iconURL = s.defaultIconURL
	s.ensureAdditiveColumns(context.Background())
	go s.runWorker()
	return s
}

// ensureAdditiveColumns applies guarded ALTER TABLE migrations that are safe on
// an already-populated database. SQLite has no "ADD COLUMN IF NOT EXISTS", so a
// re-run surfaces a "duplicate column" error that is ignored; any other error
// is logged and does not abort boot, mirroring the live-config migration seam.
func (s *Service) ensureAdditiveColumns(ctx context.Context) {
	for _, stmt := range []string{
		`ALTER TABLE notifications ADD COLUMN source_scenario TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notifications ADD COLUMN category TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notifications ADD COLUMN context_url TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE notifications ADD COLUMN scope_key TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE push_subscriptions ADD COLUMN app_scenario TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE push_subscriptions ADD COLUMN device_group TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE push_subscriptions ADD COLUMN user_agent TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE push_subscriptions ADD COLUMN permission TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE push_subscriptions ADD COLUMN confirmed_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN subject_key TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN last_asserted_at TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN reassert_within_seconds INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE asks ADD COLUMN revision_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE asks ADD COLUMN superseded_by_ask_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN current_event_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN questions_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN accepts_context_requests INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE answers ADD COLUMN responses_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE answers ADD COLUMN attachment_notes_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN attachment_count INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE asks ADD COLUMN attachments_digest TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN created_by TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN created_conversation TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN created_subject TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN sender TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN packet TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN kind TEXT NOT NULL DEFAULT 'decision'`,
		`ALTER TABLE asks ADD COLUMN template_name TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN template_data_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN decision_family TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN decision_cause TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE ask_revisions ADD COLUMN presentation_changes_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN decision_kind TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN quality_grade TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN quality_report TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN unblocks TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN cost_of_waiting TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE asks ADD COLUMN answer_window TEXT NOT NULL DEFAULT ''`,
		`CREATE TABLE IF NOT EXISTS ask_embeddings (
			ask_id TEXT PRIMARY KEY REFERENCES asks(id) ON DELETE CASCADE,
			model TEXT NOT NULL, dimensions INTEGER NOT NULL, text_hash TEXT NOT NULL,
			vector BLOB NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS ask_followthrough (
			ask_id TEXT PRIMARY KEY REFERENCES asks(id) ON DELETE CASCADE,
			state TEXT NOT NULL DEFAULT '', owner TEXT NOT NULL DEFAULT '', run_ref TEXT NOT NULL DEFAULT '',
			started_at TEXT NOT NULL DEFAULT '', finished_at TEXT NOT NULL DEFAULT '', bound_seconds INTEGER NOT NULL DEFAULT 0,
			result_url TEXT NOT NULL DEFAULT '', summary TEXT NOT NULL DEFAULT '', reported_at TEXT NOT NULL DEFAULT '',
			updated_at TEXT NOT NULL DEFAULT '')`,
		`ALTER TABLE answers ADD COLUMN changes_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE answers ADD COLUMN images_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE answers ADD COLUMN attachments_json TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE ask_context_requests ADD COLUMN response TEXT NOT NULL DEFAULT ''`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil && !strings.Contains(strings.ToLower(err.Error()), "duplicate column") {
			s.log.Printf("ensure notification column: %v", err)
		}
	}
	// Indexes over the subject columns must follow the ALTERs: on an existing
	// database the columns do not exist when schema.sql runs. Rows written before
	// subjects existed have an empty subject_key and stay outside both indexes.
	for _, stmt := range []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_asks_open_subject ON asks(source, source_event_type, subject_key) WHERE subject_key <> '' AND state IN ('pending', 'escalated')`,
		`CREATE INDEX IF NOT EXISTS idx_asks_subject ON asks(source, source_event_type, subject_key, created_at) WHERE subject_key <> ''`,
		`CREATE INDEX IF NOT EXISTS idx_asks_current_event ON asks(source, current_event_id) WHERE current_event_id <> ''`,
		`CREATE INDEX IF NOT EXISTS idx_asks_created_by ON asks(created_by, created_at) WHERE created_by <> ''`,
		`CREATE INDEX IF NOT EXISTS idx_asks_created_conversation ON asks(created_conversation, created_at) WHERE created_conversation <> ''`,
	} {
		if _, err := s.db.ExecContext(ctx, stmt); err != nil {
			s.log.Printf("ensure ask subject index: %v", err)
		}
	}
	s.normalizeStoredTimes(ctx)
	s.backfillAskSenders(ctx)
	s.backfillTemplateTitles(ctx)
}

func (s *Service) SetPushSender(sender PushSender) {
	if sender == nil {
		sender = unavailablePush{}
	}
	s.mu.Lock()
	s.push = sender
	s.mu.Unlock()
}

// SetWebPushPublicKey publishes only the VAPID public key to authenticated
// clients that need to create a browser subscription. The private key remains
// inside the transport and is never part of the service response.
func (s *Service) SetWebPushPublicKey(publicKey string) {
	s.mu.Lock()
	s.webPushPublicKey = strings.TrimSpace(publicKey)
	s.mu.Unlock()
}

func (s *Service) WebPushPublicKey() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.webPushPublicKey
}

func (s *Service) SetEmailSender(sender EmailSender) {
	if sender == nil {
		sender = unavailableEmail{}
	}
	s.mu.Lock()
	s.email = sender
	s.mu.Unlock()
}

func (s *Service) SetDesktopSender(sender DesktopSender) {
	if sender == nil {
		sender = unavailableDesktop{}
	}
	s.mu.Lock()
	s.desktop = sender
	s.mu.Unlock()
}

func (s *Service) SetRemoteDelivery(sender RemoteDelivery) {
	s.mu.Lock()
	s.remote = sender
	s.mu.Unlock()
}

func (s *Service) SetChannelDelivery(sender ChannelDelivery) {
	s.mu.Lock()
	s.channel = sender
	s.mu.Unlock()
}

// SetDefaultRecipient supplies the owner subject for inbound integrations
// that do not carry an end-user identity (for example durable event fanout).
// It is the explicit environment override; SetRecipientResolver supplies the
// durable operator setting consulted when no override is set.
func (s *Service) SetDefaultRecipient(subject string) {
	s.mu.Lock()
	s.defaultRecipient = strings.TrimSpace(subject)
	s.mu.Unlock()
}

// SetRecipientResolver supplies the operator-state lookup for the recipient
// of inbound integrations; it is consulted after the explicit override.
func (s *Service) SetRecipientResolver(resolve func(context.Context) string) {
	s.mu.Lock()
	s.recipientResolver = resolve
	s.mu.Unlock()
}

// OperatorSubject is the owner's recipient subject when no recipient is
// configured. A Cloudflare Access login is the owner, so the owner the app
// signs in as and the recipient of inbound asks are the same subject without
// a setting.
const OperatorSubject = "operator"

// SetOwnerFallback supplies the recipient used when neither the override nor
// the operator state names one (OperatorSubject in production).
func (s *Service) SetOwnerFallback(subject string) {
	s.mu.Lock()
	s.ownerFallback = strings.TrimSpace(subject)
	s.mu.Unlock()
}

// ResolveRecipient answers who an inbound integration's notification is for:
// the explicit override first, then the operator state, then the owner
// fallback, else "". A caller that gets "" must record the notification as
// unroutable with RecipientSettingHint so the fix is named, never silently
// drop it.
func (s *Service) ResolveRecipient(ctx context.Context) string {
	if database.IsTestMode(ctx) && s.db != nil && s.db.HasTestPool() {
		return TestRecipientSubject
	}
	s.mu.RLock()
	override := s.defaultRecipient
	resolve := s.recipientResolver
	fallback := s.ownerFallback
	s.mu.RUnlock()
	if override != "" {
		return override
	}
	if resolve != nil {
		if recipient := strings.TrimSpace(resolve(ctx)); recipient != "" {
			return recipient
		}
	}
	return fallback
}

// RecipientSettingHint names the settings that route an integration's
// notifications to a person.
const RecipientSettingHint = "set notifications.recipient in operator-state.json (vrooli-onboarding host set-recipient --subject <subject>) or VROOLI_NOTIFICATION_RECIPIENT, then register a channel address for that recipient"

func (s *Service) DefaultRecipient() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.defaultRecipient
}

// SetClockForTest replaces the clock seam for deterministic routing tests.
// The swap is atomic because the background worker reads the clock.
func (s *Service) SetClockForTest(clock Clock) {
	if clock == nil {
		return
	}
	s.clock.set(clock)
}

type swappableClock struct{ current atomic.Pointer[Clock] }

func newSwappableClock(clock Clock) *swappableClock {
	c := &swappableClock{}
	c.set(clock)
	return c
}

func (c *swappableClock) set(clock Clock) { c.current.Store(&clock) }

func (c *swappableClock) Now() time.Time { return (*c.current.Load()).Now() }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

type SendInput struct {
	RequestedBy, Title, Body, Urgency, SensitivityLabel, IdempotencyKey, DedupeKey string
	SourceScenario, Category, ContextURL, ScopeKey                                 string
	DedupeWindow                                                                   time.Duration
	ScheduledAt                                                                    time.Time
	DigestWindow                                                                   time.Duration
}

type Notification struct {
	ID, RequestedBy, Title, Body, Urgency, SensitivityLabel, IdempotencyKey, DedupeKey string
	SourceScenario, Category, ContextURL, ScopeKey                                     string
	ScheduledAt, DigestKey                                                             string
	DigestWindowSeconds                                                                int
	State, Reason, CreatedAt, UpdatedAt                                                string
}

type Receipt struct {
	ID, NotificationID, Channel, MachineID, ProviderID, DeliveredAt string
}

type ChannelStatus struct {
	Channel, MachineID, Disposition, Reason, ObservedAt string
}

type Device struct {
	ID, Name, MachineID string
	Channels            []string
}

type QuietWindow struct {
	ID                   string
	Weekday              int
	Start, End, Timezone string
	CriticalOverride     bool
}

func (s *Service) Send(ctx context.Context, in SendInput) (Notification, error) {
	n, created, err := s.persistNotification(ctx, in)
	if err != nil {
		return Notification{}, err
	}
	if created {
		s.dispatch(ctx, n.ID)
	}
	return n, nil
}

// persistNotification makes a notification durable without scheduling it.
// created is false when the idempotency key already names a notification,
// which is then returned unchanged.
func (s *Service) persistNotification(ctx context.Context, in SendInput) (Notification, bool, error) {
	n, created, err := s.persistNotificationUsing(ctx, s.db, in)
	if err == nil && created {
		// Observe the source/category catalog best-effort: a catalog failure must
		// never fail an otherwise-durable Send.
		s.observeCatalog(ctx, n, n.CreatedAt)
	}
	return n, created, err
}

type dbTx interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (s *Service) persistNotificationUsing(ctx context.Context, q dbTx, in SendInput) (Notification, bool, error) {
	if strings.TrimSpace(in.RequestedBy) == "" || strings.TrimSpace(in.Body) == "" || strings.TrimSpace(in.SensitivityLabel) == "" || strings.TrimSpace(in.IdempotencyKey) == "" {
		return Notification{}, false, fmt.Errorf("%w: requested_by, body, sensitivity_label, and idempotency_key are required", ErrInvalidArgument)
	}
	if in.Urgency == "" {
		in.Urgency = "normal"
	}
	if in.DedupeWindow <= 0 {
		in.DedupeWindow = DefaultDedupeWind
	}
	if err := s.ensureRecipientUsing(ctx, q, in.RequestedBy); err != nil {
		return Notification{}, false, err
	}
	now := storedTime(s.clock.Now())
	scheduledAt := ""
	if !in.ScheduledAt.IsZero() {
		scheduledAt = storedTime(in.ScheduledAt)
		if in.ScheduledAt.Before(s.clock.Now()) {
			return Notification{}, false, fmt.Errorf("%w: scheduled_at must be in the future", ErrInvalidArgument)
		}
	}
	digestKey := ""
	if in.DigestWindow > 0 && in.Urgency == "low" {
		digestKey = in.DedupeKey
	}
	n := Notification{ID: uuid.NewString(), RequestedBy: in.RequestedBy, Title: in.Title, Body: in.Body, Urgency: in.Urgency, SensitivityLabel: in.SensitivityLabel, IdempotencyKey: in.IdempotencyKey, DedupeKey: in.DedupeKey, SourceScenario: in.SourceScenario, Category: in.Category, ContextURL: in.ContextURL, ScopeKey: in.ScopeKey, ScheduledAt: scheduledAt, DigestKey: digestKey, DigestWindowSeconds: int(in.DigestWindow.Seconds()), State: "pending", CreatedAt: now, UpdatedAt: now}
	_, err := q.ExecContext(ctx, `INSERT INTO notifications (id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, dedupe_window_seconds, scheduled_at, digest_key, digest_window_seconds, source_scenario, category, context_url, scope_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, n.ID, n.RequestedBy, n.Title, n.Body, n.Urgency, n.SensitivityLabel, n.IdempotencyKey, n.DedupeKey, int(in.DedupeWindow.Seconds()), n.ScheduledAt, n.DigestKey, n.DigestWindowSeconds, n.SourceScenario, in.Category, n.ContextURL, n.ScopeKey, now, now)
	if err != nil {
		if existing, lookupErr := s.findByIdempotencyUsing(ctx, q, in.RequestedBy, in.IdempotencyKey); lookupErr == nil {
			return existing, false, nil
		}
		return Notification{}, false, fmt.Errorf("persist notification: %w", err)
	}
	if err := appendEventUsing(ctx, q, n.ID, "pending", "accepted before routing", now); err != nil {
		return Notification{}, false, err
	}
	return n, true, nil
}

// dispatch schedules routing for a durable notification. The id is durable
// before this channel is scheduled, so a caller never waits on a provider to
// learn that its request exists.

func (s *Service) dispatch(ctx context.Context, id string) {
	item := dispatchItem{id: id}
	if database.IsTestMode(ctx) {
		// Preserve the pinned test-pool value while allowing delivery to finish
		// after the HTTP/request context is canceled.
		item.ctx = context.WithoutCancel(ctx)
	}
	select {
	case s.worker <- item:
	default:
		go func() {
			select {
			case s.worker <- item:
			case <-s.life.ctx.Done():
			}
		}()
	}
}

func (s *Service) findByIdempotency(ctx context.Context, requestedBy, key string) (Notification, error) {
	return s.findByIdempotencyUsing(ctx, s.db, requestedBy, key)
}

func (s *Service) findByIdempotencyUsing(ctx context.Context, q dbTx, requestedBy, key string) (Notification, error) {
	return s.scanNotification(q.QueryRowContext(ctx, `SELECT id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, scheduled_at, digest_key, digest_window_seconds, source_scenario, category, context_url, scope_key, created_at, updated_at FROM notifications WHERE requested_by = ? AND idempotency_key = ?`, requestedBy, key))
}

func (s *Service) Get(ctx context.Context, id string) (Notification, []Receipt, error) {
	return s.getNotification(ctx, id, "")
}

func (s *Service) getNotification(ctx context.Context, id, recipient string) (Notification, []Receipt, error) {
	query := `SELECT id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, scheduled_at, digest_key, digest_window_seconds, source_scenario, category, context_url, scope_key, created_at, updated_at FROM notifications WHERE id = ?`
	args := []any{id}
	if recipient != "" {
		query += ` AND requested_by = ?`
		args = append(args, recipient)
	}
	n, err := s.scanNotification(s.db.QueryRowContext(ctx, query, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return Notification{}, nil, ErrNotFound
	}
	if err != nil {
		return Notification{}, nil, err
	}
	state, reason, err := s.currentState(ctx, id)
	if err != nil {
		return Notification{}, nil, err
	}
	n.State, n.Reason = state, reason
	receipts, err := s.listReceipts(ctx, id)
	return n, receipts, err
}

func (s *Service) List(ctx context.Context, limit int) ([]Notification, error) {
	return s.listNotifications(ctx, "", false, limit)
}

// GetForRecipient exposes one notification only when it belongs to the
// installation's configured recipient. Empty recipient configuration fails
// closed as NotFound.
func (s *Service) GetForRecipient(ctx context.Context, id, recipient string) (Notification, []Receipt, error) {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return Notification{}, nil, ErrNotFound
	}
	return s.getNotification(ctx, id, recipient)
}

// ListForRecipient returns a bounded timeline for one configured recipient.
// An empty recipient is deliberately an empty view, never an unscoped query.
func (s *Service) ListForRecipient(ctx context.Context, recipient string, limit int) ([]Notification, error) {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return []Notification{}, nil
	}
	return s.listNotifications(ctx, recipient, true, limit)
}

func (s *Service) listNotifications(ctx context.Context, recipient string, scoped bool, limit int) ([]Notification, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	query := `SELECT id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, scheduled_at, digest_key, digest_window_seconds, source_scenario, category, context_url, scope_key, created_at, updated_at FROM notifications ORDER BY created_at DESC LIMIT ?`
	args := []any{limit}
	if scoped {
		query = `SELECT id, requested_by, title, body, urgency, sensitivity_label, idempotency_key, dedupe_key, scheduled_at, digest_key, digest_window_seconds, source_scenario, category, context_url, scope_key, created_at, updated_at FROM notifications WHERE requested_by = ? ORDER BY created_at DESC LIMIT ?`
		args = []any{recipient, limit}
	}
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var out []Notification
	for rows.Next() {
		n, scanErr := s.scanNotification(rows)
		if scanErr != nil {
			_ = rows.Close()
			return nil, scanErr
		}
		out = append(out, n)
	}
	rowsErr := rows.Err()
	closeErr := rows.Close()
	if rowsErr != nil {
		return nil, rowsErr
	}
	if closeErr != nil {
		return nil, closeErr
	}
	for i := range out {
		out[i].State, out[i].Reason, err = s.currentState(ctx, out[i].ID)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (s *Service) recoverPending(ctx context.Context) {
	rows, err := s.db.QueryContext(ctx, `SELECT n.id,sc.notification_id IS NOT NULL FROM notifications n
		LEFT JOIN scoped_notifications sc ON sc.notification_id=n.id ORDER BY n.created_at ASC`)
	if err != nil {
		return
	}
	defer rows.Close()
	type recoveryItem struct {
		id     string
		scoped bool
	}
	var items []recoveryItem
	for rows.Next() {
		var item recoveryItem
		if rows.Scan(&item.id, &item.scoped) != nil {
			continue
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return
	}
	_ = rows.Close()
	for _, item := range items {
		if s.closing() {
			return
		}
		n, _, getErr := s.Get(ctx, item.id)
		if getErr == nil && (n.State == "pending" || n.State == "held" || (item.scoped && n.State == "routed")) {
			if processErr := s.Process(ctx, item.id); processErr != nil {
				s.log.Printf("recover notification %s: %v", item.id, processErr)
			}
		}
	}
}

// processLocks serializes Process per notification. The worker, the
// recovery sweep, and an explicit deliver call can all reach the same id; two
// concurrent passes would each see a non-terminal state and deliver twice.
// Striping bounds memory regardless of how many notifications exist.
const processLockStripes = 64

func (s *Service) lockNotification(id string) func() {
	var hash uint32 = 2166136261
	for i := 0; i < len(id); i++ {
		hash = (hash ^ uint32(id[i])) * 16777619
	}
	lock := &s.processLocks[hash%processLockStripes]
	lock.Lock()
	return lock.Unlock
}

func (s *Service) Process(ctx context.Context, id string) error {
	return s.process(ctx, id, "")
}

// DeliverForRecipient also retries an unroutable open decision that has no receipt.
func (s *Service) DeliverForRecipient(ctx context.Context, id, recipient string) error {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return ErrNotFound
	}
	return s.process(ctx, id, recipient)
}

func (s *Service) process(ctx context.Context, id, deliveryRecipient string) error {
	defer s.lockNotification(id)()
	n, receipts, err := s.getNotification(ctx, id, deliveryRecipient)
	if err != nil {
		return err
	}
	suppressDevicePush := s.takeNoDevicePush(id)
	retrying := deliveryRecipient != "" && n.State == "unroutable" && len(receipts) == 0
	if isTerminal(n.State) && !retrying {
		return nil
	}
	expires, err := s.scopedExpiry(ctx, id)
	if err != nil {
		return err
	}
	if !expires.IsZero() && !s.clock.Now().Before(expires) {
		if len(receipts) > 0 {
			return s.appendEvent(ctx, id, "delivered", "scoped delivery confirmed before expiry", storedTime(s.clock.Now()))
		}
		var attempted bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM scoped_notification_attempts WHERE notification_id=?)`, id).Scan(&attempted); err != nil {
			return err
		}
		if attempted {
			return s.appendEvent(ctx, id, "failed", "no scoped delivery was confirmed before expiry", storedTime(s.clock.Now()))
		}
		return s.appendEvent(ctx, id, "suppressed", "notification relevance window expired", storedTime(s.clock.Now()))
	}
	ask, askErr := s.askByNotification(ctx, n.ID)
	if askErr != nil && !errors.Is(askErr, ErrNotFound) {
		return askErr
	}
	if retrying && (askErr != nil || !ask.Open() || ask.Kind == "status" || neverDeliveredWindowElapsed(ask, s.clock.Now())) {
		return nil
	}
	if askErr == nil {
		switch ask.State {
		case AskAnswered, AskWithdrawn, AskExpired:
			return s.appendEvent(ctx, n.ID, "suppressed", "linked ask already resolved before notification routing", storedTime(s.clock.Now()))
		}
	}
	if released, wait, err := s.releaseScheduledHold(ctx, n); err != nil {
		return err
	} else if wait {
		return nil
	} else if released {
		// Continue through routing after the durable hold is released.
		n, _, err = s.Get(ctx, id)
		if err != nil {
			return err
		}
	}
	if n.ScheduledAt != "" {
		scheduled, parseErr := time.Parse(time.RFC3339Nano, n.ScheduledAt)
		if parseErr != nil {
			return s.appendEvent(ctx, n.ID, "failed", "scheduled_at is invalid", storedTime(s.clock.Now()))
		}
		if s.clock.Now().Before(scheduled) {
			return s.holdUntil(ctx, n.ID, scheduled, "scheduled delivery")
		}
	}
	if n.DigestKey != "" && n.DigestWindowSeconds > 0 && n.Urgency == "low" {
		firstID, firstCreated, err := s.firstDigestNotification(ctx, n)
		if err != nil {
			return err
		}
		if firstID != "" && firstID != n.ID {
			return s.appendEvent(ctx, n.ID, "suppressed", "collapsed into digest "+firstID, storedTime(s.clock.Now()))
		}
		if firstCreated != "" {
			created, parseErr := time.Parse(time.RFC3339Nano, firstCreated)
			if parseErr == nil {
				releaseAt := created.Add(time.Duration(n.DigestWindowSeconds) * time.Second)
				if s.clock.Now().Before(releaseAt) {
					return s.holdUntil(ctx, n.ID, releaseAt, "digest window")
				}
				var count int
				if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE requested_by=? AND digest_key=? AND created_at < ?`, n.RequestedBy, n.DigestKey, storedTime(releaseAt)).Scan(&count); err == nil && count > 1 {
					n.Body = fmt.Sprintf("%s (%d notifications in digest)", n.Body, count)
				}
			}
		}
	}
	if n.DedupeKey != "" && n.DigestKey == "" {
		var collapsed string
		err = s.db.QueryRowContext(ctx, `SELECT id FROM notifications WHERE requested_by = ? AND dedupe_key = ? AND id != ? AND julianday(created_at) >= julianday(?) - (dedupe_window_seconds / 86400.0) ORDER BY created_at ASC LIMIT 1`, n.RequestedBy, n.DedupeKey, n.ID, n.CreatedAt).Scan(&collapsed)
		if err == nil && collapsed != "" {
			return s.recordSuppression(ctx, n, collapsed, "duplicate event within dedupe window")
		}
	}
	if n.DedupeKey != "" && n.DigestKey == "" {
		var prior int
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM notifications WHERE requested_by = ? AND dedupe_key = ? AND id != ? AND julianday(created_at) >= julianday(?) - (? / 86400.0)`, n.RequestedBy, n.DedupeKey, n.ID, n.CreatedAt, EventSaturationWindow.Seconds()).Scan(&prior); err != nil {
			return err
		}
		if prior >= EventSaturationLimit {
			var collapsed string
			if err := s.db.QueryRowContext(ctx, `SELECT id FROM notifications WHERE requested_by = ? AND dedupe_key = ? AND id != ? ORDER BY created_at ASC LIMIT 1`, n.RequestedBy, n.DedupeKey, n.ID).Scan(&collapsed); err != nil {
				return err
			}
			return s.recordSuppression(ctx, n, collapsed, fmt.Sprintf("saturation cap reached: %d notifications per %s", EventSaturationLimit, EventSaturationWindow))
		}
	}
	quiet, err := s.inQuietWindow(ctx, n.RequestedBy, n.Urgency, s.clock.Now())
	if err != nil {
		return err
	}
	if quiet {
		return s.appendEvent(ctx, n.ID, "held", "quiet window active; critical override did not apply", storedTime(s.clock.Now()))
	}
	if suppressed, reason := s.preferenceSuppression(ctx, n); suppressed {
		return s.appendEvent(ctx, n.ID, "suppressed", reason, storedTime(s.clock.Now()))
	}
	targets, err := s.channelTargets(ctx, n.RequestedBy)
	if err != nil {
		return err
	}
	if len(targets) == 0 {
		subs, subErr := s.liveSubscriptions(ctx, n.RequestedBy)
		if subErr != nil {
			return subErr
		}
		for _, sub := range subs {
			targets = append(targets, channelTarget{Channel: "web_push", Address: sub.Endpoint, MachineID: "local", ApprovedLabels: []string{"public", "private", "sensitive", "critical"}})
		}
	}
	targets, err = s.applyAppDelivery(ctx, n, targets, !expires.IsZero())
	if err != nil {
		return err
	}
	if suppressDevicePush {
		filtered := targets[:0]
		for _, target := range targets {
			if !devicePushChannel(target.Channel) {
				filtered = append(filtered, target)
			}
		}
		targets = filtered
		if len(targets) == 0 {
			return s.appendEvent(ctx, n.ID, "suppressed", "stored in notification-hub; per-source device-push bucket is empty", storedTime(s.clock.Now()))
		}
	}
	if len(targets) == 0 {
		now := storedTime(s.clock.Now())
		reason := "no recipient configured: no channel address or live web push subscription is registered for recipient " + strconv.Quote(n.RequestedBy) + "; " + RecipientSettingHint
		if _, err := s.db.ExecContext(ctx, `INSERT INTO delivery_attempts (notification_id, channel, machine_id, attempt_number, outcome, reason, next_attempt_at, created_at) VALUES (?, 'none', '', 1, 'unroutable', ?, '', ?)`, n.ID, reason, now); err != nil {
			return err
		}
		return s.appendEvent(ctx, n.ID, "unroutable", reason, now)
	}
	_ = s.appendEvent(ctx, n.ID, "routed", "channel targets selected from recipient registry", storedTime(s.clock.Now()))
	s.mu.RLock()
	sender := s.push
	emailSender := s.email
	desktopSender := s.desktop
	remoteSender := s.remote
	s.mu.RUnlock()
	var lastErr error
	delivered := 0
	if !expires.IsZero() {
		delivered = len(receipts)
	}
	for i := 0; i < len(targets); i++ {
		target := targets[i]
		maxAttempts := MaxAttempts
		if !expires.IsZero() {
			if !s.clock.Now().Before(expires) {
				break
			}
			claimed, err := s.claimScopedTarget(ctx, n.ID, target)
			if err != nil {
				return err
			}
			if !claimed {
				continue
			}
			maxAttempts = 1
		}
		deliveredForTarget := false
		approved := approvedLabel(target.ApprovedLabels, n.SensitivityLabel)
		contentMode := "body"
		body := n.Body
		if !approved {
			contentMode = "pointer"
			body = "Notification available in notification-hub"
		}
		delivery := n
		if target.Channel == "web_push" && askErr == nil {
			if ask.Kind != "status" {
				delivery.Title, body = decisionPushCopy(n.Title, body, ask.Question, approved)
			} else if approved {
				body = statusPushBody(body, ask.Question, ask.TemplateName, len(ask.Questions))
			}
		}
		_, _ = s.db.ExecContext(ctx, `INSERT INTO routing_decisions (id, notification_id, channel, machine_id, approved, content_mode, reason, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, uuid.NewString(), n.ID, target.Channel, target.MachineID, dbvalue.BoolInt(approved), contentMode, func() string {
			if target.App != "" {
				return "delivered to the " + target.App + " app paired on this device instead of Chimesail"
			}
			if approved {
				return "channel approved for sensitivity label"
			}
			return "channel not approved; content-free pointer used"
		}(), storedTime(s.clock.Now()))
		for attempt := 1; attempt <= maxAttempts; attempt++ {
			if !expires.IsZero() && !s.clock.Now().Before(expires) {
				break
			}
			started := storedTime(s.clock.Now())
			provider, sendErr := s.deliverTarget(ctx, target, delivery, body, sender, emailSender, desktopSender, remoteSender)
			outcome, reason := "delivered", ""
			if sendErr != nil {
				outcome, reason, lastErr = "failed", safeReason(sendErr), sendErr
				if !expires.IsZero() {
					reason = "provider delivery did not confirm acceptance"
				}
			}
			_, _ = s.db.ExecContext(ctx, `INSERT INTO delivery_attempts (notification_id, channel, machine_id, attempt_number, outcome, reason, next_attempt_at, created_at) VALUES (?, ?, ?, ?, ?, ?, '', ?)`, n.ID, target.Channel, target.MachineID, attempt, outcome, reason, started)
			if sendErr == nil {
				now := storedTime(s.clock.Now())
				r := Receipt{ID: uuid.NewString(), NotificationID: n.ID, Channel: "web_push", ProviderID: provider, DeliveredAt: now}
				r.Channel = target.Channel
				r.MachineID = target.MachineID
				_, _ = s.db.ExecContext(ctx, `INSERT INTO receipts (id, notification_id, channel, machine_id, provider_id, delivered_at) VALUES (?, ?, ?, ?, ?, ?)`, r.ID, r.NotificationID, r.Channel, r.MachineID, r.ProviderID, r.DeliveredAt)
				delivered++
				deliveredForTarget = true
				break
			}
			if target.Channel == "web_push" && isSubscriptionGone(sendErr) {
				break
			}
			if attempt < maxAttempts {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Duration(1<<(attempt-1)) * 10 * time.Millisecond):
				}
			}
		}
		if deliveredForTarget {
			continue
		}
		// A scenario app that is gone or kept failing hands its device back to
		// Chimesail in the same pass, so the notification is never lost.
		if expires.IsZero() && target.App != "" && len(target.Fallback) > 0 {
			_ = s.appendEvent(ctx, n.ID, "routed", "the "+target.App+" app did not accept the notification; delivering to Chimesail on that device", storedTime(s.clock.Now()))
			targets = append(targets, target.Fallback...)
		}
	}
	if delivered > 0 {
		return s.appendEvent(ctx, n.ID, "delivered", "at least one approved channel accepted the payload", storedTime(s.clock.Now()))
	}
	if !expires.IsZero() {
		return s.appendEvent(ctx, n.ID, "failed", "no scoped delivery was confirmed", storedTime(s.clock.Now()))
	}
	return s.appendEvent(ctx, n.ID, "failed", fmt.Sprintf("retry budget exhausted: %s", safeReason(lastErr)), storedTime(s.clock.Now()))
}

func devicePushChannel(channel string) bool {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "web_push", "browser", "desktop", "ios", "android", "push", "macos_notification", "linux_notification":
		return true
	default:
		return false
	}
}

// preferenceSuppression consults the per-recipient preference for a
// notification's source/category. It returns a terminal "suppressed" reason
// when the recipient has muted the source/category or when the notification's
// urgency is below the effective minimum. A nil preference seam, a
// source-less notification, or any lookup error leaves the notification to
// route normally — a preference failure must never silently drop a
// notification. The recipient key is the subject string, matching how quiet
// windows and channel targets key the recipient.
func (s *Service) preferenceSuppression(ctx context.Context, n Notification) (bool, string) {
	p := s.prefs()
	if p == nil || strings.TrimSpace(n.SourceScenario) == "" || strings.TrimSpace(n.Category) == "" {
		return false, ""
	}
	decision, err := p.GetPreference(ctx, n.RequestedBy, n.SourceScenario, n.Category, n.ScopeKey)
	if err != nil {
		s.log.Printf("resolve preference for %s %s/%s: %v", n.RequestedBy, n.SourceScenario, n.Category, err)
		return false, ""
	}
	if !decision.Enabled {
		return true, fmt.Sprintf("muted by recipient preference for %s/%s", n.SourceScenario, n.Category)
	}
	if !p.UrgencyAtLeast(n.Urgency, decision.MinUrgency) {
		return true, fmt.Sprintf("urgency %q below recipient minimum %q for %s/%s", n.Urgency, decision.MinUrgency, n.SourceScenario, n.Category)
	}
	return false, ""
}

func (s *Service) recordSuppression(ctx context.Context, n Notification, collapsedInto, reason string) error {
	now := storedTime(s.clock.Now())
	if _, err := s.db.ExecContext(ctx, `INSERT INTO suppressions (id, notification_id, collapsed_into, dedupe_key, created_at) VALUES (?, ?, ?, ?, ?)`, uuid.NewString(), n.ID, collapsedInto, n.DedupeKey, now); err != nil {
		return err
	}
	return s.appendEvent(ctx, n.ID, "suppressed", reason+"; collapsed into "+collapsedInto, now)
}

func (s *Service) deliverTarget(ctx context.Context, target channelTarget, n Notification, body string, push PushSender, email EmailSender, desktop DesktopSender, remote RemoteDelivery) (string, error) {
	if target.MachineID != "" && target.MachineID != "local" {
		if remote == nil {
			return "", fmt.Errorf("remote machine %q is not configured", target.MachineID)
		}
		return remote.Deliver(ctx, target.MachineID, n, body)
	}
	switch target.Channel {
	case "web_push":
		sub, err := s.pushSubscription(ctx, n.RequestedBy, target.Address, target.App)
		if err != nil {
			return "", err
		}
		// A tap opens the Hub's own record of the notification, never the producer's
		// context_url: that link is shown on the record as a second, deliberate tap,
		// so a push cannot send the operator straight to another site.
		msg := PushMessage{Title: pushTitle(s.resolveDisplayName(ctx, n.SourceScenario), n.Title), Body: body, Tag: n.ID, URL: s.recordPath(ctx, n.ID)}
		if target.App != "" {
			// The OS already shows the app's own name and icon.
			msg.Navigate = appNavigateURL(sub.Origin, n.ContextURL)
			msg.URL = msg.Navigate
			return s.sendRegisteredPush(ctx, push, sub, msg)
		}
		if s.iconURL != nil {
			msg.Icon = s.resolveIconURL(ctx, n.SourceScenario)
		}
		if awaiting, err := s.CountAwaiting(ctx, n.RequestedBy, OwnerAudience()); err != nil {
			s.log.Printf("count awaiting asks for the push badge: %v", err)
		} else {
			msg.Awaiting = &awaiting
		}
		return s.sendRegisteredPush(ctx, push, sub, msg)
	case "email":
		return email.Send(ctx, target.Address, n.Title, body)
	case "macos_notification", "imessage", "linux_notification":
		return desktop.Send(ctx, target.Channel, target.Address, n.Title, body)
	case "in-app", "telegram", "slack":
		s.mu.RLock()
		channel := s.channel
		s.mu.RUnlock()
		if channel == nil {
			return "", fmt.Errorf("shared switchboard channel registry is not configured")
		}
		return channel.Send(ctx, target.Channel, target.Address, n.Title, body)
	default:
		return "", fmt.Errorf("channel %q has no adapter", target.Channel)
	}
}

func (s *Service) holdUntil(ctx context.Context, notificationID string, releaseAt time.Time, reason string) error {
	now := storedTime(s.clock.Now())
	if _, err := s.db.ExecContext(ctx, `INSERT INTO holds (id, notification_id, release_at, released_at, reason) VALUES (?, ?, ?, '', ?) ON CONFLICT(notification_id) DO UPDATE SET release_at=excluded.release_at, reason=excluded.reason`, uuid.NewString(), notificationID, storedTime(releaseAt), reason); err != nil {
		return err
	}
	var state string
	_ = s.db.QueryRowContext(ctx, `SELECT state FROM notification_events WHERE notification_id=? ORDER BY id DESC LIMIT 1`, notificationID).Scan(&state)
	if state != "held" {
		return s.appendEvent(ctx, notificationID, "held", reason+"; release at "+storedTime(releaseAt), now)
	}
	return nil
}

// releaseScheduledHold materializes the hold decision before any nested query
// so the single-connection SQLite pool cannot deadlock on an open cursor.
func (s *Service) releaseScheduledHold(ctx context.Context, n Notification) (released, wait bool, err error) {
	var releaseAt, releasedAt string
	err = s.db.QueryRowContext(ctx, `SELECT release_at, released_at FROM holds WHERE notification_id=?`, n.ID).Scan(&releaseAt, &releasedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if releasedAt != "" {
		return false, false, nil
	}
	due, parseErr := time.Parse(time.RFC3339Nano, releaseAt)
	if parseErr != nil {
		return false, false, fmt.Errorf("invalid hold release time: %w", parseErr)
	}
	if s.clock.Now().Before(due) {
		return false, true, nil
	}
	now := storedTime(s.clock.Now())
	if _, err := s.db.ExecContext(ctx, `UPDATE holds SET released_at=? WHERE notification_id=? AND released_at=''`, now, n.ID); err != nil {
		return false, false, err
	}
	return true, false, nil
}

func (s *Service) firstDigestNotification(ctx context.Context, n Notification) (id, created string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT id, created_at FROM notifications WHERE requested_by=? AND digest_key=? AND created_at <= ? ORDER BY created_at ASC LIMIT 1`, n.RequestedBy, n.DigestKey, n.CreatedAt).Scan(&id, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return id, created, err
}

func (s *Service) ListDevices(ctx context.Context, recipient string) ([]Device, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT d.id, d.name, d.machine_id FROM devices d JOIN recipients r ON r.id=d.recipient_id WHERE r.subject=? ORDER BY d.created_at DESC`, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var devices []Device
	for rows.Next() {
		var id, name, machineID string
		if err := rows.Scan(&id, &name, &machineID); err != nil {
			return nil, err
		}
		devices = append(devices, Device{ID: id, Name: name, MachineID: machineID})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_ = rows.Close()
	var out []Device
	for _, device := range devices {
		channelRows, channelErr := s.db.QueryContext(ctx, `
			SELECT a.channel FROM channel_addresses a
			WHERE a.device_id=? AND (a.channel<>'web_push' OR EXISTS (
				SELECT 1 FROM push_subscriptions p JOIN recipients r ON r.id=p.recipient_id
				WHERE p.device_id=a.device_id AND r.subject=? AND p.app_scenario=''
			))
			ORDER BY a.channel`, device.ID, recipient)
		if channelErr != nil {
			return nil, channelErr
		}
		defer channelRows.Close()
		for channelRows.Next() {
			var channel string
			if scanErr := channelRows.Scan(&channel); scanErr != nil {
				return nil, scanErr
			}
			device.Channels = append(device.Channels, channel)
		}
		if err := channelRows.Err(); err != nil {
			return nil, err
		}
		out = append(out, device)
	}
	return out, nil
}

func (s *Service) liveSubscriptions(ctx context.Context, recipient string) ([]PushSubscription, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, endpoint, p256dh, auth, origin FROM push_subscriptions WHERE recipient_id = (SELECT id FROM recipients WHERE subject=?) AND app_scenario = '' ORDER BY updated_at DESC`, recipient)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushSubscription
	for rows.Next() {
		var p PushSubscription
		if err := rows.Scan(&p.ID, &p.Endpoint, &p.P256DH, &p.Auth, &p.Origin); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CurrentPushDevice identifies an exact Chimesail subscription owned by the
// recipient without returning endpoints or keys to the caller.
func (s *Service) CurrentPushDevice(ctx context.Context, recipient, endpoint string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT p.device_id FROM push_subscriptions p
		JOIN recipients r ON r.id=p.recipient_id
		WHERE r.subject=? AND p.endpoint=? AND p.app_scenario=''`, recipient, endpoint).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s *Service) RegisterPushSubscription(ctx context.Context, recipient string, p PushSubscription) error {
	if recipient == "" || p.Endpoint == "" || p.P256DH == "" || p.Auth == "" || p.Origin == "" {
		return fmt.Errorf("%w: recipient and complete push subscription are required", ErrInvalidArgument)
	}
	now := storedTime(s.clock.Now())
	if err := s.EnsureRecipient(ctx, recipient); err != nil {
		return err
	}
	device, err := s.UpsertDevice(ctx, recipient, Device{Name: p.Origin, MachineID: "local"})
	if err != nil {
		return err
	}
	tx, err := s.beginWriteTx(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO channel_addresses (id, device_id, channel, address, approved_labels, created_at) VALUES (?, ?, 'web_push', ?, '["public","private","sensitive","critical"]', ?) ON CONFLICT(device_id, channel) DO UPDATE SET address=excluded.address`, uuid.NewString(), device.ID, p.Endpoint, now)
	if err != nil {
		return err
	}
	// The upsert keeps device_group: a re-registration (pushsubscriptionchange,
	// a page reload) must not unpair the device from its scenario apps.
	stored, err := tx.ExecContext(ctx, `INSERT INTO push_subscriptions (id, recipient_id, device_id, endpoint, p256dh, auth, origin, user_agent, created_at, updated_at) VALUES (?, (SELECT id FROM recipients WHERE subject=?), ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(recipient_id, endpoint) DO UPDATE SET device_id=excluded.device_id, p256dh=excluded.p256dh, auth=excluded.auth, origin=excluded.origin, user_agent=CASE WHEN excluded.user_agent<>'' THEN excluded.user_agent ELSE push_subscriptions.user_agent END, updated_at=excluded.updated_at WHERE push_subscriptions.app_scenario=''`, uuid.NewString(), recipient, device.ID, p.Endpoint, p.P256DH, p.Auth, p.Origin, strings.TrimSpace(p.UserAgent), now, now)
	if err != nil {
		return err
	}
	count, err := stored.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return fmt.Errorf("%w: this endpoint belongs to another app", ErrInvalidArgument)
	}
	return tx.Commit()
}

func (s *Service) RemovePushSubscription(ctx context.Context, recipient, endpoint string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM push_subscriptions WHERE recipient_id = (SELECT id FROM recipients WHERE subject=?) AND endpoint = ?`, recipient, endpoint)
	return err
}

// ChannelsStatus probes the configured recipient's channel targets and refreshes
// their status snapshots. The request machine selector is retained at the RPC
// boundary for compatibility, but never chooses a cache key: configured target
// machine IDs are authoritative and an unassigned target uses the fixed local ID.
func (s *Service) ChannelsStatus(ctx context.Context, recipient, _ string) ([]ChannelStatus, error) {
	targets, err := s.channelTargets(ctx, recipient)
	if err != nil {
		return nil, err
	}
	now := storedTime(s.clock.Now())
	s.mu.RLock()
	email, desktop, remote := s.email, s.desktop, s.remote
	s.mu.RUnlock()
	status := make([]ChannelStatus, 0, len(targets)+1)
	seen := make(map[string]bool)
	add := func(channel, machineID, disposition, reason string) {
		key := machineID + "\x00" + channel
		if seen[key] {
			return
		}
		seen[key] = true
		item := ChannelStatus{Channel: channel, MachineID: machineID, Disposition: disposition, Reason: reason, ObservedAt: now}
		status = append(status, item)
		_, _ = s.db.ExecContext(ctx, `INSERT INTO machine_channel_status (machine_id, channel, disposition, reason, observed_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT(machine_id, channel) DO UPDATE SET disposition=excluded.disposition, reason=excluded.reason, observed_at=excluded.observed_at`, machineID, channel, disposition, reason, now)
	}
	for _, target := range targets {
		machineID := target.MachineID
		if machineID == "" {
			machineID = "local"
		}
		if machineID != "local" {
			if remote == nil {
				add(target.Channel, machineID, "not_configured", "remote bridge delivery is not configured")
				continue
			}
			remoteStatus, remoteErr := remote.ChannelsStatus(ctx, machineID, recipient)
			if remoteErr != nil {
				add(target.Channel, machineID, "degraded", remoteErr.Error())
			} else {
				add(target.Channel, machineID, remoteStatus.Disposition, remoteStatus.Reason)
			}
			continue
		}
		ready, reason := false, "channel is not configured"
		switch target.Channel {
		case "web_push":
			ready, reason = true, "live subscription available"
		case "email":
			ready, reason = email.Available()
		case "macos_notification", "imessage":
			ready, reason = desktop.Available(target.Channel)
		default:
			reason = "channel adapter is not recognized"
		}
		if ready {
			add(target.Channel, machineID, "ready", reason)
		} else {
			add(target.Channel, machineID, "not_configured", reason)
		}
	}
	// A fallback channel does not replace the local push enrollment diagnostic.
	// add keeps the status of a real local push target when one already exists.
	add("web_push", "local", "not_configured", "no active Hub push subscription; open Chimesail on the device to enable notifications")
	return status, nil
}

// Ask opens an ask whose answers are their own labels. It is the direct
// (Connect) entry point; AskWithSpec carries the full contract.
func (s *Service) Ask(ctx context.Context, recipient string, question string, allowed []string, deadline time.Time, sensitivity, key string) (string, Notification, error) {
	options := make([]AskOption, 0, len(allowed))
	for _, value := range allowed {
		options = append(options, AskOption{Key: value, Label: value})
	}
	record, n, err := s.AskWithSpec(ctx, AskSpec{Recipient: recipient, Question: question, Options: options, Deadline: deadline, SensitivityLabel: sensitivity, IdempotencyKey: key})
	return record.ID, n, err
}

// Answer records an operator answer without a note.
func (s *Service) Answer(ctx context.Context, askID, answer, actor string) error {
	_, err := s.AnswerAsk(ctx, AnswerInput{AskID: askID, Answer: answer, Actor: actor})
	return err
}

func (s *Service) appendEvent(ctx context.Context, notificationID, state, reason, at string) error {
	return appendEventUsing(ctx, s.db, notificationID, state, reason, at)
}

func appendEventUsing(ctx context.Context, q dbTx, notificationID, state, reason, at string) error {
	_, err := q.ExecContext(ctx, `INSERT INTO notification_events (notification_id, state, reason, created_at) VALUES (?, ?, ?, ?)`, notificationID, state, safeReasonString(reason), at)
	return err
}

func (s *Service) currentState(ctx context.Context, id string) (string, string, error) {
	var state, reason string
	err := s.db.QueryRowContext(ctx, `SELECT state, reason FROM notification_events WHERE notification_id = ? ORDER BY id DESC LIMIT 1`, id).Scan(&state, &reason)
	return state, reason, err
}

func (s *Service) listReceipts(ctx context.Context, id string) ([]Receipt, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, notification_id, channel, machine_id, provider_id, delivered_at FROM receipts WHERE notification_id = ? ORDER BY delivered_at ASC`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Receipt
	for rows.Next() {
		var r Receipt
		if err := rows.Scan(&r.ID, &r.NotificationID, &r.Channel, &r.MachineID, &r.ProviderID, &r.DeliveredAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type rowScanner interface{ Scan(...any) error }

func (s *Service) scanNotification(row rowScanner) (Notification, error) {
	var n Notification
	err := row.Scan(&n.ID, &n.RequestedBy, &n.Title, &n.Body, &n.Urgency, &n.SensitivityLabel, &n.IdempotencyKey, &n.DedupeKey, &n.ScheduledAt, &n.DigestKey, &n.DigestWindowSeconds, &n.SourceScenario, &n.Category, &n.ContextURL, &n.ScopeKey, &n.CreatedAt, &n.UpdatedAt)
	return n, err
}

func isTerminal(state string) bool {
	return state == "delivered" || state == "failed" || state == "unroutable" || state == "suppressed"
}

func safeReason(err error) string {
	if err == nil {
		return ""
	}
	return safeReasonString(err.Error())
}

func safeReasonString(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 500 {
		return value[:500]
	}
	return value
}

// DeliveryProjection is one notification with its delivery attempts, as the
// coverage checks of other scenarios read it. DedupeKey carries the producer's
// join key ("<event type>:<incident id>" for autoheal incidents).
type DeliveryProjection struct {
	NotificationID     string                  `json:"notification_id"`
	RequestedBy        string                  `json:"requested_by"`
	DedupeKey          string                  `json:"dedupe_key"`
	IdempotencyKey     string                  `json:"idempotency_key"`
	CreatedAt          string                  `json:"created_at"`
	AutohealIncidentID string                  `json:"autoheal_incident_id,omitempty"`
	Attempts           []DeliveryAttemptRecord `json:"attempts"`
}

// DeliveryAttemptRecord is one durable delivery attempt.
type DeliveryAttemptRecord struct {
	Channel   string `json:"channel"`
	MachineID string `json:"machine_id"`
	Attempt   int    `json:"attempt"`
	Outcome   string `json:"outcome"`
	Reason    string `json:"reason,omitempty"`
	CreatedAt string `json:"created_at"`
}

// RecipientDeliveryAttempt is the safe owner-facing attempt projection. It
// deliberately excludes machine/provider identifiers and notification content.
type RecipientDeliveryAttempt struct {
	Channel       string `json:"channel"`
	Attempt       int    `json:"attempt"`
	Outcome       string `json:"outcome"`
	NextAttemptAt string `json:"next_attempt_at,omitempty"`
	CreatedAt     string `json:"created_at"`
}

// ListDeliveryAttemptsForRecipient returns bounded durable attempts only when
// the notification belongs to the configured recipient. Empty/foreign owners
// both fail closed as NotFound.
func (s *Service) ListDeliveryAttemptsForRecipient(ctx context.Context, id, recipient string, limit int) ([]RecipientDeliveryAttempt, bool, error) {
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return nil, false, ErrNotFound
	}
	var exists int
	if err := s.db.QueryRowContext(ctx, `SELECT 1 FROM notifications WHERE id = ? AND requested_by = ?`, id, recipient).Scan(&exists); errors.Is(err, sql.ErrNoRows) {
		return nil, false, ErrNotFound
	} else if err != nil {
		return nil, false, err
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT channel, attempt_number, outcome, next_attempt_at, created_at FROM delivery_attempts WHERE notification_id = ? ORDER BY created_at, attempt_number, id LIMIT ?`, id, limit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	out := make([]RecipientDeliveryAttempt, 0)
	for rows.Next() {
		var item RecipientDeliveryAttempt
		if err := rows.Scan(&item.Channel, &item.Attempt, &item.Outcome, &item.NextAttemptAt, &item.CreatedAt); err != nil {
			return nil, false, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	truncated := len(out) > limit
	if truncated {
		out = out[:limit]
	}
	return out, truncated, nil
}

// ListDeliveryProjection returns the newest legacy-prefix notifications and
// exact Autoheal Ask notifications for the requested incident IDs, with a
// bounded sample of delivery attempts. The Ask projection exposes only its
// incident ID; question and correlation contents stay in the Ask owner. The
// truncation flag covers both notification and attempt caps.
func (s *Service) ListDeliveryProjection(ctx context.Context, prefix string, incidentIDs []string, limit int) ([]DeliveryProjection, bool, error) {
	if limit <= 0 || limit > maxDeliveryProjection {
		limit = maxDeliveryProjection
	}
	requested := make([]string, 0, len(incidentIDs))
	requestedSet := make(map[string]struct{}, len(incidentIDs))
	for _, id := range incidentIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, ok := requestedSet[id]; ok {
			continue
		}
		requestedSet[id] = struct{}{}
		requested = append(requested, id)
		if len(requested) == maxDeliveryProjection {
			break
		}
	}

	autohealIncidentIDExpression := `''`
	where := `n.dedupe_key LIKE ?`
	args := make([]any, 0, 2*len(requested)+2)
	if len(requested) > 0 {
		placeholders := strings.TrimRight(strings.Repeat("?,", len(requested)), ",")
		askIncidentID := `CASE WHEN json_valid(a.correlation_json) THEN COALESCE(json_extract(a.correlation_json, '$.incident_id'), '') ELSE '' END`
		autohealIncidentIDExpression = `CASE WHEN a.source = 'vrooli-autoheal' AND ` + askIncidentID + ` IN (` + placeholders + `) THEN ` + askIncidentID + ` ELSE '' END`
		where = `n.dedupe_key LIKE ? OR (a.source = 'vrooli-autoheal' AND ` + askIncidentID + ` IN (` + placeholders + `))`
		for _, id := range requested {
			args = append(args, id)
		}
	}
	args = append(args, prefix+"%")
	if len(requested) > 0 {
		for _, id := range requested {
			args = append(args, id)
		}
	}
	args = append(args, limit+1)
	query := `SELECT n.id, n.requested_by, n.dedupe_key, n.idempotency_key, n.created_at, ` + autohealIncidentIDExpression + `
		FROM notifications n LEFT JOIN asks a ON a.notification_id = n.id
		WHERE ` + where + ` ORDER BY n.created_at DESC LIMIT ?`
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, false, err
	}
	var out []DeliveryProjection
	err = eachDeliveryProjectionRow(rows, func() error {
		var item DeliveryProjection
		if err := rows.Scan(&item.NotificationID, &item.RequestedBy, &item.DedupeKey, &item.IdempotencyKey, &item.CreatedAt, &item.AutohealIncidentID); err != nil {
			return err
		}
		out = append(out, item)
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	truncated := len(out) > limit
	if truncated {
		out = out[:limit]
	}
	totalAttempts := 0
	for i := range out {
		remaining := maxDeliveryProjectionAttempts - totalAttempts
		perNotificationLimit := maxDeliveryProjectionAttemptsPerNotification
		if remaining < perNotificationLimit {
			perNotificationLimit = remaining
		}
		// Read one row beyond the remaining allowance to detect truncation.
		// Once the global cap is reached, a one-row probe for each remaining
		// notification still detects whether any history was omitted.
		attempts, err := s.db.QueryContext(ctx, `SELECT channel, machine_id, attempt_number, outcome, reason, created_at FROM delivery_attempts WHERE notification_id=? ORDER BY created_at, attempt_number, id LIMIT ?`, out[i].NotificationID, perNotificationLimit+1)
		if err != nil {
			return nil, false, err
		}
		seen := 0
		err = eachDeliveryProjectionRow(attempts, func() error {
			seen++
			if seen > perNotificationLimit {
				truncated = true
				return nil
			}
			var record DeliveryAttemptRecord
			if err := attempts.Scan(&record.Channel, &record.MachineID, &record.Attempt, &record.Outcome, &record.Reason, &record.CreatedAt); err != nil {
				return err
			}
			out[i].Attempts = append(out[i].Attempts, record)
			totalAttempts++
			return nil
		})
		if err != nil {
			return nil, false, err
		}
	}
	return out, truncated, nil
}

const maxDeliveryProjection = 200

// Attempt history is bounded independently from notification count: one old
// notification can accumulate repeated delivery attempts, and the endpoint is
// a read-only coverage projection rather than an unbounded audit export.
const (
	maxDeliveryProjectionAttemptsPerNotification = 100
	maxDeliveryProjectionAttempts                = 1000
)

type deliveryProjectionRows interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}

// eachDeliveryProjectionRow returns iteration errors as well as scan/close
// errors. A partial row stream is not a complete delivery projection.
func eachDeliveryProjectionRow(rows deliveryProjectionRows, visit func() error) error {
	for rows.Next() {
		if err := visit(); err != nil {
			rows.Close()
			return err
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	return rows.Close()
}
