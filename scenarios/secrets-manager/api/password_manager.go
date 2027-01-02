package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/database"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

var (
	errVaultLocked                   = errors.New("vault is locked")
	errVaultKeyMissing               = errors.New("vault key is unavailable; recovery is required")
	errItemConflict                  = errors.New("item revision conflict")
	errDecisionConflict              = errors.New("access request decision conflict")
	errAssuranceRequired             = errors.New("fresh action-bound assurance is required")
	errAccessDenied                  = errors.New("access denied")
	errOwnerAuthMissing              = errors.New("owner authentication is not configured")
	errWorkspaceEnrolled             = errors.New("workspace is already enrolled")
	errMemberExists                  = errors.New("workspace member already exists")
	errMachineExists                 = errors.New("machine principal already exists")
	errCredentialExecutorUnsupported = errors.New("credential executor capability is unsupported")
	errBrowserAuthorizationRequired  = errors.New("browser navigation requires new authorization")
	errBrowserDocumentMismatch       = errors.New("browser document binding changed")
	errSSHDestinationDenied          = errors.New("ssh destination or principal is not authorized")
	errRecoveryEpochConflict         = errors.New("recovery epoch changed; reload recovery state")
)

var supportedVaultItemTypes = map[string]bool{
	"login": true, "password": true, "api_credential": true,
	"secure_note": true, "totp": true, "ssh": true, "card": true,
	"bank": true, "main_email": true, "passkey": true,
}

// The dial on every login. Items start agent-permissive: an agent may use the
// vault in general, and the owner opts a *specific* login out of agent access by
// choosing Only you. Owner-only record types and logins that act for you always
// start protected.
const (
	itemWhoOnlyMe     = "only_me"
	itemWhoSomeAgents = "some_agents"
	itemWhoEveryAgent = "every_agent"
)

// defaultItemWho is the dial a new item starts at. The default posture is
// agent-permissive with opt-in protection: any agent may use an ordinary item,
// and the owner protects one by setting Only you. Owner-only record types and
// logins that can act for the owner start protected and cannot be shared with
// every agent.
func defaultItemWho(itemType string, actsForYou bool) string {
	switch itemType {
	case "card", "bank", "main_email", "passkey":
		return itemWhoOnlyMe
	}
	if actsForYou {
		return itemWhoOnlyMe
	}
	return itemWhoEveryAgent
}

// normalizeItemWho resolves an explicit dial request to one of the three
// settings. An empty request resolves to the protected default here; creation
// paths that want the agent-permissive default call defaultItemWho first.
func normalizeItemWho(who string) (string, error) {
	switch strings.TrimSpace(who) {
	case "", itemWhoOnlyMe:
		return itemWhoOnlyMe, nil
	case itemWhoSomeAgents:
		return itemWhoSomeAgents, nil
	case itemWhoEveryAgent:
		return itemWhoEveryAgent, nil
	default:
		return "", errors.New("who must be only_me, some_agents or every_agent")
	}
}

