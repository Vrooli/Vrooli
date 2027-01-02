// Package mcpcatalog owns the portable, non-secret MCP catalog consumed by
// Vrooli management and launch surfaces. Harness-specific configuration is a
// projection of this model, never a second desired-state store.
package mcpcatalog

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

//go:embed builtin.json
var builtinJSON []byte

const SchemaVersion = 1

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
var sensitiveName = regexp.MustCompile(`(?i)(token|secret|password|api[_-]?key|credential|authorization)`)
var envReference = regexp.MustCompile(`^\$\{[A-Z_][A-Z0-9_]*\}$`)
var envTemplateReference = regexp.MustCompile(`\$\{[A-Z_][A-Z0-9_]*\}`)
var secretAssignment = regexp.MustCompile(`(?i)(token|secret|password|api[_-]?key|credential|authorization)\s*[:=]`)
var secretFlag = regexp.MustCompile(`(?i)^--?(token|secret|password|api[-_]?key|credential|authorization)$`)
var envName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

// Catalog is the versioned desired state. Built-ins are defaults; a local
// entry with the same ID intentionally overrides its non-secret definition.
type Catalog struct {
	SchemaVersion int      `json:"schema_version"`
	Servers       []Server `json:"servers"`
}

type catalogOverlay struct {
	SchemaVersion    int             `json:"schema_version"`
	Servers          []Server        `json:"servers,omitempty"`
	EnabledOverrides map[string]bool `json:"enabled_overrides,omitempty"`
}

type Server struct {
	ID          string            `json:"id"`
	Name        string            `json:"name,omitempty"`
	Description string            `json:"description"`
	SourceName  string            `json:"source_name,omitempty"`
	SourceURL   string            `json:"source_url,omitempty"`
	Transport   string            `json:"transport"`
	Command     string            `json:"command,omitempty"`
	Args        []string          `json:"args,omitempty"`
	URL         string            `json:"url,omitempty"`
	Env         map[string]string `json:"env,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`
	// Enabled makes the server eligible for explicit per-run selection; it does
	// not load the MCP into every harness by default.
	Enabled      bool   `json:"enabled"`
	Version      string `json:"version,omitempty"`
	Package      string `json:"package,omitempty"`
	PackageURL   string `json:"package_url,omitempty"`
	UpdateSource string `json:"update_source,omitempty"`
	ReadOnly     bool   `json:"read_only"`
	// AllowPublicCalls explicitly opts an unchanged, keyless HTTP built-in into
	// the Integration Hub's one-shot public tool-call surface. Zero value denies.
	AllowPublicCalls bool     `json:"allow_public_calls,omitempty"`
	Auth             Auth     `json:"auth,omitempty"`
	Adapters         []string `json:"adapters,omitempty"`
	// ExcludedTools participate in inventory drift checks but are never exposed.
	ExcludedTools []string `json:"excluded_tools,omitempty"`
	ExpectedTools []string `json:"expected_tools,omitempty"`
	// AgentTools is an explicit account bridge grant independent of discovery.
	AgentTools      []string `json:"agent_tools,omitempty"`
	curatedEndpoint bool
}

type Auth struct {
	Required bool   `json:"required,omitempty"`
	Method   string `json:"method,omitempty"`
	// ManagedBy identifies an external MCP host that owns the OAuth flow.
	// The catalog can describe this state, but cannot inspect that host's token.
	ManagedBy       string                `json:"managed_by,omitempty"`
	Status          string                `json:"status,omitempty"`
	NextStep        string                `json:"next_step,omitempty"`
	CredentialFiles []CredentialFileProbe `json:"credential_files,omitempty"`
}

// CredentialFileProbe locates a credential file without reading its contents.
// ConfigRelative is resolved under the platform user config directory and is
// used when Environment is unset or empty. Environment, when set, is expected
// to contain the credential file path.
type CredentialFileProbe struct {
	Environment    string `json:"environment,omitempty"`
	ConfigRelative string `json:"config_relative,omitempty"`
}

type EntryStatus struct {
	Server            Server     `json:"server"`
	Availability      string     `json:"availability"`
	LauncherAvailable *bool      `json:"launcher_available,omitempty"`
	Health            string     `json:"health"`
	AuthState         string     `json:"auth_state,omitempty"`
	ProbeState        string     `json:"probe_state"`
	LastProbeAt       *time.Time `json:"last_probe_at,omitempty"`
	ProbeProtocol     string     `json:"probe_protocol,omitempty"`
	ProbeToolCount    *int       `json:"probe_tool_count,omitempty"`
	ProbeToolSurface  string     `json:"probe_tool_surface,omitempty"`
	UnexpectedTools   []string   `json:"unexpected_tools,omitempty"`
	MissingTools      []string   `json:"missing_tools,omitempty"`
	UpdateState       string     `json:"update_state,omitempty"`
	LatestVersion     string     `json:"latest_version,omitempty"`
	LastUpdateCheckAt *time.Time `json:"last_update_check_at,omitempty"`
	Attention         []string   `json:"attention,omitempty"`
}

