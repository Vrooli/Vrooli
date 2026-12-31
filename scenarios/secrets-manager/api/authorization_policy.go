//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"secrets-manager-api/internal/envx"
)

// AuthorizationPolicy is the single decision point for "who may do what" in
// Secrets Manager. Every request-scoped permission question flows through it so
// the product has exactly one place to reason about, configure, and audit
// access. It replaces the role tables and per-handler checks that previously
// drifted apart across the vault, the broker, and the deployment surface.
//
// The policy has two modes. Strict is the default and is least-privilege: the
// boundary verifies identities, roles are enforced, and every capability is
// scoped. Open is a deliberate testing and pre-maturity mode: no identity is
// verified, every caller is treated as the owner, and every capability is
// granted. Open is never selected by default and every use is recorded.
type AuthorizationPolicy struct {
	mode          PolicyMode
	openWorkspace string
	openPrincipal string
}

// PolicyMode names how the policy resolves identity and capability.
type PolicyMode string

const (
	// PolicyModeStrict verifies identities and enforces least-privilege roles.
	PolicyModeStrict PolicyMode = "strict"
	// PolicyModeOpen bypasses identity verification and grants every
	// capability. It exists for testing and until the product matures.
	PolicyModeOpen PolicyMode = "open"
)

// PolicyModeEnvironment names the variable that selects the initial mode. It is
// the bootstrap value; a persisted settings override wins once one exists.
const PolicyModeEnvironment = "SECRETS_MANAGER_AUTHORIZATION"

// PolicySettingsEnvironment names the file that holds the runtime override.
const PolicySettingsEnvironment = "SECRETS_MANAGER_AUTHORIZATION_FILE"

// defaultOpenPrincipal is the identity synthesized for every caller in open
// mode. It matches the local owner so audit records name a real principal.
const defaultOpenPrincipal = "local-owner"

// Mode returns the effective mode, defaulting to strict when unset.
func (p AuthorizationPolicy) Mode() PolicyMode {
	if p.mode == "" {
		return PolicyModeStrict
	}
	return p.mode
}

// Open reports whether the policy bypasses identity and grants everything.
func (p AuthorizationPolicy) Open() bool { return p.Mode() == PolicyModeOpen }

// OpenPrincipal builds the owner context synthesized for a caller in open mode.
// The workspace and actor the caller named are preserved so audit and grant
// checks stay meaningful; only identity verification is skipped.
func (p AuthorizationPolicy) OpenPrincipal(workspace, actor string) ownerAuthContext {
	if strings.TrimSpace(workspace) == "" {
		workspace = p.openWorkspace
	}
	if strings.TrimSpace(workspace) == "" {
		workspace = "local"
	}
	principal := strings.TrimSpace(actor)
	if principal == "" {
		principal = strings.TrimSpace(p.openPrincipal)
	}
	if principal == "" {
		principal = defaultOpenPrincipal
	}
	return ownerAuthContext{WorkspaceID: workspace, PrincipalID: principal, Role: "owner"}
}

// roleCapabilities is the least-privilege capability table for strict mode. It
// is the only place role powers are declared, so a role can never gain a power
// by a forgotten handler check.
var roleCapabilities = map[string]map[workspaceCapability]bool{
	"owner": {
		capabilityMetadataRead: true, capabilityItemWrite: true, capabilitySecretReveal: true,
		capabilityGrantManage: true, capabilityAuditRead: true, capabilityMemberManage: true, capabilityVaultManage: true,
	},
	"admin": {
		capabilityMetadataRead: true, capabilityItemWrite: true, capabilitySecretReveal: true,
		capabilityGrantManage: true, capabilityAuditRead: true, capabilityMemberManage: true, capabilityVaultManage: true,
	},
	"member": {
		capabilityMetadataRead: true, capabilityItemWrite: true, capabilitySecretReveal: true, capabilityVaultManage: true,
	},
	"viewer": {
		capabilityMetadataRead: true,
	},
	"security-operator": {
		capabilityMetadataRead: true, capabilityAuditRead: true,
	},
}

// agentCapabilities is the trust-first default for agent and machine
// principals: a verified local agent reads metadata and reveals values, writes
// items, self-serves grants, reads audit, and manages its vault by default.
// Only workspace membership administration stays a human decision. This is the
// one declared agent authority; it no longer depends on the open test mode.
var agentCapabilities = map[workspaceCapability]bool{
	capabilityMetadataRead: true, capabilityItemWrite: true, capabilitySecretReveal: true,
	capabilityGrantManage: true, capabilityAuditRead: true, capabilityVaultManage: true,
}

