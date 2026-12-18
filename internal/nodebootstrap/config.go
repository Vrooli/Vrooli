package nodebootstrap

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// joinConfigVersion is bumped when JoinConfig changes meaning. Unknown
// versions fail closed instead of silently applying stale intent.
const joinConfigVersion = 1

// JoinConfig is the durable, non-secret intent of a node join. It records the
// choices that define the node's relationship to the control plane and its
// host posture so `vrooli node join` can be re-run without repeating flags and
// `vrooli node status` can report exact remediation commands.
//
// Secrets (pairing codes, credential passphrases) are deliberately excluded.
// Source identity (revision, source directory, checkout) is also excluded so a
// bare re-run converges the currently installed release/tree instead of
// pinning an old ship.
type JoinConfig struct {
	Version              int    `json:"version"`
	ControlPlaneURL      string `json:"control_plane_url,omitempty"`
	NodeName             string `json:"node_name,omitempty"`
	RepoURL              string `json:"repo_url,omitempty"`
	WorkDir              string `json:"work_dir,omitempty"`
	ServiceUser          string `json:"service_user,omitempty"`
	ProvisionServiceUser string `json:"provision_service_user,omitempty"`
	ProvisionSocket      string `json:"provision_socket,omitempty"`
	ProvisionHelper      string `json:"provision_helper,omitempty"`
	Capabilities         string `json:"capabilities,omitempty"`
	PresenceOnly         string `json:"presence_only,omitempty"`
	SetupProfile         string `json:"setup_profile,omitempty"`
	SetupEnvironment     string `json:"setup_environment,omitempty"`
	SetupResources       string `json:"setup_resources,omitempty"`
	SetupScenarios       string `json:"setup_scenarios,omitempty"`
	IncludeOptional      bool   `json:"include_optional,omitempty"`
	VerifyTimeout        int    `json:"verify_timeout,omitempty"`
}

// JoinConfigPath is the canonical saved join-intent location inside the agent
// state directory. It lives beside node_id and control_plane.pub because all
// three describe one node identity/relationship.
func JoinConfigPath(stateDir string) string {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return ""
	}
	return filepath.Join(stateDir, "join-config.json")
}

// LoadJoinConfig reads saved join intent. A missing file is not an error; ok is
// false. Corrupt or unsupported files are errors so operators see the fault.
func LoadJoinConfig(stateDir string) (JoinConfig, bool, error) {
	stateDir = strings.TrimSpace(stateDir)
	if stateDir == "" {
		return JoinConfig{}, false, nil
	}
	path := JoinConfigPath(stateDir)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return JoinConfig{}, false, nil
		}
		return JoinConfig{}, false, fmt.Errorf("read %s: %w", path, err)
	}
	var cfg JoinConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return JoinConfig{}, false, fmt.Errorf("decode %s: %w", path, err)
	}
	if cfg.Version != joinConfigVersion {
		return JoinConfig{}, false, fmt.Errorf("decode %s: unsupported join config version %d (expected %d)", path, cfg.Version, joinConfigVersion)
	}
	return cfg.normalize(), true, nil
}

func (cfg JoinConfig) normalize() JoinConfig {
	cfg.ControlPlaneURL = strings.TrimSpace(cfg.ControlPlaneURL)
	cfg.NodeName = strings.TrimSpace(cfg.NodeName)
	cfg.RepoURL = strings.TrimSpace(cfg.RepoURL)
	cfg.WorkDir = strings.TrimSpace(cfg.WorkDir)
	cfg.ServiceUser = strings.TrimSpace(cfg.ServiceUser)
	cfg.ProvisionServiceUser = strings.TrimSpace(cfg.ProvisionServiceUser)
	cfg.ProvisionSocket = strings.TrimSpace(cfg.ProvisionSocket)
	cfg.ProvisionHelper = strings.TrimSpace(cfg.ProvisionHelper)
	cfg.Capabilities = strings.TrimSpace(cfg.Capabilities)
	cfg.PresenceOnly = strings.TrimSpace(cfg.PresenceOnly)
	cfg.SetupProfile = strings.TrimSpace(cfg.SetupProfile)
	cfg.SetupEnvironment = strings.TrimSpace(cfg.SetupEnvironment)
	cfg.SetupResources = strings.TrimSpace(cfg.SetupResources)
	cfg.SetupScenarios = strings.TrimSpace(cfg.SetupScenarios)
	return cfg
}

