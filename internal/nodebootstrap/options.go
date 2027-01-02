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
	"slices"
	"strconv"
	"strings"

	nodestate "github.com/vrooli/platform-go/nodestate"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	nodejoin "github.com/vrooli/vrooli/packages/node-join"
)

// Bootstrap exit codes form the durable transport contract consumed by Bridge
// onboarding. Keep them stable: the control plane classifies failures from
// these codes rather than parsing prose.
const (
	ExitUsage       = 2
	ExitUnsupported = 3
	ExitPairing     = 4
)

const (
	provisionHelperAuto = "auto"
	provisionHelperOff  = "off"
	revisionWorkingTree = "working-tree"
)

// DefaultRepoURL is the canonical Vrooli source remote for pinned onboarding.
const DefaultRepoURL = "https://github.com/Vrooli/Vrooli.git"

// ErrHelp indicates a usage/help request rather than a configuration error.
var ErrHelp = errors.New("help requested")

// Options is the complete node bootstrap configuration. Flag names, environment
// defaults, and validation form the stable transport contract between Bridge
// onboarding and `vrooli node join`.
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
	ProvisionHelper      string // provisionHelperAuto or provisionHelperOff
	GitBaseBranch        string
	Capabilities         string
	Limit                string // a nodestate level, or empty to leave it as it is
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
	DesktopCompanion          bool
	DesktopLink               bool
	ForceSetup                bool

	VrooliBin string
	AgentBin  string
	BridgeCLI string

	// CheckoutExplicit records whether the operator named a checkout directory
	// (flag or env). Release bundle source discovery must not override it.
	CheckoutExplicit bool

	// explicit records which config-backed options were named by the operator
	// (flag or env) so saved join intent can fill only the remaining fields.
	explicit map[string]bool
}

// ParseEnv abstracts environment lookup so tests can supply a deterministic
// environment without touching the process.
type ParseEnv struct {
	Getenv                func(string) string
	Home                  string
	Hostname              string
	UserName              string
	GOOS                  string
	RequireControllerFlag bool
	// Discover looks for Bridge on the local network. Nil skips the look.
	Discover func() string
}

// UsageText documents the canonical bootstrap flag surface. Profile and
// environment lines are rendered from the shared setup contract rather than
// restated here.
func UsageText() string {
	text := strings.ReplaceAll(usageText, "{PROFILE_HELP}", projectsetup.ProfileFlagDescription())
	return strings.ReplaceAll(text, "{ENVIRONMENT_HELP}", strings.Join(projectsetup.EnvironmentNames(), "|"))
}