// ProtectedSecretEnvironment names the comma-separated secret item IDs that stay
// protected from an agent even though an agent is otherwise trusted by default.
// It is empty by default: protection is an explicit opt-in on a specific
// resource, never a default gate. Item IDs are matched exactly.
const ProtectedSecretEnvironment = "SECRETS_MANAGER_AGENT_PROTECTED_SECRETS"

// protectedSecrets is the one declared opt-in exception registry for the
// trust-first agent default. An owner names specific secrets here; everything
// else stays open to a trusted agent. Do not add a second exception list.
var protectedSecrets sync.Map // secret item ID -> struct{}

// ProtectSecret names specific secret item IDs that stay refused to an agent.
// Calling it with no IDs (the default) leaves the whole vault open to agents.
// The returned function removes the named entries again.
func ProtectSecret(ids ...string) func() {
	added := make([]string, 0, len(ids))
	for _, id := range ids {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			protectedSecrets.Store(trimmed, struct{}{})
			added = append(added, trimmed)
		}
	}
	return func() {
		for _, id := range added {
			protectedSecrets.Delete(id)
		}
	}
}

// SecretProtected reports whether an owner opted a secret item ID out of the
// agent default.
func SecretProtected(id string) bool {
	if strings.TrimSpace(id) == "" {
		return false
	}
	_, ok := protectedSecrets.Load(strings.TrimSpace(id))
	return ok
}

// ProtectedSecrets lists the declared opt-in exceptions, sorted, so an operator
// or agent can query which specific secrets stay withheld from the default.
func ProtectedSecrets() []string {
	ids := make([]string, 0, 8)
	protectedSecrets.Range(func(key, _ any) bool {
		if id, ok := key.(string); ok {
			ids = append(ids, id)
		}
		return true
	})
	sort.Strings(ids)
	return ids
}

// seedProtectedSecrets loads the declared opt-in exceptions from configuration.
func seedProtectedSecrets(raw string) {
	for _, id := range strings.Split(raw, ",") {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			protectedSecrets.Store(trimmed, struct{}{})
		}
	}
}

// capabilityAllowed reports whether a role may exercise a capability under the
// current mode. A verified agent or machine is a trusted principal by default
// under every mode, so its authority no longer rides on the open test mode;
// role tables for people stay least-privilege in strict mode, and open mode
// still treats an anonymous local caller as the owner (the disabled broader
// auth path).
func (p AuthorizationPolicy) capabilityAllowed(role string, capability workspaceCapability) bool {
	if role == "agent" || role == "machine" {
		return agentCapabilities[capability]
	}
	if p.Open() {
		return true
	}
	return roleCapabilities[role][capability]
}

// approverAllowed reports whether a role may approve or create a grant. Open
// mode allows any principal; strict mode requires owner or admin.
func (p AuthorizationPolicy) approverAllowed(role string) bool {
	if p.Open() {
		return true
	}
	return role == "owner" || role == "admin"
}

// selfApprovalAllowed reports whether one principal may approve a request it
// raised. Separation of duties forbids this in strict mode; open mode, which
// exists to exercise the flow without a second party, permits it.
func (p AuthorizationPolicy) selfApprovalAllowed() bool { return p.Open() }

// parsePolicyMode validates a configured mode and rejects misspellings instead
// of silently selecting strict.
func parsePolicyMode(value string) (PolicyMode, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", string(PolicyModeStrict):
		return PolicyModeStrict, nil
	case string(PolicyModeOpen):
		return PolicyModeOpen, nil
	default:
		return "", fmt.Errorf("%s must be %q or %q", PolicyModeEnvironment, PolicyModeStrict, PolicyModeOpen)
	}
}

// policySettings is the on-disk shape of the runtime override. It is
// deliberately tiny so a human can edit it by hand in an emergency.
type policySettings struct {
	Mode PolicyMode `json:"mode"`
}

// PolicyStore owns the live policy. It resolves the effective mode from the
// settings override, then the environment, then the strict default, and it
// persists runtime changes so the operator can unlock the product from Settings
// without a restart.
type PolicyStore struct {
	mu             sync.RWMutex
	policy         AuthorizationPolicy
	source         string
	path           string
	baseline       AuthorizationPolicy
	baselineSource string
	// persist is false in test mode, where a settings write must stay in memory
	// rather than touch the host filesystem.
	persist bool
}