// applyJoinConfig fills only options the operator did not explicitly name.
// Explicit flags and environment variables always win, so the saved intent is a
// resume convenience rather than a hidden override.
func applyJoinConfig(opts *Options, cfg JoinConfig) {
	cfg = cfg.normalize()
	setIfUnspecified := func(key string, dst *string, value string) {
		if !opts.explicit[key] && strings.TrimSpace(value) != "" {
			*dst = value
		}
	}
	setIfUnspecified("control_plane_url", &opts.ControlPlaneURL, cfg.ControlPlaneURL)
	setIfUnspecified("node_name", &opts.NodeName, cfg.NodeName)
	setIfUnspecified("repo_url", &opts.RepoURL, cfg.RepoURL)
	setIfUnspecified("work_dir", &opts.WorkDir, cfg.WorkDir)
	setIfUnspecified("service_user", &opts.ServiceUser, cfg.ServiceUser)
	setIfUnspecified("provision_service_user", &opts.ProvisionServiceUser, cfg.ProvisionServiceUser)
	setIfUnspecified("provision_socket", &opts.ProvisionSocket, cfg.ProvisionSocket)
	setIfUnspecified("provision_helper", &opts.ProvisionHelper, cfg.ProvisionHelper)
	setIfUnspecified("capabilities", &opts.Capabilities, cfg.Capabilities)
	setIfUnspecified("presence_only", &opts.PresenceOnly, cfg.PresenceOnly)
	setIfUnspecified("setup_profile", &opts.SetupProfile, cfg.SetupProfile)
	// A profile is a complete posture, not a base for stale per-field overrides.
	// When the operator names a profile for this run, saved selectors from an
	// earlier posture must not leak into the new setup invocation.
	if !opts.explicit["setup_profile"] {
		setIfUnspecified("setup_environment", &opts.SetupEnvironment, cfg.SetupEnvironment)
		setIfUnspecified("setup_resources", &opts.SetupResources, cfg.SetupResources)
		setIfUnspecified("setup_scenarios", &opts.SetupScenarios, cfg.SetupScenarios)
		if cfg.IncludeOptional && !opts.explicit["include_optional"] {
			opts.IncludeOptional = true
		}
	}
	if cfg.VerifyTimeout > 0 && !opts.explicit["verify_timeout"] {
		opts.VerifyTimeout = cfg.VerifyTimeout
	}
}

func (opts Options) joinConfig() JoinConfig {
	return JoinConfig{
		Version:              joinConfigVersion,
		ControlPlaneURL:      strings.TrimSpace(opts.ControlPlaneURL),
		NodeName:             strings.TrimSpace(opts.NodeName),
		RepoURL:              strings.TrimSpace(opts.RepoURL),
		WorkDir:              strings.TrimSpace(opts.WorkDir),
		ServiceUser:          strings.TrimSpace(opts.ServiceUser),
		ProvisionServiceUser: strings.TrimSpace(opts.ProvisionServiceUser),
		ProvisionSocket:      strings.TrimSpace(opts.ProvisionSocket),
		ProvisionHelper:      strings.TrimSpace(opts.ProvisionHelper),
		Capabilities:         strings.TrimSpace(opts.Capabilities),
		PresenceOnly:         strings.TrimSpace(opts.PresenceOnly),
		SetupProfile:         strings.TrimSpace(opts.SetupProfile),
		SetupEnvironment:     strings.TrimSpace(opts.SetupEnvironment),
		SetupResources:       strings.TrimSpace(opts.SetupResources),
		SetupScenarios:       strings.TrimSpace(opts.SetupScenarios),
		IncludeOptional:      opts.IncludeOptional,
		VerifyTimeout:        opts.VerifyTimeout,
	}
}

func (e *Engine) persistJoinConfig() {
	if e.stateDir == "" {
		return
	}
	// Create the durable state directory before staging the join config so the
	// persistence path uses its private mode from the first write. WriteFileAtomic
	// creates missing parents as 0755; setup later repairs ownership/mode, but a
	// fresh node should never expose credential state in the meantime.
	if err := os.MkdirAll(e.stateDir, 0o700); err != nil {
		e.logf("    warning: could not create state directory %s: %v", e.stateDir, err)
		return
	}
	if e.goos != platformWindows {
		if info, statErr := os.Stat(e.stateDir); statErr == nil && info.IsDir() && info.Mode().Perm()&0o077 != 0 {
			if chmodErr := os.Chmod(e.stateDir, 0o700); chmodErr != nil {
				e.logf("    warning: could not restrict state directory %s to owner-only: %v", e.stateDir, chmodErr)
			}
		}
	}
	encoded, err := json.MarshalIndent(e.opts.joinConfig(), "", "  ")
	if err != nil {
		e.logf("    warning: could not encode saved join config: %v", err)
		return
	}
	if err := writeFile(JoinConfigPath(e.stateDir), string(encoded)+"\n", 0o600); err != nil {
		e.logf("    warning: could not save join config at %s: %v", JoinConfigPath(e.stateDir), err)
	}
}
