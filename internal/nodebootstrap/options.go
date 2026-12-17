// Package nodebootstrap owns the cross-platform Vrooli Bridge node bootstrap:
// it converges a machine from a source tree or release bundle to a paired,
// ONLINE, auto-starting node agent. Both the POSIX and PowerShell entrypoints
// are thin acquisition shims around `vrooli node join`, so Linux, macOS, and
// Windows share one orchestration state machine, marker grammar, and exit-code
// contract.
package nodebootstrap

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	platformgo "github.com/vrooli/platform-go"
)

// Bootstrap exit codes form the durable transport contract consumed by Bridge
// onboarding. Keep them stable: the control plane classifies failures from
// these codes rather than parsing prose.
const (
	ExitUsage       = 2
	ExitUnsupported = 3
	ExitPairing     = 4
)

// DefaultRepoURL is the canonical Vrooli source remote for pinned onboarding.
const DefaultRepoURL = "https://github.com/Vrooli/Vrooli.git"

// ErrHelp indicates a usage/help request rather than a configuration error.
var ErrHelp = errors.New("help requested")

// Options is the complete node bootstrap configuration. Flag names, environment
// defaults, and validation mirror the historical bootstrap.sh/bootstrap.ps1
// surface so the Bridge API and existing operators keep working unchanged.
type Options struct {
	ControlPlaneURL      string
	NodeName             string
	RepoURL              string
	Revision             string
	CheckoutDir          string
	SourceDir            string
	SourceDigest         string
	StateDir             string
	WorkDir              string
	ServiceUser          string
	ProvisionServiceUser string
	ProvisionSocket      string
	ProvisionHelper      string // "auto" or "off"
	GitBaseBranch        string
	Capabilities         string
	PresenceOnly         string // "true" or "false"
	VerifyTimeout        int

	SetupProfile     string
	SetupEnvironment string
	SetupResources   string
	SetupScenarios   string
	IncludeOptional  bool

	CredentialPassphraseStdin bool
	ReconcilePairing          bool
	SkipPrereqs               bool
	SkipSetup                 bool
	ForceSetup                bool

	VrooliBin string
	AgentBin  string
	BridgeCLI string

	// CheckoutExplicit records whether the operator named a checkout directory
	// (flag or env). Release bundle source discovery must not override it.
	CheckoutExplicit bool
}

// ParseEnv abstracts environment lookup so tests can supply a deterministic
// environment without touching the process.
type ParseEnv struct {
	Getenv   func(string) string
	Home     string
	Hostname string
	UserName string
	GOOS     string
}

// UsageText documents the canonical bootstrap flag surface.
func UsageText() string {
	return `Usage: vrooli node join --control-plane-url URL [options]
       BRIDGE_PAIRING_CODE=<code> vrooli node join --control-plane-url URL ...

Required:
  --control-plane-url URL   Control-plane base URL to pair and dial out to.
                            (env BRIDGE_CONTROL_PLANE_URL)
  $BRIDGE_PAIRING_CODE      Optional single-use pairing code (env ONLY, never a
                            flag, so it cannot leak via ps). Without it the node
                            requests pairing and waits for owner approval on the
                            control plane. Not needed once paired.

Options:
  --node-name NAME          Fleet label for this node.        (BRIDGE_NODE_NAME; default: hostname)
  --repo-url URL            Source repo to clone.             (BRIDGE_REPO_URL)
  --revision REV            Git commit/branch/tag to pin.     (BRIDGE_REVISION)
  --checkout-dir DIR        Where the node's checkout lives.  (BRIDGE_CHECKOUT_DIR; default: $HOME/Vrooli)
  --source-dir DIR          Verify a pre-synced working tree instead of cloning.
  --source-digest DIGEST    Content digest of the pre-synced tree.
  --state-dir DIR           Agent credential/state dir.       (BRIDGE_AGENT_STATE_DIR)
  --work-dir DIR            Dir the agent runs jobs in.       (BRIDGE_WORK_DIR; default: checkout)
  --service-user USER       OS principal the service runs as. (BRIDGE_SERVICE_USER)
  --provision-service-user USER
                            Separate OS principal for privileged provisioning.
  --provision-socket PATH   Local IPC endpoint for provisioning.
  --no-provision-helper     Do not install the provisioning helper.
  --git-base-branch BRANCH  Fallback branch for a working-tree git base.
  --capabilities LIST       Comma-separated verb namespaces.  (BRIDGE_CAPABILITIES)
  --presence-only BOOL      Hold presence only; reject jobs/provisioning. (default: true)
  --verify-timeout SECONDS  Dial-out verification budget.     (BRIDGE_VERIFY_TIMEOUT; default: 120)

Setup profile:
  --setup-profile NAME      Canonical setup profile (development|production|minimal;
                            presence/bridge-node/managed-connection alias minimal).
  --setup-environment ENV   development|production|minimal.
  --setup-resources SEL     enabled|none|<comma-list>.
  --setup-scenarios SEL     none|all|<comma-list>.
  --include-optional        Also apply optional host safeguards.
  --credential-passphrase-stdin
                            Read one credential-store passphrase from stdin.
  --reconcile-pairing       Redeem supplied code even when local pairing state exists.

Shortcuts:
  --skip-prereqs            Assume git/curl are present.
  --skip-setup              Skip node setup (pairing/online/auto-start still work).
  --force-setup             Run setup even if its revision sentinel exists.
  --vrooli-bin PATH         Use a prebuilt Vrooli CLI for setup (with PATH.fp).
  --agent-bin PATH          Use a prebuilt node-agent instead of building it.
  --bridge-cli PATH         Use a prebuilt vrooli-bridge CLI instead of building it.

  -h, --help                Show this help.
`
}