const usageText = `Usage: vrooli node join [--control-plane-url URL] [options]
       BRIDGE_PAIRING_CODE=<code> vrooli node join [--control-plane-url URL] ...

  Without --control-plane-url the first join looks for Bridge on the local
  network and asks before joining it (without a terminal it stops and prints the
  command to run); from anywhere else, give the address. Non-secret join intent is saved
  at $STATE_DIR/join-config.json; a bare vrooli node join later reuses it to
  converge/repair the node, while explicit flags or env values still win.
  Run "vrooli node plan" with the same options to preview the resolved
  platform, posture, pairing, service, steps, and prerequisites without
  executing anything. "vrooli node status --check" reports the last join
  outcome plus exact next commands.

Required on first join:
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
  --limit LEVEL             Give the first computer less than full control here:
                            look-only or operate. Lift it here with
                            "vrooli node limit full-control".
  --verify-timeout SECONDS  Dial-out verification budget.     (BRIDGE_VERIFY_TIMEOUT; default: 120)

Setup profile:
  --setup-profile NAME      {PROFILE_HELP} (alias: --profile)
  --setup-environment ENV   development|production|minimal.
  --setup-resources SEL     enabled|none|<comma-list>. A production join
                            without workloads defaults to none.
  --setup-scenarios SEL     none|all|<comma-list>.
  --include-optional        Also apply optional host safeguards.
  --credential-passphrase-stdin
                            Read one credential-store passphrase from stdin.
  --reconcile-pairing       Redeem supplied code even when local pairing state exists.
  --ignore-config           Ignore saved join intent for this run (explicit config reset).

Shortcuts:
  --skip-prereqs            Assume git/curl are present.
  --desktop-link            Let the paired controller supply the Mac connection over verified SSH.
  --desktop-companion       Enable the desktop companion for the paired login (OS consent still applies).
  --skip-setup              Skip node setup (pairing/online/auto-start still work).
  --force-setup             Run setup even if its revision sentinel exists.
  --vrooli-bin PATH         Use a prebuilt Vrooli CLI for setup (with PATH.fp).
  --agent-bin PATH          Use a prebuilt node-agent instead of building it.
  --bridge-cli PATH         Use a prebuilt vrooli-bridge CLI instead of building it.

Environment:
  VROOLI_NONINTERACTIVE=1   Disable interactive sudo/setup prompts; unattended
                            runs use passwordless sudo and fail loudly instead.

  -h, --help                Show this help.
`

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

	explicit := map[string]bool{}
	readEnv := func(key, explicitKey string) string {
		value := strings.TrimSpace(getenv(key))
		if value != "" && explicitKey != "" {
			explicit[explicitKey] = true
		}
		return value
	}
	repoURL := readEnv("BRIDGE_REPO_URL", "repo_url")
	if repoURL == "" {
		repoURL = DefaultRepoURL
	}
	provisionHelper := readEnv("BRIDGE_PROVISION_HELPER", "provision_helper")
	if provisionHelper == "" {
		provisionHelper = provisionHelperAuto
	}
	verifyRaw := readEnv("BRIDGE_VERIFY_TIMEOUT", "verify_timeout")
	if verifyRaw == "" {
		verifyRaw = "120"
	}
	opts := Options{
		ControlPlaneURL:      readEnv("BRIDGE_CONTROL_PLANE_URL", "control_plane_url"),
		NodeName:             readEnv("BRIDGE_NODE_NAME", "node_name"),
		RepoURL:              repoURL,
		Revision:             strings.TrimSpace(getenv("BRIDGE_REVISION")),
		CheckoutDir:          strings.TrimSpace(getenv("BRIDGE_CHECKOUT_DIR")),
		SourceDir:            strings.TrimSpace(getenv("BRIDGE_SOURCE_DIR")),
		SourceDigest:         strings.TrimSpace(getenv("BRIDGE_SOURCE_DIGEST")),
		StateDir:             strings.TrimSpace(getenv("BRIDGE_AGENT_STATE_DIR")),
		WorkDir:              readEnv("BRIDGE_WORK_DIR", "work_dir"),
		ServiceUser:          readEnv("BRIDGE_SERVICE_USER", "service_user"),
		ProvisionServiceUser: readEnv("BRIDGE_PROVISION_SERVICE_USER", "provision_service_user"),
		ProvisionSocket:      readEnv("BRIDGE_PROVISION_SOCKET", "provision_socket"),
		ProvisionHelper:      provisionHelper,
		GitBaseBranch:        strings.TrimSpace(getenv("BRIDGE_GIT_BASE_BRANCH")),
		Capabilities:         readEnv("BRIDGE_CAPABILITIES", "capabilities"),
		SetupProfile:         readEnv("BRIDGE_SETUP_PROFILE", "setup_profile"),
		SetupEnvironment:     readEnv("BRIDGE_SETUP_ENVIRONMENT", "setup_environment"),
		SetupResources:       readEnv("BRIDGE_SETUP_RESOURCES", "setup_resources"),
		SetupScenarios:       readEnv("BRIDGE_SETUP_SCENARIOS", "setup_scenarios"),
		VrooliBin:            strings.TrimSpace(getenv("BRIDGE_VROOLI_BIN")),
		AgentBin:             strings.TrimSpace(getenv("BRIDGE_AGENT_BIN")),
		BridgeCLI:            strings.TrimSpace(getenv("BRIDGE_CLI_BIN")),
		explicit:             explicit,
	}
	if opts.CheckoutDir != "" {
		opts.CheckoutExplicit = true
	}
	verifyTimeout, err := strconv.Atoi(strings.TrimSpace(verifyRaw))
	if err != nil {
		return Options{}, fmt.Errorf("BRIDGE_VERIFY_TIMEOUT must be an integer number of seconds")
	}
	opts.VerifyTimeout = verifyTimeout

	controllerFlags := 0
	valueFlags := map[string]func(string){
		"--control-plane-url": func(v string) {
			controllerFlags++
			opts.ControlPlaneURL = strings.TrimSpace(v)
			opts.explicit["control_plane_url"] = true
		},
		"--node-name": func(v string) { opts.NodeName = strings.TrimSpace(v); opts.explicit["node_name"] = true },
		"--repo-url":  func(v string) { opts.RepoURL = strings.TrimSpace(v); opts.explicit["repo_url"] = true },
		"--revision":  func(v string) { opts.Revision = strings.TrimSpace(v) },
		"--checkout-dir": func(v string) {
			opts.CheckoutDir = strings.TrimSpace(v)
			opts.CheckoutExplicit = true
			opts.explicit["checkout_dir"] = true
		},
		"--source-dir":    func(v string) { opts.SourceDir = strings.TrimSpace(v) },
		"--source-digest": func(v string) { opts.SourceDigest = strings.TrimSpace(v) },
		"--state-dir":     func(v string) { opts.StateDir = strings.TrimSpace(v) },
		"--work-dir":      func(v string) { opts.WorkDir = strings.TrimSpace(v); opts.explicit["work_dir"] = true },
		"--service-user":  func(v string) { opts.ServiceUser = strings.TrimSpace(v); opts.explicit["service_user"] = true },
		"--provision-service-user": func(v string) {
			opts.ProvisionServiceUser = strings.TrimSpace(v)
			opts.explicit["provision_service_user"] = true
		},
		"--provision-socket": func(v string) { opts.ProvisionSocket = strings.TrimSpace(v); opts.explicit["provision_socket"] = true },
		"--git-base-branch":  func(v string) { opts.GitBaseBranch = strings.TrimSpace(v) },
		"--capabilities":     func(v string) { opts.Capabilities = strings.TrimSpace(v); opts.explicit["capabilities"] = true },
		"--limit":            func(v string) { opts.Limit = strings.TrimSpace(v) },
		"--setup-profile":    func(v string) { opts.SetupProfile = strings.TrimSpace(v); opts.explicit["setup_profile"] = true },
		"--profile":          func(v string) { opts.SetupProfile = strings.TrimSpace(v); opts.explicit["setup_profile"] = true },
		"--setup-environment": func(v string) {
			opts.SetupEnvironment = strings.TrimSpace(v)
			opts.explicit["setup_environment"] = true
		},
		"--setup-resources": func(v string) { opts.SetupResources = strings.TrimSpace(v); opts.explicit["setup_resources"] = true },
		"--setup-scenarios": func(v string) { opts.SetupScenarios = strings.TrimSpace(v); opts.explicit["setup_scenarios"] = true },
		"--vrooli-bin":      func(v string) { opts.VrooliBin = strings.TrimSpace(v) },
		"--agent-bin":       func(v string) { opts.AgentBin = strings.TrimSpace(v) },
		"--bridge-cli":      func(v string) { opts.BridgeCLI = strings.TrimSpace(v) },
		"--verify-timeout": func(v string) {
			if parsed, convErr := strconv.Atoi(strings.TrimSpace(v)); convErr != nil {
				err = fmt.Errorf("--verify-timeout must be an integer number of seconds")
				return
			} else {
				opts.VerifyTimeout = parsed
				opts.explicit["verify_timeout"] = true
			}
		},
	}
	ignoreConfig := false
	flagFlags := map[string]func(){
		"--ignore-config":               func() { ignoreConfig = true },
		"--include-optional":            func() { opts.IncludeOptional = true; opts.explicit["include_optional"] = true },
		"--credential-passphrase-stdin": func() { opts.CredentialPassphraseStdin = true },
		"--reconcile-pairing":           func() { opts.ReconcilePairing = true },
		"--skip-prereqs":                func() { opts.SkipPrereqs = true },
		"--desktop-link":                func() { opts.DesktopLink = true },
		"--desktop-companion":           func() { opts.DesktopCompanion = true },
		"--skip-setup":                  func() { opts.SkipSetup = true },
		"--force-setup":                 func() { opts.ForceSetup = true },
		"--no-provision-helper":         func() { opts.ProvisionHelper = provisionHelperOff; opts.explicit["provision_helper"] = true },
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

	if env.RequireControllerFlag && (controllerFlags != 1 || opts.ControlPlaneURL == "") {
		return Options{}, errors.New("specify one trusted Bridge address with --control-plane-url. This connection does not search the network")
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
		opts.StateDir = nodestate.DefaultStateDir(goos, home, getenv)
	}
	if opts.StateDir != "" {
		opts.StateDir = expandHome(opts.StateDir, home)
	}
	if opts.ServiceUser == "" && goos == platformWindows {
		opts.ServiceUser = strings.TrimSpace(env.UserName)
	}
	if opts.ProvisionHelper == "" {
		opts.ProvisionHelper = provisionHelperAuto
	}
	if !ignoreConfig {
		if cfg, ok, cfgErr := LoadJoinConfig(opts.StateDir); cfgErr != nil {
			return Options{}, cfgErr
		} else if ok {
			applyJoinConfig(&opts, cfg)
			if opts.NodeName == "" {
				opts.NodeName = hostname
			}
			if opts.WorkDir != "" {
				opts.WorkDir = expandHome(opts.WorkDir, home)
			}
		}
	}
	if opts.ControlPlaneURL == "" && env.Discover != nil {
		opts.ControlPlaneURL = env.Discover()
	}
	if opts.ControlPlaneURL == "" {
		return Options{}, fmt.Errorf("--control-plane-url (or $BRIDGE_CONTROL_PLANE_URL) is required: Bridge was not found on this network (no saved join config at %s)", JoinConfigPath(opts.StateDir))
	}
	normalizedURL, urlErr := nodejoin.NormalizeControlPlaneURL(opts.ControlPlaneURL)
	if urlErr != nil {
		return Options{}, fmt.Errorf("--control-plane-url: %w", urlErr)
	}
	opts.ControlPlaneURL = normalizedURL
	if validateErr := validateSetupSelectors(&opts); validateErr != nil {
		return Options{}, validateErr
	}
	if err := validateNodeOptions(&opts); err != nil {
		return Options{}, err
	}
	return opts, nil
}