// VaultItem is metadata safe to return to ordinary clients. Secret fields are
// encrypted in the authority and are returned only by Reveal.
type VaultItem struct {
	UseCount int      `json:"use_count,omitempty"`
	ID       string   `json:"id"`
	VaultID  string   `json:"vault_id"`
	Type     string   `json:"type"`
	Name     string   `json:"name"`
	Username string   `json:"username,omitempty"`
	URI      string   `json:"uri,omitempty"`
	Folder   string   `json:"folder,omitempty"`
	Tags     []string `json:"tags"`
	Favorite bool     `json:"favorite"`
	Trashed  bool     `json:"trashed"`
	// Who may use this login: only_me (default), some_agents or every_agent.
	Who string `json:"who"`
	// ActsForYou marks a login that can send, publish, delete or buy for you,
	// or is a main email, bank or card. It may never be handed to every agent.
	ActsForYou bool      `json:"acts_for_you"`
	Revision   int       `json:"revision"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type vaultRecord struct {
	PasswordChangedAt time.Time
	Meta              VaultItem
	Workspace         string
	Ciphertext        string
	Status            string
}

type grantRecord struct {
	ID            string    `json:"id"`
	WorkspaceID   string    `json:"workspace_id"`
	VaultID       string    `json:"vault_id"`
	ItemID        string    `json:"item_id,omitempty"`
	ParentGrantID string    `json:"parent_grant_id,omitempty"`
	PrincipalType string    `json:"principal_type"`
	PrincipalID   string    `json:"principal_id"`
	SelectorMode  string    `json:"selector_mode"`
	Members       []string  `json:"members"`
	Operations    []string  `json:"operations"`
	Target        string    `json:"target,omitempty"`
	ExpiresAt     time.Time `json:"expires_at"`
	Status        string    `json:"status"`
	OneUse        bool      `json:"one_use"`
	UseCount      int       `json:"use_count"`
	Rolling       bool      `json:"rolling"`
	CreatedBy     string    `json:"created_by"`
	CreatedAt     time.Time `json:"created_at"`
}

type grantAccessExplanation struct {
	GrantID          string `json:"grant_id"`
	WorkspaceID      string `json:"workspace_id"`
	Actor            string `json:"actor"`
	ItemID           string `json:"item_id,omitempty"`
	Operation        string `json:"operation"`
	Decision         string `json:"decision"`
	Reason           string `json:"reason"`
	SelectorMode     string `json:"selector_mode"`
	FutureMembers    bool   `json:"future_members"`
	RawReadPermitted bool   `json:"raw_read_permitted"`
}

// accessRequestPlace is one thing a job needs: an item and the single operation
// it wants on that item. A request lists several places so one yes can cover a
// whole job instead of one use.
type accessRequestPlace struct {
	Revision  int    `json:"revision,omitempty"`
	Sensitive bool   `json:"sensitive,omitempty"`
	GrantID   string `json:"grant_id,omitempty"`
	ItemID    string `json:"item_id"`
	Operation string `json:"operation"`
}

type accessRequest struct {
	Proposal        *moneyProposal `json:"proposal,omitempty"`
	SessionID       string         `json:"session_id,omitempty"`
	Result          string         `json:"result,omitempty"`
	Kind            string         `json:"kind,omitempty"`
	Origin          string         `json:"origin,omitempty"`
	Username        string         `json:"username,omitempty"`
	SensitiveAction string         `json:"sensitive_action,omitempty"`
	RefusedID       string         `json:"refused_id,omitempty"`
	ReplacesID      string         `json:"replaces_id,omitempty"`
	AlwaysAllowed   bool           `json:"always_allowed"`

	ID          string               `json:"id"`
	WorkspaceID string               `json:"workspace_id"`
	GrantID     string               `json:"grant_id,omitempty"`
	GrantIDs    []string             `json:"grant_ids,omitempty"`
	ItemID      string               `json:"item_id"`
	Operation   string               `json:"operation"`
	Places      []accessRequestPlace `json:"places,omitempty"`
	// Rolling is the design's "how long: Always": a yes creates grants that
	// lapse only after 30 quiet days.
	Rolling        bool       `json:"rolling,omitempty"`
	RequestDigest  string     `json:"request_digest"`
	Status         string     `json:"status"`
	RequestedBy    string     `json:"requested_by"`
	Reason         string     `json:"reason,omitempty"`
	DecidedBy      string     `json:"decided_by,omitempty"`
	DecisionReason string     `json:"decision_reason,omitempty"`
	ExpiresAt      time.Time  `json:"expires_at"`
	CreatedAt      time.Time  `json:"created_at"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
}