// newPolicyStore loads the initial policy from the environment and any existing
// settings override. It never fails boot on an invalid override: a malformed
// file is reported through the store so the health surface can show it, and the
// strict default keeps the product safe.
func newPolicyStore(reader envx.Reader) *PolicyStore {
	store := &PolicyStore{policy: AuthorizationPolicy{mode: PolicyModeStrict}, source: "default", persist: true}
	if raw := strings.TrimSpace(reader.Getenv(PolicyModeEnvironment)); raw != "" {
		if mode, err := parsePolicyMode(raw); err == nil {
			store.policy.mode = mode
			store.source = "environment"
		}
	}
	store.path = resolveAuthorizationSettingsPath(reader)
	seedProtectedSecrets(reader.Getenv(ProtectedSecretEnvironment))
	store.baseline, store.baselineSource = store.policy, store.source
	store.reloadFromDisk()
	return store
}

// Current returns a copy of the effective policy.
func (s *PolicyStore) Current() AuthorizationPolicy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.policy
}

// Source names where the effective mode came from.
func (s *PolicyStore) Source() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.source
}

// Path returns the settings file path, or "" when no override file is used.
func (s *PolicyStore) Path() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.path
}

// reloadFromDisk applies a settings override when the file exists and is valid.
// The file wins over the environment because it is the operator's most recent
// intent. A malformed file forces strict mode until repaired.
func (s *PolicyStore) reloadFromDisk() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reloadFromDiskLocked()
}

func (s *PolicyStore) reloadFromDiskLocked() {
	if s.path == "" {
		return
	}
	// Read the small settings file on each refresh. Editors may replace it
	// without advancing its timestamp. Never retain an old open override.
	contents, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		s.policy, s.source = s.baseline, s.baselineSource
		return
	}
	s.policy, s.source = AuthorizationPolicy{mode: PolicyModeStrict}, "invalid-settings"
	if err != nil {
		return
	}
	var settings policySettings
	if err := json.Unmarshal(contents, &settings); err != nil {
		return
	}
	mode, err := parsePolicyMode(string(settings.Mode))
	if err != nil {
		return
	}
	s.policy.mode = mode
	s.source = "settings"
}

// SetMode persists and activates a new mode. It returns the effective policy so
// the caller can confirm what took effect. persist is false for callers that
// must not touch the host filesystem, such as isolated test-mode requests.
func (s *PolicyStore) SetMode(mode PolicyMode, persist bool) (AuthorizationPolicy, error) {
	if mode != PolicyModeStrict && mode != PolicyModeOpen {
		return AuthorizationPolicy{}, fmt.Errorf("mode must be %q or %q", PolicyModeStrict, PolicyModeOpen)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.path != "" && s.persist && persist {
		if err := s.writeSettings(mode); err != nil {
			return s.policy, err
		}
	}
	s.policy.mode = mode
	s.source = "settings"
	return s.policy, nil
}

// Refresh re-reads the settings file so an out-of-band edit takes effect
// without a restart. It is cheap and safe to call on the request path.
func (s *PolicyStore) Refresh() { s.reloadFromDisk() }

// authorizationPolicy is the process-wide policy. It is configuration, like the
// logger and the database handle, and is created by main and by tests.
var authorizationPolicy = newPolicyStore(envx.OS{})

// resolveAuthorizationSettingsPath takes the default override path from the data
// directory that the lifecycle assigns, so the operator finds it where the rest of the data lives.
func resolveAuthorizationSettingsPath(reader envx.Reader) string {
	if configured := strings.TrimSpace(reader.Getenv(PolicySettingsEnvironment)); configured != "" {
		return configured
	}
	directory := strings.TrimSpace(reader.Getenv("SCENARIO_DATA_DIR"))
	if directory == "" {
		return ""
	}
	return filepath.Join(directory, "authorization.json")
}

func (s *PolicyStore) writeSettings(mode PolicyMode) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("prepare authorization settings directory: %w", err)
	}
	payload, err := json.MarshalIndent(policySettings{Mode: mode}, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(s.path), ".authorization-*")
	if err != nil {
		return fmt.Errorf("prepare authorization settings: %w", err)
	}
	defer os.Remove(file.Name())
	_, err = file.Write(append(payload, '\n'))
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(file.Name(), s.path)
	}
	if err != nil {
		return fmt.Errorf("write authorization settings: %w", err)
	}
	return nil
}