// ExpandHome expands a leading ~ in an operator-supplied path using home.
// It is shared by node join parsing and `node status --state-dir` so both
// surfaces resolve the same state directory spelling.
func ExpandHome(value, home string) string {
	return expandHome(strings.TrimSpace(value), strings.TrimSpace(home))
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

func validateSetupSelectors(opts *Options) error {
	if opts.SetupProfile != "" {
		profile, err := projectsetup.ResolveProfile(opts.SetupProfile)
		if err != nil {
			return fmt.Errorf("--setup-profile: %w", err)
		}
		opts.SetupProfile = profile.Name
	}
	if opts.SetupEnvironment != "" && !projectsetup.ValidEnvironment(opts.SetupEnvironment) {
		return fmt.Errorf("--setup-environment must be one of %s", strings.Join(projectsetup.EnvironmentNames(), ", "))
	}
	return nil
}

func validateNodeOptions(opts *Options) error {
	if opts.Limit != "" && !slices.Contains(nodestate.Levels(), opts.Limit) {
		return fmt.Errorf("--limit must be one of %s", strings.Join(nodestate.Levels(), ", "))
	}
	opts.ProvisionHelper = strings.ToLower(strings.TrimSpace(opts.ProvisionHelper))
	if opts.ProvisionHelper != provisionHelperAuto && opts.ProvisionHelper != provisionHelperOff {
		return fmt.Errorf("--provision-helper must be %s or %s", provisionHelperAuto, provisionHelperOff)
	}
	return nil
}