// ParseOptions parses bootstrap flags and applies environment defaults. The
// returned error wraps ErrHelp for -h/--help; other errors are usage errors
// (exit 2).
func ParseOptions(args []string, env ParseEnv) (Options, error) {
	getenv := env.Getenv
	if getenv == nil {
		getenv = func(string) string { return "" }
	}
	goos := strings.TrimSpace(env.GOOS)
	if goos == "" {
		goos = runtime.GOOS
	}
	home := env.Home
	hostname := env.Hostname
	if hostname == "" {
		hostname = "unknown"
	}

	opts := Options{
		ControlPlaneURL:      strings.TrimSpace(getenv("BRIDGE_CONTROL_PLANE_URL")),
		NodeName:             strings.TrimSpace(getenv("BRIDGE_NODE_NAME")),
		RepoURL:              envOr(getenv, "BRIDGE_REPO_URL", DefaultRepoURL),
		Revision:             strings.TrimSpace(getenv("BRIDGE_REVISION")),
		CheckoutDir:          strings.TrimSpace(getenv("BRIDGE_CHECKOUT_DIR")),
		SourceDir:            strings.TrimSpace(getenv("BRIDGE_SOURCE_DIR")),
		SourceDigest:         strings.TrimSpace(getenv("BRIDGE_SOURCE_DIGEST")),
		StateDir:             strings.TrimSpace(getenv("BRIDGE_AGENT_STATE_DIR")),
		WorkDir:              strings.TrimSpace(getenv("BRIDGE_WORK_DIR")),
		ServiceUser:          strings.TrimSpace(getenv("BRIDGE_SERVICE_USER")),
		ProvisionServiceUser: strings.TrimSpace(getenv("BRIDGE_PROVISION_SERVICE_USER")),
		ProvisionSocket:      strings.TrimSpace(getenv("BRIDGE_PROVISION_SOCKET")),
		ProvisionHelper:      envOr(getenv, "BRIDGE_PROVISION_HELPER", "auto"),
		GitBaseBranch:        strings.TrimSpace(getenv("BRIDGE_GIT_BASE_BRANCH")),
		Capabilities:         strings.TrimSpace(getenv("BRIDGE_CAPABILITIES")),
		PresenceOnly:         envOr(getenv, "BRIDGE_PRESENCE_ONLY", "true"),
		SetupProfile:         strings.TrimSpace(getenv("BRIDGE_SETUP_PROFILE")),
		SetupEnvironment:     strings.TrimSpace(getenv("BRIDGE_SETUP_ENVIRONMENT")),
		SetupResources:       strings.TrimSpace(getenv("BRIDGE_SETUP_RESOURCES")),
		SetupScenarios:       strings.TrimSpace(getenv("BRIDGE_SETUP_SCENARIOS")),
		VrooliBin:            strings.TrimSpace(getenv("BRIDGE_VROOLI_BIN")),
		AgentBin:             strings.TrimSpace(getenv("BRIDGE_AGENT_BIN")),
		BridgeCLI:            strings.TrimSpace(getenv("BRIDGE_CLI_BIN")),
	}
	if opts.CheckoutDir != "" {
		opts.CheckoutExplicit = true
	}
	verifyRaw := envOr(getenv, "BRIDGE_VERIFY_TIMEOUT", "120")
	verifyTimeout, err := strconv.Atoi(strings.TrimSpace(verifyRaw))
	if err != nil {
		return Options{}, fmt.Errorf("BRIDGE_VERIFY_TIMEOUT must be an integer number of seconds")
	}
	opts.VerifyTimeout = verifyTimeout

	valueFlags := map[string]func(string){
		"--control-plane-url":      func(v string) { opts.ControlPlaneURL = strings.TrimSpace(v) },
		"--node-name":              func(v string) { opts.NodeName = strings.TrimSpace(v) },
		"--repo-url":               func(v string) { opts.RepoURL = strings.TrimSpace(v) },
		"--revision":               func(v string) { opts.Revision = strings.TrimSpace(v) },
		"--checkout-dir":           func(v string) { opts.CheckoutDir = strings.TrimSpace(v); opts.CheckoutExplicit = true },
		"--source-dir":             func(v string) { opts.SourceDir = strings.TrimSpace(v) },
		"--source-digest":          func(v string) { opts.SourceDigest = strings.TrimSpace(v) },
		"--state-dir":              func(v string) { opts.StateDir = strings.TrimSpace(v) },
		"--work-dir":               func(v string) { opts.WorkDir = strings.TrimSpace(v) },
		"--service-user":           func(v string) { opts.ServiceUser = strings.TrimSpace(v) },
		"--provision-service-user": func(v string) { opts.ProvisionServiceUser = strings.TrimSpace(v) },
		"--provision-socket":       func(v string) { opts.ProvisionSocket = strings.TrimSpace(v) },
		"--git-base-branch":        func(v string) { opts.GitBaseBranch = strings.TrimSpace(v) },
		"--capabilities":           func(v string) { opts.Capabilities = strings.TrimSpace(v) },
		"--presence-only":          func(v string) { opts.PresenceOnly = strings.TrimSpace(v) },
		"--setup-profile":          func(v string) { opts.SetupProfile = strings.TrimSpace(v) },
		"--setup-environment":      func(v string) { opts.SetupEnvironment = strings.TrimSpace(v) },
		"--setup-resources":        func(v string) { opts.SetupResources = strings.TrimSpace(v) },
		"--setup-scenarios":        func(v string) { opts.SetupScenarios = strings.TrimSpace(v) },
		"--vrooli-bin":             func(v string) { opts.VrooliBin = strings.TrimSpace(v) },
		"--agent-bin":              func(v string) { opts.AgentBin = strings.TrimSpace(v) },
		"--bridge-cli":             func(v string) { opts.BridgeCLI = strings.TrimSpace(v) },
		"--verify-timeout": func(v string) {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(v)); convErr != nil {
				err = fmt.Errorf("--verify-timeout must be an integer number of seconds")
				return
			} else {
				opts.VerifyTimeout = parsed
			}
		},
	}
	flagFlags := map[string]func(){
		"--include-optional":            func() { opts.IncludeOptional = true },
		"--credential-passphrase-stdin": func() { opts.CredentialPassphraseStdin = true },
		"--reconcile-pairing":           func() { opts.ReconcilePairing = true },
		"--skip-prereqs":                func() { opts.SkipPrereqs = true },
		"--skip-setup":                  func() { opts.SkipSetup = true },
		"--force-setup":                 func() { opts.ForceSetup = true },
		"--no-provision-helper":         func() { opts.ProvisionHelper = "off" },
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "-h" || arg == "--help" {
			return Options{}, ErrHelp
		}
		if set, ok := flagFlags[arg]; ok {
			set()
			continue
		}
		if set, ok := valueFlags[arg]; ok {
			if i+1 >= len(args) {
				return Options{}, fmt.Errorf("missing value for %s", arg)
			}
			i++
			set(args[i])
			if err != nil {
				return Options{}, err
			}
			continue
		}
		if strings.HasPrefix(arg, "--") && strings.Contains(arg, "=") {
			name, value, _ := strings.Cut(arg, "=")
			if set, ok := valueFlags[name]; ok {
				set(value)
				if err != nil {
					return Options{}, err
				}
				continue
			}
		}
		return Options{}, fmt.Errorf("unknown argument: %s", arg)
	}

	if opts.ControlPlaneURL == "" {
		return Options{}, fmt.Errorf("--control-plane-url (or $BRIDGE_CONTROL_PLANE_URL) is required")
	}
	if opts.NodeName == "" {
		opts.NodeName = hostname
	}
	if opts.CheckoutDir == "" {
		opts.CheckoutDir = filepath.Join(home, "Vrooli")
	}
	opts.CheckoutDir = expandHome(opts.CheckoutDir, home)
	if opts.WorkDir != "" {
		opts.WorkDir = expandHome(opts.WorkDir, home)
	}
	if opts.StateDir == "" {
		opts.StateDir = DefaultStateDir(goos, home, getenv)
	}
	if opts.StateDir != "" {
		opts.StateDir = expandHome(opts.StateDir, home)
	}
	if opts.ServiceUser == "" && goos == "windows" {
		opts.ServiceUser = strings.TrimSpace(env.UserName)
	}
	if opts.PresenceOnly == "" {
		opts.PresenceOnly = "true"
	}
	if opts.ProvisionHelper == "" {
		opts.ProvisionHelper = "auto"
	}
	if validateErr := validateSetupSelectors(opts); validateErr != nil {
		return Options{}, validateErr
	}
	return opts, nil
}