// Redacted returns a presentation copy with potentially sensitive configuration
// values removed. Launch renderers continue to use the original definition.
func (s Server) Redacted() Server {
	copy := s
	if len(s.Args) > 0 {
		copy.Args = []string{"<redacted arguments>"}
	}
	if len(s.Env) > 0 {
		copy.Env = make(map[string]string, len(s.Env))
		for key := range s.Env {
			copy.Env[key] = "<redacted>"
		}
	}
	if len(s.Headers) > 0 {
		copy.Headers = make(map[string]string, len(s.Headers))
		for key := range s.Headers {
			copy.Headers[key] = "<redacted>"
		}
	}
	if s.URL != "" && !s.curatedEndpoint {
		parsed, err := url.Parse(s.URL)
		if err == nil {
			copy.URL = parsed.Scheme + "://" + parsed.Host
		}
	}
	return copy
}

// DefaultConfigPath returns the operator-local overlay path. It never contains
// credentials; secret values are resolved by the provider process at runtime.
func DefaultConfigPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config directory: %w", err)
	}
	return filepath.Join(dir, "vrooli", "mcp", "servers.json"), nil
}

// Load returns built-in definitions merged with an optional operator overlay.
func Load(path string) (Catalog, error) {
	var catalog Catalog
	if err := decodeStrict(builtinJSON, &catalog); err != nil {
		return Catalog{}, fmt.Errorf("decode built-in MCP catalog: %w", err)
	}
	for i := range catalog.Servers {
		catalog.Servers[i].curatedEndpoint = true
	}
	if strings.TrimSpace(path) != "" {
		data, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return Catalog{}, fmt.Errorf("read MCP overlay %q: %w", path, err)
		}
		if err == nil {
			var overlay catalogOverlay
			if err := decodeStrict(data, &overlay); err != nil {
				return Catalog{}, fmt.Errorf("decode MCP overlay %q: %w", path, err)
			}
			if err := (Catalog{SchemaVersion: overlay.SchemaVersion, Servers: overlay.Servers}).Validate(); err != nil {
				return Catalog{}, err
			}
			merged := make(map[string]Server, len(catalog.Servers)+len(overlay.Servers))
			for _, server := range catalog.Servers {
				merged[server.ID] = server
			}
			for _, server := range overlay.Servers {
				merged[server.ID] = server
			}
			for id, enabled := range overlay.EnabledOverrides {
				if !idPattern.MatchString(id) {
					return Catalog{}, fmt.Errorf("MCP overlay has invalid enabled override ID %q", id)
				}
				server, exists := merged[id]
				if !exists {
					return Catalog{}, fmt.Errorf("MCP overlay enabled override references unknown server %q", id)
				}
				server.Enabled = enabled
				merged[id] = server
			}
			catalog.Servers = catalog.Servers[:0]
			for _, server := range merged {
				catalog.Servers = append(catalog.Servers, server)
			}
		}
	}
	if err := catalog.Validate(); err != nil {
		return Catalog{}, err
	}
	sort.Slice(catalog.Servers, func(i, j int) bool { return catalog.Servers[i].ID < catalog.Servers[j].ID })
	return catalog, nil
}

func decodeStrict(data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return fmt.Errorf("read trailing JSON: %w", err)
	}
	return nil
}