type auditEvent struct {
	ID              string    `json:"id"`
	WorkspaceID     string    `json:"workspace_id"`
	ActorID         string    `json:"actor_id"`
	Action          string    `json:"action"`
	ItemID          string    `json:"item_id,omitempty"`
	RequestID       string    `json:"request_id,omitempty"`
	CorrelationID   string    `json:"correlation_id,omitempty"`
	EventKey        string    `json:"event_key,omitempty"`
	Outcome         string    `json:"outcome"`
	Decision        string    `json:"decision,omitempty"`
	Destination     string    `json:"destination,omitempty"`
	Detail          string    `json:"detail,omitempty"`
	IntegrityStatus string    `json:"integrity_status"`
	IntegrityHash   string    `json:"integrity_hash,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
}

// PasswordManager owns the management metadata and delegates secret custody
// to one encrypted payload per item. The memory mode is deliberately limited
// to API unit tests and database-less health checks; a configured database
// never silently falls back to it.
type PasswordManager struct {
	sharedBrowserMu sync.Mutex
	personal        personalSessions
	proofMu         sync.RWMutex
	limits          map[[2]string]keyLimit
	proofHash       []byte
	db              *database.RoutedDB
	key             []byte

	mu                sync.RWMutex
	memory            bool
	vaults            map[string]vaultRecord
	items             map[string]vaultRecord
	grants            map[string]grantRecord
	requests          map[string]accessRequest
	requestWake       chan struct{}
	assurance         map[string]assuranceRecord
	idempotent        map[string]string
	events            []auditEvent
	auditKeys         map[string]struct{}
	brokers           map[string]brokerSession
	exports           map[string]exportHandle
	sources           map[string]sourceRecord
	bindings          map[string]sourceBinding
	history           map[string][]itemHistoryRecord
	enrollments       map[string]workspaceEnrollment
	ownerTokens       map[string]ownerTokenRecord
	members           map[string]workspaceMember
	machines          map[string]machinePrincipalRecord
	planets           map[string]planetRecord
	nativeHosts       map[string]nativeHostEnrollment
	nativeSaves       sync.Map // latest nativeSaveReceipt per workspace and extension
	browsers          map[string]browserSession
	sshSigners        map[string]sshSignerSession
	recoveryEpochs    map[string]uint64
	browserExec       trustedBrowserExecutor
	policyMu          sync.Mutex
	agentRules        map[[3]string]agentRule
	credentialUseMu   sync.Mutex
	rotationMu        sync.Mutex
	providerTransport http.RoundTripper
}

type workspaceEnrollment struct {
	WorkspaceID, Status, EnrolledBy string
	EnrolledAt                      time.Time
}

type workspaceMember struct {
	ID, WorkspaceID, PrincipalID, Role, Status string
	CreatedAt, RevokedAt                       time.Time
}

type workspaceMemberInput struct {
	PrincipalID string `json:"principal_id"`
	Role        string `json:"role"`
}

type ownerTokenRecord struct {
	WorkspaceID, PrincipalID, Role, Status string
}

type ownerAuthContext struct {
	browserSession                 bool
	passwordUntil                  time.Time
	browserDigest                  string
	WorkspaceID, PrincipalID, Role string
	RunID                          string
	// PlanetTool and PlanetProject are the signed facts a verified agent run
	// presents: the tool and the project (its conversation). They name the
	// planet the run belongs to and are empty for every non-agent caller.
	PlanetTool, PlanetProject string
	AuthenticatedAt           time.Time
}

type machinePrincipalRecord struct {
	ID, WorkspaceID, MachineID, Label, TokenDigest, Status, CreatedBy string
	CreatedAt, RevokedAt                                              time.Time
}

type machinePrincipalInput struct {
	MachineID string `json:"machine_id"`
	Label     string `json:"label"`
}

type ownerAuthContextKey struct{}

type nativeHostEnrollment struct {
	WorkspaceID, ExtensionID, Origin, Status, EnrolledBy string
	EnrolledAt, RevokedAt                                time.Time
}

type itemHistoryRecord struct {
	ID, ItemID, ChangedBy, Ciphertext string
	Version                           int
	ChangedAt                         time.Time
}

type assuranceRecord struct {
	Workspace string
	Actor     string
	Operation string
	Request   string
	Expires   time.Time
	Consumed  bool
}

type createGrantInput struct {
	VaultID       string    `json:"vault_id"`
	ItemID        string    `json:"item_id"`
	ParentGrantID string    `json:"parent_grant_id"`
	PrincipalType string    `json:"principal_type"`
	PrincipalID   string    `json:"principal_id"`
	SelectorMode  string    `json:"selector_mode"`
	Members       []string  `json:"members"`
	Operations    []string  `json:"operations"`
	Target        string    `json:"target"`
	ExpiresAt     time.Time `json:"expires_at"`
	// Rolling is the design's "Always": no fixed end, but it lapses after 30
	// quiet days and each protected use rolls the window forward.
	Rolling bool `json:"rolling"`
	// Permanent is retired. It is still accepted so an old caller cannot silently
	// create a grant that outlives its owner; it now means the same as Rolling.
	Permanent bool `json:"permanent"`
	OneUse    bool `json:"one_use"`
}

type createAccessRequestInput struct {
	Proposal        *moneyProposal `json:"proposal,omitempty"`
	SessionID       string         `json:"session_id,omitempty"`
	narrowDeadline  time.Time
	Kind            string `json:"kind,omitempty"`
	Origin          string `json:"origin,omitempty"`
	Username        string `json:"username,omitempty"`
	SensitiveAction string `json:"sensitive_action,omitempty"`
	RefusedID       string `json:"refused_id,omitempty"`
	ReplacesID      string `json:"replaces_id,omitempty"`
	// GrantID is optional. When the agent already holds a grant it names it and
	// the request must stay within it. When it names none, the agent is asking
	// for a place it cannot open yet, and a yes creates the grant.
	GrantID string `json:"grant_id"`
	ItemID  string `json:"item_id"`
	// Places lists everything a job needs. When it is empty the single
	// ItemID/Operation pair is the one place, so older callers keep working.
	Places      []accessRequestPlace `json:"places"`
	Operation   string               `json:"operation"`
	Reason      string               `json:"reason"`
	DurationSec int                  `json:"duration_seconds"`
	// Rolling is the design's "how long: Always". When set, a yes creates
	// grants that lapse only after 30 quiet days. Unset means the grant expires
	// with the ask.
	Rolling        bool   `json:"rolling"`
	IdempotencyKey string `json:"-"`
}

// defaultAccessRequestTTL is how long an ask waits before it is treated as a no.
// The redesign replaces the old ten-minute cap: a job names its places in the
// evening and the answer can come hours later.
const defaultAccessRequestTTL = time.Hour

// rollingGrantQuietWindow is the design's "Always": a grant with no fixed end
// lapses once it has gone this long without a protected use. The window is
// rolled forward on each use, so only a quiet grant reaches its end.
const rollingGrantQuietWindow = 30 * 24 * time.Hour

// maxAccessRequestTTLSeconds bounds how far ahead a job may set its deadline.
const maxAccessRequestTTLSeconds = 24 * 60 * 60

// maxAccessRequestReason bounds the agent's own words, which are stored and
// shown as text only.
const maxAccessRequestReason = 2000

// maxAccessRequestPlaces bounds one job. A job named more than this is a sign
// the ask should be split, not that the card should grow.
const maxAccessRequestPlaces = 32

var supportedGrantOperations = map[string]bool{
	"rotate_password": true, "close_account": true, "enable_totp": true,
	"use": true, "reveal": true, "export": true, "inject": true, "sign": true,
}

func newPasswordManager(db *database.RoutedDB) *PasswordManager {
	key, err := configuredVaultKey(db)
	if err != nil && db != nil {
		log.Printf("vault is closed: %v", err)
		return &PasswordManager{db: db}
	}
	if err != nil {
		key = []byte("01234567890123456789012345678901")
	}
	return passwordManagerWithKey(db, key, configuredProofHash())
}

func passwordManagerWithKey(db *database.RoutedDB, key, proofHash []byte) *PasswordManager {
	manager := &PasswordManager{
		db: db, key: key, memory: db == nil, proofHash: proofHash,
		vaults: make(map[string]vaultRecord), items: make(map[string]vaultRecord),
		grants: make(map[string]grantRecord), requests: make(map[string]accessRequest), requestWake: make(chan struct{}, 1),
		assurance: make(map[string]assuranceRecord), idempotent: make(map[string]string), auditKeys: make(map[string]struct{}), brokers: make(map[string]brokerSession), exports: make(map[string]exportHandle), sources: make(map[string]sourceRecord), bindings: make(map[string]sourceBinding), history: make(map[string][]itemHistoryRecord), enrollments: make(map[string]workspaceEnrollment), ownerTokens: make(map[string]ownerTokenRecord), members: make(map[string]workspaceMember), machines: make(map[string]machinePrincipalRecord), planets: make(map[string]planetRecord), nativeHosts: make(map[string]nativeHostEnrollment), browsers: make(map[string]browserSession), sshSigners: make(map[string]sshSignerSession), recoveryEpochs: make(map[string]uint64),
	}
	if manager.memory {
		manager.vaults["personal"] = vaultRecord{Meta: VaultItem{VaultID: "personal"}, Workspace: "local", Status: "unlocked"}
	}
	return manager
}

// openVaultKeyAuthority is where the vault key is made on first install.
var openVaultKeyAuthority = credentialauthority.Default

func configuredVaultKey(db *database.RoutedDB) ([]byte, error) {
	raw, err := resolveSecretsManagerCredential("SECRETS_MANAGER_VAULT_KEY", "vrooli/secrets-manager/vault", "encryption-key")
	if errors.Is(err, credentialauthority.ErrUnconfigured) && db != nil {
		raw, err = makeVaultKey(db)
	}
	if err != nil {
		return nil, fmt.Errorf("resolve vault encryption key: %w", err)
	}
	if raw == "" {
		return nil, errVaultKeyMissing
	}
	if key, err := base64.RawStdEncoding.DecodeString(raw); err == nil && len(key) == 32 {
		return key, nil
	}
	if key, err := hex.DecodeString(raw); err == nil && len(key) == 32 {
		return key, nil
	}
	return nil, fmt.Errorf("%w: expected 32-byte base64 or hex key", errVaultKeyMissing)
}

// makeVaultKey stores a new key for a vault that has sealed nothing yet. No
// person could know this key. A stored key is returned as it is, and a vault
// that already holds sealed items never gets a new one.
func makeVaultKey(db *database.RoutedDB) (string, error) {
	authority, err := openVaultKeyAuthority()
	if err != nil {
		return "", fmt.Errorf("credential authority unavailable: %w", err)
	}
	identity, err := credentialauthority.ParseIdentity("vrooli/secrets-manager/vault")
	if err != nil {
		return "", err
	}
	key, err := authority.ResolveOrMint(identity, "encryption-key", sealedVaultData{db}, func() (string, error) {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return "", err
		}
		return base64.RawStdEncoding.EncodeToString(raw), nil
	})
	var refused *credentialauthority.MintRefusedError
	if errors.As(err, &refused) {
		return "", fmt.Errorf("%w: this vault was set up with an older key that this computer does not have, so no new one was made; restore it from your recovery bundle", errVaultKeyMissing)
	}
	return key, err
}

// sealedVaultData is the history of the vault key: the sealed rows themselves.
type sealedVaultData struct{ db *database.RoutedDB }

func (v sealedVaultData) Minted(credentialauthority.Identity, string) (bool, error) {
	var sealed bool
	err := v.db.QueryRowContext(context.Background(), `SELECT EXISTS(SELECT 1 FROM pm_items) OR EXISTS(SELECT 1 FROM pm_item_history) OR EXISTS(SELECT 1 FROM pm_export_handles) OR EXISTS(SELECT 1 FROM pm_password_rotations)`).Scan(&sealed)
	return sealed, err
}

func (sealedVaultData) RecordMint(credentialauthority.Identity, string) error { return nil }

func getEnv(name string) string {
	// Kept behind a function so tests can replace the constructor without
	// mutating process-global configuration.
	return lookupEnv(name)
}

var lookupEnv = func(name string) string { return getenv(name) }

// getenv is separated into a tiny function to keep this file easy to test in
// package main without shadowing os.Getenv in existing scenario tests.
func getenv(name string) string { return os.Getenv(name) }