// DefaultStateDir returns the canonical per-OS agent state directory shared by
// bootstrap, the agent foreground default, and `vrooli node status`.
func DefaultStateDir(goos, home string, lookup func(string) string) string {
	segments := []string{"vrooli-bridge-agent"}
	if strings.EqualFold(strings.TrimSpace(goos), "windows") {
		segments = []string{"Vrooli", "Bridge", "agent"}
	}
	return platformgo.ResolveUserStateDir(goos, home, lookup, segments...)
}

func envOr(getenv func(string) string, key, fallback string) string {
	if value := strings.TrimSpace(getenv(key)); value != "" {
		return value
	}
	return fallback
}

func expandHome(value, home string) string {
	switch {
	case value == "~":
		return home
	case strings.HasPrefix(value, "~/"):
		return filepath.Join(home, value[2:])
	default:
		return value
	}
}

func validateSetupSelectors(opts Options) error {
	values := []struct {
		name  string
		value string
	}{
		{"setup-profile", opts.SetupProfile},
		{"setup-environment", opts.SetupEnvironment},
		{"setup-resources", opts.SetupResources},
		{"setup-scenarios", opts.SetupScenarios},
	}
	for _, item := range values {
		if err := validateSetupValue(item.name, item.value); err != nil {
			return err
		}
	}
	switch opts.SetupProfile {
	case "", "development", "production", "minimal", "presence", "bridge-node", "managed-connection":
	default:
		return fmt.Errorf("--setup-profile must be development, production, minimal, presence, bridge-node, or managed-connection")
	}
	switch opts.SetupEnvironment {
	case "", "development", "production", "minimal":
	default:
		return fmt.Errorf("--setup-environment must be development, production, or minimal")
	}
	return nil
}

const setupMetachars = "|&;<>()$`\"'*?[]{}!#~ "

func validateSetupValue(name, value string) error {
	for _, r := range value {
		switch r {
		case '\t', '\n', '\r':
			return fmt.Errorf("--%s value contains whitespace; setup-profile values are spliced into the node setup command", name)
		}
		if strings.ContainsRune(setupMetachars, r) {
			return fmt.Errorf("--%s value contains a disallowed shell character (%c); setup-profile values are spliced into the node setup command", name, r)
		}
	}
	return nil
}