func (c Catalog) Validate() error {
	if c.SchemaVersion != SchemaVersion {
		return fmt.Errorf("unsupported MCP catalog schema_version %d (supported: %d)", c.SchemaVersion, SchemaVersion)
	}
	seen := map[string]bool{}
	for _, server := range c.Servers {
		if !idPattern.MatchString(server.ID) {
			return fmt.Errorf("MCP server ID %q must match %s", server.ID, idPattern)
		}
		if seen[server.ID] {
			return fmt.Errorf("duplicate MCP server ID %q", server.ID)
		}
		seen[server.ID] = true
		if strings.TrimSpace(server.Description) == "" {
			return fmt.Errorf("MCP server %q requires a description", server.ID)
		}
		if server.Name != "" && (strings.TrimSpace(server.Name) != server.Name || len(server.Name) > 120 || strings.ContainsAny(server.Name, "\x00\r\n")) {
			return fmt.Errorf("MCP server %q has an invalid display name", server.ID)
		}
		if server.SourceName != "" && (strings.TrimSpace(server.SourceName) != server.SourceName || len(server.SourceName) > 160 || strings.ContainsAny(server.SourceName, "\x00\r\n")) {
			return fmt.Errorf("MCP server %q has an invalid source name", server.ID)
		}
		if server.SourceURL != "" && !validHTTPSLink(server.SourceURL) {
			return fmt.Errorf("MCP server %q requires an HTTPS source URL", server.ID)
		}
		switch server.Transport {
		case "stdio":
			if strings.TrimSpace(server.Command) == "" || server.URL != "" {
				return fmt.Errorf("MCP server %q stdio transport requires command and forbids url", server.ID)
			}
			if err := validateArguments(server.ID, server.Args); err != nil {
				return err
			}
		case "http":
			if strings.TrimSpace(server.URL) == "" || server.Command != "" || len(server.Args) != 0 {
				return fmt.Errorf("MCP server %q http transport requires url and forbids command/args", server.ID)
			}
			parsed, err := url.Parse(server.URL)
			if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.User != nil {
				return fmt.Errorf("MCP server %q requires an absolute HTTPS URL without embedded credentials", server.ID)
			}
			if parsed.Scheme == "http" && parsed.Hostname() != "localhost" && parsed.Hostname() != "127.0.0.1" && parsed.Hostname() != "::1" {
				return fmt.Errorf("MCP server %q must use HTTPS for non-local HTTP transport", server.ID)
			}
			for key, values := range parsed.Query() {
				if sensitiveName.MatchString(key) {
					for _, value := range values {
						if !envReference.MatchString(value) {
							return fmt.Errorf("MCP server %q URL must reference sensitive query values through environment variables", server.ID)
						}
					}
				}
			}
		default:
			return fmt.Errorf("MCP server %q transport must be stdio or http", server.ID)
		}
		for key, value := range server.Env {
			if !envName.MatchString(key) || strings.ContainsAny(value, "\x00\r\n") {
				return fmt.Errorf("MCP server %q has invalid environment entry %q", server.ID, key)
			}
			if sensitiveName.MatchString(key) && !envReference.MatchString(value) {
				return fmt.Errorf("MCP server %q must reference secret environment values, not store them", server.ID)
			}
		}
		for key, value := range server.Headers {
			if strings.TrimSpace(key) == "" || strings.ContainsAny(key+value, "\x00\r\n") {
				return fmt.Errorf("MCP server %q has invalid HTTP header %q", server.ID, key)
			}
			if sensitiveName.MatchString(key) && !envTemplateReference.MatchString(value) {
				return fmt.Errorf("MCP server %q must reference secret header values through environment variables", server.ID)
			}
		}
		for _, adapter := range server.Adapters {
			if adapter != "claude" && adapter != "codex" && adapter != "opencode" {
				return fmt.Errorf("MCP server %q names unsupported adapter %q", server.ID, adapter)
			}
		}
		if len(server.ExcludedTools) > 0 && (!server.AllowPublicCalls || server.Transport != "http" || len(server.ExpectedTools) == 0 || server.Auth.Required || len(server.Headers) > 0) {
			return fmt.Errorf("MCP server %q requires a public HTTP tool selection", server.ID)
		}
		if len(server.inventory()) > maxExpectedTools {
			return fmt.Errorf("MCP server %q expected tool list exceeds %d entries", server.ID, maxExpectedTools)
		}
		toolNames := map[string]bool{}
		for _, name := range server.inventory() {
			if strings.TrimSpace(name) != name || name == "" || len(name) > maxToolNameBytes || strings.ContainsAny(name, "\x00\r\n") {
				return fmt.Errorf("MCP server %q has invalid expected tool name %q", server.ID, name)
			}
			if toolNames[name] {
				return fmt.Errorf("MCP server %q has duplicate expected tool name %q", server.ID, name)
			}
			toolNames[name] = true
		}
		if len(server.AgentTools) > 0 && !server.accountBridge() {
			return fmt.Errorf("MCP server %q requires an account bridge for agent_tools", server.ID)
		}
		for _, name := range server.AgentTools {
			if !toolNames[name] {
				return fmt.Errorf("MCP server %q has duplicate or unexpected agent tool %q", server.ID, name)
			}
			delete(toolNames, name)
		}
		for _, probe := range server.Auth.CredentialFiles {
			if probe.Environment == "" && probe.ConfigRelative == "" {
				return fmt.Errorf("MCP server %q has an empty credential file probe", server.ID)
			}
			if probe.Environment != "" && !envName.MatchString(probe.Environment) {
				return fmt.Errorf("MCP server %q has an invalid credential path environment name", server.ID)
			}
			if probe.ConfigRelative != "" {
				clean := filepath.Clean(probe.ConfigRelative)
				if filepath.IsAbs(probe.ConfigRelative) || clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
					return fmt.Errorf("MCP server %q credential config path must be relative to the user config directory", server.ID)
				}
			}
		}
	}
	return nil
}

