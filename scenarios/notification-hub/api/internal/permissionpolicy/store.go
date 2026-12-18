package permissionpolicy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/api-core/storage"
)

//go:embed defaults.json
var defaultFiles embed.FS

var permissionIDPattern = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,95}$`)

type Options struct {
	// ResolvePath selects the authoritative mutable policy document. A nil
	// resolver uses the Notification Hub scenario-data path.
	ResolvePath func(context.Context) (string, error)
	Now         func() time.Time
	// OwnerIdentity resolves the exact configured recipient who can approve
	// policy proposals. A missing identity fails closed for proposal creation.
	OwnerIdentity func(context.Context) string
	DefaultPolicy func() (Policy, error)
}

type Store struct {
	mu            sync.Mutex
	resolvePath   func(context.Context) (string, error)
	now           func() time.Time
	ownerIdentity func(context.Context) string
	defaultPolicy func() (Policy, error)
}

func NewStore(options Options) *Store {
	if options.ResolvePath == nil {
		options.ResolvePath = defaultPath
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.OwnerIdentity == nil {
		options.OwnerIdentity = func(context.Context) string { return strings.TrimSpace(os.Getenv("VROOLI_NOTIFICATION_RECIPIENT")) }
	}
	if options.DefaultPolicy == nil {
		options.DefaultPolicy = func() (Policy, error) {
			policy, err := DefaultPolicy()
			if err == nil {
				policy.UpdatedAt = formatTime(options.Now().UTC())
			}
			return policy, err
		}
	}
	return &Store{
		resolvePath: options.ResolvePath, now: options.Now,
		ownerIdentity: options.OwnerIdentity, defaultPolicy: options.DefaultPolicy,
	}
}

func defaultPath(_ context.Context) (string, error) {
	if path := strings.TrimSpace(os.Getenv("NOTIFICATION_HUB_PERMISSION_POLICY_PATH")); path != "" {
		return filepath.Abs(path)
	}
	if dataDir := strings.TrimSpace(os.Getenv("SCENARIO_DATA_DIR")); dataDir != "" {
		return filepath.Abs(filepath.Join(dataDir, "permission-policy.json"))
	}
	resolver, err := storage.NewResolver(storage.ResolverConfig{AppID: "vrooli", Profile: storage.ProfileAuto})
	if err != nil {
		return "", fmt.Errorf("create Notification Hub policy storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("notification-hub")
	if err != nil {
		return "", fmt.Errorf("resolve Notification Hub policy storage namespace: %w", err)
	}
	return resolver.Path(storage.Options{ScenarioID: scenarioID}, storage.ClassData, "permission-policy.json")
}

// DefaultPolicy loads the inspectable embedded policy catalog. Its steward
// proposal grant remains disabled after the timestamp; time passing never
// changes the enabled bit.
func DefaultPolicy() (Policy, error) {
	data, err := defaultFiles.ReadFile("defaults.json")
	if err != nil {
		return Policy{}, policyError(ErrorInvalidCatalog, "catalog", "embedded permission policy defaults are unavailable", err)
	}
	var policy Policy
	if err := decodeStrict(data, &policy); err != nil {
		return Policy{}, policyError(ErrorInvalidCatalog, "catalog", "embedded permission policy defaults are invalid", err)
	}
	if policy.UpdatedAt == "" {
		policy.UpdatedAt = formatTime(time.Now().UTC())
	}
	if err := validatePolicy(policy); err != nil {
		return Policy{}, policyError(ErrorInvalidCatalog, "catalog", "embedded permission policy defaults fail validation", err)
	}
	return clonePolicy(policy), nil
}

// Load returns the active policy. A missing file yields secure embedded
// defaults without writing or implicitly activating anything.
func (s *Store) Load(ctx context.Context) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocument(ctx)
	if err != nil {
		return Policy{}, err
	}
	return clonePolicy(doc.Policy), nil
}

// IsAllowed reads the active policy for a single operation. Unknown actor,
// resource, or action combinations fail closed.
func (s *Store) IsAllowed(ctx context.Context, actor, resource, action string) (bool, error) {
	policy, err := s.Load(ctx)
	if err != nil {
		return false, err
	}
	return policy.Allows(actor, resource, action, s.now().UTC()), nil
}

func (s *Store) UpdatePolicy(ctx context.Context, expectedRevision int64, updatedBy string, changes []PermissionGrant) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	updatedBy = strings.TrimSpace(updatedBy)
	if updatedBy == "" {
		return Policy{}, policyError(ErrorInvalidRequest, "updatedBy", "is required", nil)
	}
	if err := validateGrants(changes); err != nil {
		return Policy{}, err
	}
	doc, err := s.readDocument(ctx)
	if err != nil {
		return Policy{}, err
	}
	if doc.Policy.Revision != expectedRevision {
		return Policy{}, policyError(ErrorRevisionConflict, "expectedRevision", fmt.Sprintf("expected %d; current revision is %d", expectedRevision, doc.Policy.Revision), nil)
	}
	updated, err := applyGrants(doc.Policy, changes, s.now().UTC())
	if err != nil {
		return Policy{}, err
	}
	updated.Revision++
	updated.UpdatedBy = updatedBy
	updated.UpdatedAt = formatTime(s.now())
	doc.History = append(doc.History, AuditEntry{
		At: updated.UpdatedAt, Actor: updatedBy, Action: "owner_policy_update",
		FromRevision: doc.Policy.Revision, ToRevision: updated.Revision, Changes: cloneGrants(changes), Summary: summarizeChanges(changes),
	})
	doc.Policy = updated
	refreshSignals(&doc, s.now().UTC())
	if err := s.writeDocument(ctx, doc); err != nil {
		return Policy{}, err
	}
	return clonePolicy(doc.Policy), nil
}

// RecordProposal binds one portfolio-steward proposal to the Hub ask ID that
// carries it to the configured owner. The authenticated API is responsible for
// verifying the sender token before invoking this method.
func (s *Store) RecordProposal(ctx context.Context, askID string, expectedRevision int64, requester, requesterSource, recipient, reason string, changes []PermissionGrant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	askID, requester, requesterSource, recipient, reason = strings.TrimSpace(askID), strings.TrimSpace(requester), strings.TrimSpace(requesterSource), strings.TrimSpace(recipient), strings.TrimSpace(reason)
	if askID == "" || requester == "" || recipient == "" || reason == "" {
		return policyError(ErrorInvalidRequest, "proposal", "ask id, requester, recipient, and reason are required", nil)
	}
	if requesterSource != StewardActor {
		return policyError(ErrorForbidden, "requesterSource", "only the portfolio steward can propose permission changes", nil)
	}
	if expectedRevision < 1 {
		return policyError(ErrorInvalidRequest, "expectedRevision", "must be positive", nil)
	}
	if err := validateGrants(changes); err != nil {
		return err
	}
	for _, grant := range changes {
		if grant.PermissionID == StewardProposalPermissionID {
			return policyError(ErrorForbidden, "changes", "the steward cannot propose changes to its own proposal capability", nil)
		}
	}
	doc, err := s.readDocument(ctx)
	if err != nil {
		return err
	}
	for _, proposal := range doc.Proposals {
		if proposal.AskID == askID {
			if proposal.ExpectedRevision == expectedRevision && proposal.Requester == requester && proposal.RequesterSource == requesterSource && proposal.Recipient == recipient && proposal.Reason == reason && sameGrants(proposal.Changes, changes) {
				return nil
			}
			return policyError(ErrorProposalConflict, "askId", "already identifies a different permission proposal", nil)
		}
	}
	if doc.Policy.Revision != expectedRevision {
		return policyError(ErrorRevisionConflict, "expectedRevision", fmt.Sprintf("expected %d; current revision is %d", expectedRevision, doc.Policy.Revision), nil)
	}
	if recipient != strings.TrimSpace(s.ownerIdentity(ctx)) {
		return policyError(ErrorForbidden, "recipient", "proposal recipient does not match the configured owner", nil)
	}
	if !permissionEnabled(doc.Policy, StewardProposalPermissionID, s.now().UTC()) {
		return policyError(ErrorPermissionDisabled, StewardProposalPermissionID, "portfolio-steward permission proposals are disabled", nil)
	}
	proposal := Proposal{
		AskID: askID, ExpectedRevision: expectedRevision, Requester: requester,
		RequesterSource: requesterSource, Recipient: recipient, Reason: reason,
		Changes: cloneGrants(changes), Status: ProposalPending, RequestedAt: formatTime(s.now()),
	}
	doc.Proposals = append(doc.Proposals, proposal)
	doc.History = append(doc.History, AuditEntry{
		At: proposal.RequestedAt, Actor: requester, Action: "steward_change_proposed",
		FromRevision: doc.Policy.Revision, ToRevision: doc.Policy.Revision,
		AskID: askID, Reason: reason, Changes: cloneGrants(changes), Summary: "Steward proposed permission changes: " + reason,
	})
	return s.writeDocument(ctx, doc)
}

// ApplyApprovedChange verifies the saved proposal against exact Hub ask
// evidence, then applies the grants and appends the audit record in one atomic
// document replacement. The API must fetch and authenticate the ask first.
func (s *Store) ApplyApprovedChange(ctx context.Context, askID, updatedBy string, evidence ApprovalEvidence) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	askID, updatedBy = strings.TrimSpace(askID), strings.TrimSpace(updatedBy)
	if askID == "" || updatedBy == "" {
		return Policy{}, policyError(ErrorInvalidRequest, "apply", "ask id and owner identity are required", nil)
	}
	doc, err := s.readDocument(ctx)
	if err != nil {
		return Policy{}, err
	}
	index := proposalIndex(doc.Proposals, askID)
	if index < 0 {
		return Policy{}, policyError(ErrorProposalNotFound, "askId", "no permission change proposal is recorded for this ask", nil)
	}
	proposal := doc.Proposals[index]
	if proposal.Status != ProposalPending {
		return Policy{}, policyError(ErrorProposalConflict, "askId", "proposal has already been applied or resolved", nil)
	}
	if doc.Policy.Revision != proposal.ExpectedRevision {
		return Policy{}, policyError(ErrorRevisionConflict, "expectedRevision", fmt.Sprintf("proposal used revision %d; current revision is %d", proposal.ExpectedRevision, doc.Policy.Revision), nil)
	}
	if err := validateApproval(askID, updatedBy, proposal, evidence, strings.TrimSpace(s.ownerIdentity(ctx))); err != nil {
		return Policy{}, err
	}
	evidence = normalizeApproval(evidence)
	updated, err := applyGrants(doc.Policy, proposal.Changes, s.now().UTC())
	if err != nil {
		return Policy{}, err
	}
	updated.Revision++
	updated.UpdatedBy = updatedBy
	updated.UpdatedAt = formatTime(s.now())
	proposal.Status = ProposalApplied
	proposal.Approval = cloneApproval(&evidence)
	proposal.AppliedAt = updated.UpdatedAt
	doc.Proposals[index] = proposal
	doc.History = append(doc.History, AuditEntry{
		At: updated.UpdatedAt, Actor: updatedBy, Action: "steward_change_approved_and_applied",
		FromRevision: doc.Policy.Revision, ToRevision: updated.Revision,
		AskID: askID, Reason: proposal.Reason, Changes: cloneGrants(proposal.Changes),
		ApprovalEvidence: cloneApproval(&evidence), Summary: "Owner approved steward permission changes: " + proposal.Reason,
	})
	doc.Policy = updated
	refreshSignals(&doc, s.now().UTC())
	if err := s.writeDocument(ctx, doc); err != nil {
		return Policy{}, err
	}
	return clonePolicy(doc.Policy), nil
}

func (s *Store) History(ctx context.Context, limit int) ([]AuditEntry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocument(ctx)
	if err != nil {
		return nil, err
	}
	entries := append([]AuditEntry(nil), doc.History...)
	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	for i := range entries {
		entries[i].Changes = cloneGrants(entries[i].Changes)
		entries[i].ApprovalEvidence = cloneApproval(entries[i].ApprovalEvidence)
	}
	return entries, nil
}

func (s *Store) Proposals(ctx context.Context) ([]Proposal, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, err := s.readDocument(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Proposal, len(doc.Proposals))
	for i := range doc.Proposals {
		out[i] = cloneProposal(doc.Proposals[i])
	}
	return out, nil
}

func (s *Store) readDocument(ctx context.Context) (document, error) {
	path, err := s.resolvePath(ctx)
	if err != nil {
		return document{}, policyError(ErrorPersistence, "path", "could not resolve permission policy path", err)
	}
	if !filepath.IsAbs(path) {
		return document{}, policyError(ErrorPersistence, "path", "permission policy path must be absolute", nil)
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		policy, err := s.defaultPolicy()
		if err != nil {
			return document{}, policyError(ErrorInvalidCatalog, "catalog", "embedded permission policy defaults are unavailable", err)
		}
		policy = clonePolicy(policy)
		if policy.UpdatedAt == "" {
			policy.UpdatedAt = formatTime(s.now())
		}
		policy.StewardChangePermissionDisabledUntil = stewardDisabledUntil(policy)
		if err := validatePolicy(policy); err != nil {
			return document{}, err
		}
		doc := document{Policy: policy, Proposals: []Proposal{}, History: []AuditEntry{}}
		refreshSignals(&doc, s.now().UTC())
		return doc, nil
	}
	if err != nil {
		return document{}, policyError(ErrorPersistence, "path", "could not read permission policy", err)
	}
	var doc document
	if err := decodeStrict(data, &doc); err != nil {
		return document{}, policyError(ErrorCorruptState, "document", "stored permission policy is unreadable", err)
	}
	if doc.Policy.Permissions == nil || doc.Proposals == nil || doc.History == nil {
		return document{}, policyError(ErrorCorruptState, "document", "stored policy must include permissions, proposals, and history arrays", nil)
	}
	defaults, err := s.defaultPolicy()
	if err != nil {
		return document{}, policyError(ErrorInvalidCatalog, "catalog", "embedded permission policy defaults are unavailable", err)
	}
	defaultByID := make(map[string]Permission, len(defaults.Permissions))
	for _, permission := range defaults.Permissions {
		defaultByID[permission.ID] = permission
	}
	var upgraded []string
	for i := range doc.Policy.Permissions {
		permission := &doc.Policy.Permissions[i]
		if permission.Level == "" {
			if catalog, exists := defaultByID[permission.ID]; exists {
				permission.Level = catalog.Level
				upgraded = append(upgraded, permission.ID)
			}
		}
	}
	if err := validatePolicy(doc.Policy); err != nil {
		return document{}, policyError(ErrorCorruptState, "policy", "stored permission policy fails validation", err)
	}
	for _, proposal := range doc.Proposals {
		if proposal.AskID == "" || (proposal.Status != ProposalPending && proposal.Status != ProposalApplied) {
			return document{}, policyError(ErrorCorruptState, "proposals", "stored proposal has invalid identity or status", nil)
		}
		if err := validateGrants(proposal.Changes); err != nil {
			return document{}, policyError(ErrorCorruptState, "proposals", "stored proposal changes are invalid", err)
		}
	}
	// New catalog entries are durable migrations. Existing operator changes
	// remain intact, while new write grants start disabled until the owner
	// explicitly enables them in the catalog.
	seen := make(map[string]struct{}, len(doc.Policy.Permissions))
	for _, permission := range doc.Policy.Permissions {
		seen[permission.ID] = struct{}{}
	}
	var added []Permission
	for _, permission := range defaults.Permissions {
		if _, exists := seen[permission.ID]; !exists {
			if permission.Level == LevelWrite {
				permission.Enabled = false
			}
			doc.Policy.Permissions = append(doc.Policy.Permissions, permission)
			added = append(added, permission)
		}
	}
	if len(added) > 0 || len(upgraded) > 0 {
		previousRevision := doc.Policy.Revision
		doc.Policy.Revision++
		doc.Policy.UpdatedAt = formatTime(s.now())
		doc.Policy.UpdatedBy = "system-catalog-migration"
		doc.History = append(doc.History, AuditEntry{
			At: doc.Policy.UpdatedAt, Actor: doc.Policy.UpdatedBy, Action: "catalog_migration",
			FromRevision: previousRevision, ToRevision: doc.Policy.Revision,
			Summary: catalogMigrationSummary(added, upgraded),
		})
		if err := s.writeDocument(ctx, doc); err != nil {
			return document{}, err
		}
	}
	refreshSignals(&doc, s.now().UTC())
	return doc, nil
}

func catalogMigrationSummary(added []Permission, upgraded []string) string {
	var changes []string
	if len(added) > 0 {
		changes = append(changes, "added permissions "+strings.Join(permissionIDs(added), ", "))
	}
	if len(upgraded) > 0 {
		changes = append(changes, "added access levels to "+strings.Join(upgraded, ", "))
	}
	return strings.Join(changes, "; ")
}

func permissionIDs(permissions []Permission) []string {
	ids := make([]string, 0, len(permissions))
	for _, permission := range permissions {
		ids = append(ids, permission.ID)
	}
	return ids
}

func (s *Store) writeDocument(ctx context.Context, doc document) error {
	path, err := s.resolvePath(ctx)
	if err != nil {
		return policyError(ErrorPersistence, "path", "could not resolve permission policy path", err)
	}
	if !filepath.IsAbs(path) {
		return policyError(ErrorPersistence, "path", "permission policy path must be absolute", nil)
	}
	if err := validatePolicy(doc.Policy); err != nil {
		return err
	}
	if doc.Proposals == nil {
		doc.Proposals = []Proposal{}
	}
	if doc.History == nil {
		doc.History = []AuditEntry{}
	}
	refreshSignals(&doc, s.now().UTC())
	doc.Policy.CatalogDigest, doc.Policy.Status, doc.Policy.Diagnostic = "", "", ""
	doc.Policy.History = nil
	payload, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return policyError(ErrorPersistence, "document", "could not encode permission policy", err)
	}
	if err := storage.WriteFileAtomic(path, payload, 0o600); err != nil {
		return policyError(ErrorPersistence, "write", "could not atomically replace permission policy", err)
	}
	return nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return errors.New("document contains multiple JSON values")
		}
		return err
	}
	return nil
}

func validatePolicy(policy Policy) error {
	if policy.Revision < 1 {
		return policyError(ErrorInvalidPolicy, "revision", "must be positive", nil)
	}
	if strings.TrimSpace(policy.UpdatedAt) == "" {
		return policyError(ErrorInvalidPolicy, "updatedAt", "is required", nil)
	}
	if _, err := time.Parse(time.RFC3339Nano, policy.UpdatedAt); err != nil {
		return policyError(ErrorInvalidPolicy, "updatedAt", "must be an RFC3339 timestamp", err)
	}
	if strings.TrimSpace(policy.UpdatedBy) == "" {
		return policyError(ErrorInvalidPolicy, "updatedBy", "is required", nil)
	}
	if _, err := time.Parse(time.RFC3339Nano, policy.StewardChangePermissionDisabledUntil); err != nil {
		return policyError(ErrorInvalidPolicy, "stewardChangePermissionDisabledUntil", "must be an RFC3339 timestamp", err)
	}
	if policy.Permissions == nil {
		return policyError(ErrorInvalidPolicy, "permissions", "must be an array", nil)
	}
	seen := make(map[string]struct{}, len(policy.Permissions))
	for i, permission := range policy.Permissions {
		field := fmt.Sprintf("permissions[%d]", i)
		if !permissionIDPattern.MatchString(permission.ID) {
			return policyError(ErrorInvalidPolicy, field+".id", "must be a stable lowercase identifier", nil)
		}
		if _, exists := seen[permission.ID]; exists {
			return policyError(ErrorInvalidPolicy, field+".id", "duplicates another permission id", nil)
		}
		seen[permission.ID] = struct{}{}
		if strings.TrimSpace(permission.Title) == "" || strings.TrimSpace(permission.Description) == "" || strings.TrimSpace(permission.Actor) == "" || strings.TrimSpace(permission.Resource) == "" || strings.TrimSpace(permission.Action) == "" || strings.TrimSpace(permission.Rationale) == "" {
			return policyError(ErrorInvalidPolicy, field, "title, description, actor, resource, action, and rationale are required", nil)
		}
		if permission.Level != LevelRead && permission.Level != LevelWrite {
			return policyError(ErrorInvalidPolicy, field+".level", "must be read or write", nil)
		}
		if (permission.Action == "read") != (permission.Level == LevelRead) {
			return policyError(ErrorInvalidPolicy, field+".level", "read actions must use the read level and all other actions must use the write level", nil)
		}
		if permission.DisabledUntil != "" {
			if _, err := time.Parse(time.RFC3339Nano, permission.DisabledUntil); err != nil {
				return policyError(ErrorInvalidPolicy, field+".disabledUntil", "must be empty or RFC3339", err)
			}
		}
		if permission.Actor == StewardActor && (permission.Resource == "notifications" || permission.Resource == "decisions") {
			return policyError(ErrorInvalidPolicy, field, "portfolio steward must not receive notification or decision operation permissions", nil)
		}
	}
	if permission, ok := findPermission(policy, StewardProposalPermissionID); !ok || permission.Actor != StewardActor || permission.Resource != "permission_policy" || permission.Action != "propose" {
		return policyError(ErrorInvalidPolicy, "permissions", "catalog must retain the portfolio-steward proposal-only permission", nil)
	}
	if policy.StewardChangePermissionDisabledUntil != stewardDisabledUntil(policy) {
		return policyError(ErrorInvalidPolicy, "stewardChangePermissionDisabledUntil", "must match the proposal permission's catalog entry", nil)
	}
	return nil
}

func validateGrants(changes []PermissionGrant) error {
	if len(changes) == 0 {
		return policyError(ErrorInvalidRequest, "changes", "must contain at least one permission grant", nil)
	}
	seen := make(map[string]struct{}, len(changes))
	for i, grant := range changes {
		field := fmt.Sprintf("changes[%d].permissionId", i)
		if !permissionIDPattern.MatchString(grant.PermissionID) {
			return policyError(ErrorInvalidRequest, field, "must be a stable permission id", nil)
		}
		if _, exists := seen[grant.PermissionID]; exists {
			return policyError(ErrorInvalidRequest, field, "duplicates another permission grant", nil)
		}
		seen[grant.PermissionID] = struct{}{}
	}
	return nil
}

func sameGrants(left, right []PermissionGrant) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}

func applyGrants(policy Policy, changes []PermissionGrant, now time.Time) (Policy, error) {
	updated := clonePolicy(policy)
	byID := make(map[string]int, len(updated.Permissions))
	for index, permission := range updated.Permissions {
		byID[permission.ID] = index
	}
	for _, grant := range changes {
		index, ok := byID[grant.PermissionID]
		if !ok {
			return Policy{}, policyError(ErrorInvalidRequest, grant.PermissionID, "permission id is not in the catalog", nil)
		}
		permission := updated.Permissions[index]
		if permission.DisabledUntil != "" && grant.Enabled && now.Before(mustParseTime(permission.DisabledUntil)) {
			return Policy{}, policyError(ErrorCooldownActive, grant.PermissionID, "permission cannot be enabled before its disabled-until timestamp", nil)
		}
		permission.Enabled = grant.Enabled
		updated.Permissions[index] = permission
	}
	return updated, nil
}

func permissionEnabled(policy Policy, id string, now time.Time) bool {
	permission, ok := findPermission(policy, id)
	if !ok || !permission.Enabled {
		return false
	}
	if permission.DisabledUntil != "" && now.Before(mustParseTime(permission.DisabledUntil)) {
		return false
	}
	return true
}

func stewardDisabledUntil(policy Policy) string {
	permission, ok := findPermission(policy, StewardProposalPermissionID)
	if !ok {
		return ""
	}
	return permission.DisabledUntil
}

func summarizeChanges(changes []PermissionGrant) string {
	parts := make([]string, 0, len(changes))
	for _, change := range changes {
		verb := "disabled"
		if change.Enabled {
			verb = "enabled"
		}
		parts = append(parts, verb+" "+change.PermissionID)
	}
	return strings.Join(parts, "; ")
}

func refreshSignals(doc *document, now time.Time) {
	if doc == nil {
		return
	}
	catalog := append([]Permission(nil), doc.Policy.Permissions...)
	for i := range catalog {
		catalog[i].Enabled = false
	}
	permissions, err := json.Marshal(catalog)
	if err == nil {
		digest := sha256.Sum256(permissions)
		doc.Policy.CatalogDigest = fmt.Sprintf("sha256:%x", digest)
	}
	proposalPermission, exists := findPermission(doc.Policy, StewardProposalPermissionID)
	if exists && proposalPermission.Enabled && proposalPermission.DisabledUntil != "" && now.Before(mustParseTime(proposalPermission.DisabledUntil)) {
		doc.Policy.Status = "invalid_cooldown"
		doc.Policy.Diagnostic = "portfolio-steward proposal permission is enabled before its disabled-until timestamp"
		return
	}
	if exists && proposalPermission.Enabled {
		doc.Policy.Status = "ready"
		doc.Policy.Diagnostic = ""
	} else {
		doc.Policy.Status = "steward_proposals_disabled"
		doc.Policy.Diagnostic = "portfolio-steward may propose policy changes only after an owner enables the proposal permission; elapsed time does not enable it"
	}
	doc.Policy.History = make([]PermissionChange, 0, len(doc.History))
	for _, entry := range doc.History {
		if entry.ToRevision == entry.FromRevision {
			continue
		}
		doc.Policy.History = append(doc.Policy.History, PermissionChange{
			Revision: entry.ToRevision, ChangedAt: entry.At, ChangedBy: entry.Actor,
			ApprovalAskID: entry.AskID, Summary: entry.Summary,
		})
	}
}

func findPermission(policy Policy, id string) (Permission, bool) {
	for _, permission := range policy.Permissions {
		if permission.ID == id {
			return permission, true
		}
	}
	return Permission{}, false
}

func mustParseTime(value string) time.Time {
	parsed, _ := time.Parse(time.RFC3339Nano, value)
	return parsed
}

func validateApproval(askID, updatedBy string, proposal Proposal, evidence ApprovalEvidence, configuredOwner string) error {
	evidence = normalizeApproval(evidence)
	if evidence.AskID != askID || evidence.Recipient != proposal.Recipient || evidence.RequesterSource != proposal.RequesterSource {
		return policyError(ErrorApprovalRequired, "approvalEvidence", "approval does not identify this proposal ask, recipient, and requester source", nil)
	}
	if evidence.Status != ExpectedApprovalStatus || evidence.Answer != ExpectedApprovalAnswer {
		return policyError(ErrorApprovalRequired, "approvalEvidence", "proposal ask has not been answered with an explicit approval", nil)
	}
	if configuredOwner == "" || evidence.Recipient != configuredOwner || evidence.ApprovedBy == "" || updatedBy != evidence.ApprovedBy {
		return policyError(ErrorForbidden, "approvedBy", "proposal approval must be the verified actor who answered the configured owner's exact ask", nil)
	}
	if _, err := time.Parse(time.RFC3339Nano, evidence.ApprovedAt); err != nil {
		return policyError(ErrorApprovalRequired, "approvedAt", "must be a verified RFC3339 timestamp", err)
	}
	return nil
}

func normalizeApproval(evidence ApprovalEvidence) ApprovalEvidence {
	evidence.AskID = strings.TrimSpace(evidence.AskID)
	evidence.Recipient = strings.TrimSpace(evidence.Recipient)
	evidence.RequesterSource = strings.TrimSpace(evidence.RequesterSource)
	evidence.Status = strings.TrimSpace(evidence.Status)
	evidence.Answer = strings.TrimSpace(evidence.Answer)
	evidence.ApprovedBy = strings.TrimSpace(evidence.ApprovedBy)
	evidence.ApprovedAt = strings.TrimSpace(evidence.ApprovedAt)
	return evidence
}

func proposalIndex(proposals []Proposal, askID string) int {
	for i := range proposals {
		if proposals[i].AskID == askID {
			return i
		}
	}
	return -1
}