func validHTTPSLink(raw string) bool {
	parsed, err := url.ParseRequestURI(raw)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" && parsed.User == nil && parsed.Port() == ""
}

func validateArguments(serverID string, args []string) error {
	for i, arg := range args {
		if match := secretAssignment.FindStringIndex(arg); match != nil {
			value := strings.TrimSpace(arg[match[1]:])
			if !envReference.MatchString(value) {
				return fmt.Errorf("MCP server %q must reference credential values through environment variables instead of embedding them in arguments", serverID)
			}
		}
		if secretFlag.MatchString(arg) && i+1 < len(args) && !envReference.MatchString(args[i+1]) {
			return fmt.Errorf("MCP server %q must reference credential values through environment variables instead of embedding them in arguments", serverID)
		}
	}
	return nil
}

func (c Catalog) Lookup(id string) (Server, bool) {
	for _, server := range c.Servers {
		if server.ID == id {
			return server, true
		}
	}
	return Server{}, false
}

// Select resolves an explicit ordered allowlist against desired state.
func (c Catalog) Select(ids []string) ([]Server, error) {
	selected := make([]Server, 0, len(ids))
	seen := map[string]bool{}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			return nil, fmt.Errorf("MCP selection contains an empty or duplicate server ID %q", id)
		}
		seen[id] = true
		server, ok := c.Lookup(id)
		if !ok {
			return nil, fmt.Errorf("MCP server %q is not in the shared catalog", id)
		}
		if !server.Enabled {
			return nil, fmt.Errorf("MCP server %q is disabled in the shared catalog", id)
		}
		selected = append(selected, server)
	}
	return selected, nil
}

// Digest binds an admitted run to the exact selected non-secret definitions.
func Digest(servers []Server) (string, error) {
	copy := append([]Server(nil), servers...)
	sort.Slice(copy, func(i, j int) bool { return copy[i].ID < copy[j].ID })
	data, err := json.Marshal(copy)
	if err != nil {
		return "", fmt.Errorf("encode selected MCP definitions: %w", err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

// DecodeServer strictly decodes and validates one portable server definition.
func DecodeServer(data []byte) (Server, error) {
	var server Server
	if err := decodeStrict(data, &server); err != nil {
		return Server{}, fmt.Errorf("decode MCP server definition: %w", err)
	}
	if err := (Catalog{SchemaVersion: SchemaVersion, Servers: []Server{server}}).Validate(); err != nil {
		return Server{}, err
	}
	return server, nil
}

// Status is intentionally local and side-effect free: it resolves commands,
// checks configured credential-file presence without reading file contents,
// and reports declared authentication requirements. It does not connect to a
// provider or start an MCP process.
func (c Catalog) Status(lookPath func(string) (string, error)) []EntryStatus {
	if lookPath == nil {
		lookPath = func(name string) (string, error) { return name, nil }
	}
	result := make([]EntryStatus, 0, len(c.Servers))
	for _, server := range c.Servers {
		entry := EntryStatus{Server: server.Redacted(), Availability: "configured_unchecked", Health: "not_probed", ProbeState: "not_probed"}
		if !server.Enabled {
			entry.Availability = "disabled"
		} else if server.Transport == "stdio" {
			if _, err := lookPath(server.Command); err != nil {
				available := false
				entry.LauncherAvailable = &available
				entry.Availability = "launcher_missing"
				entry.Attention = append(entry.Attention, fmt.Sprintf("Install or expose %q on PATH", filepath.Base(server.Command)))
			} else {
				available := true
				entry.LauncherAvailable = &available
				entry.Availability = "launcher_available"
			}
		}
		if server.Enabled && server.Auth.Required {
			if server.Auth.ManagedBy != "" {
				entry.AuthState = "host_managed_unverified"
			} else {
				entry.AuthState = credentialState(server.Auth.CredentialFiles, server.Env)
			}
			switch entry.AuthState {
			case "host_managed_unverified":
				entry.Attention = append(entry.Attention, "Authentication is managed by the configured MCP host; token state and provider access cannot be verified here")
			case "credential_missing":
				if server.Auth.NextStep != "" {
					entry.Attention = append(entry.Attention, server.Auth.NextStep)
				}
			case "credential_present_unverified":
				entry.Attention = append(entry.Attention, "Credential file is present; validity, granted scopes, and provider authorization are unverified")
			case "credential_permissions_insecure":
				entry.Attention = append(entry.Attention, "Credential file permissions allow group or other access; restrict the file to the current user")
			default:
				if server.Auth.NextStep != "" {
					entry.Attention = append(entry.Attention, server.Auth.NextStep)
				}
			}
		}
		if server.Enabled && server.Package != "" && server.Version != "" {
			entry.UpdateState = "not_checked"
			entry.Attention = append(entry.Attention, "Check whether a newer package version is available")
		}
		result = append(result, entry)
	}
	return result
}

func credentialState(probes []CredentialFileProbe, configuredEnv map[string]string) string {
	if len(probes) == 0 {
		return "not_probed"
	}
	for _, probe := range probes {
		if path, configured := configuredCredentialPath(probe.Environment, configuredEnv); configured {
			return credentialFileState(path)
		}
		if probe.ConfigRelative != "" {
			configDir, err := os.UserConfigDir()
			if err != nil {
				continue
			}
			state := credentialFileState(filepath.Join(configDir, probe.ConfigRelative))
			if state != "credential_missing" {
				return state
			}
		}
	}
	return "credential_missing"
}

func configuredCredentialPath(environment string, configuredEnv map[string]string) (string, bool) {
	if environment == "" {
		return "", false
	}
	raw, ok := configuredEnv[environment]
	if !ok {
		raw = os.Getenv(environment)
	}
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", false
	}
	// Match open-gsc-mcp path expansion. Never inspect a path relative to
	// the caller's working directory or fall back past a broken override.
	if strings.HasPrefix(raw, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", true
		}
		raw = filepath.Join(home, raw[2:])
	}
	unresolved := false
	path := os.Expand(raw, func(key string) string {
		value, exists := os.LookupEnv(key)
		if !exists {
			unresolved = true
		}
		return value
	})
	if unresolved || !filepath.IsAbs(path) {
		return "", true
	}
	return path, true
}

func credentialFileState(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "credential_missing"
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
		return "credential_permissions_insecure"
	}
	return "credential_present_unverified"
}

// SaveOverlay atomically writes the operator overlay with private permissions.
func SaveOverlay(path string, catalog Catalog) error {
	if err := catalog.Validate(); err != nil {
		return err
	}
	builtins, err := Load("")
	if err != nil {
		return err
	}
	overlay := catalogOverlay{SchemaVersion: SchemaVersion}
	for _, server := range catalog.Servers {
		builtin, isBuiltin := builtins.Lookup(server.ID)
		if !isBuiltin {
			overlay.Servers = append(overlay.Servers, server)
			continue
		}
		if equalExceptEnabled(server, builtin) {
			if server.Enabled != builtin.Enabled {
				if overlay.EnabledOverrides == nil {
					overlay.EnabledOverrides = map[string]bool{}
				}
				overlay.EnabledOverrides[server.ID] = server.Enabled
			}
			continue
		}
		overlay.Servers = append(overlay.Servers, server)
	}
	sort.Slice(overlay.Servers, func(i, j int) bool { return overlay.Servers[i].ID < overlay.Servers[j].ID })
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create MCP config directory: %w", err)
	}
	data, err := json.MarshalIndent(overlay, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	file, err := os.CreateTemp(filepath.Dir(path), ".servers-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if _, err := file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := os.Rename(file.Name(), path); err != nil {
		return err
	}
	return nil
}

// RemoveCustomOverlay removes one operator-defined server. Built-ins remain
// stable catalog entries and can be made ineligible with enable/disable.
func RemoveCustomOverlay(path, serverID string) error {
	if !idPattern.MatchString(serverID) {
		return fmt.Errorf("invalid MCP server ID %q", serverID)
	}
	builtins, err := Load("")
	if err != nil {
		return err
	}
	if _, exists := builtins.Lookup(serverID); exists {
		return fmt.Errorf("built-in MCP server %q cannot be removed; disable it instead", serverID)
	}
	catalog, err := Load(path)
	if err != nil {
		return err
	}
	if _, exists := catalog.Lookup(serverID); !exists {
		return fmt.Errorf("custom MCP server %q is not in the shared catalog", serverID)
	}
	filtered := catalog.Servers[:0]
	for _, server := range catalog.Servers {
		if server.ID != serverID {
			filtered = append(filtered, server)
		}
	}
	catalog.Servers = filtered
	return SaveOverlay(path, catalog)
}

func equalExceptEnabled(left, right Server) bool {
	left.Enabled = false
	right.Enabled = false
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}
