package projectcli

import (
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/onboardinghandoff"
	projectsetup "github.com/vrooli/vrooli/internal/setup"
	"github.com/vrooli/vrooli/packages/setup-contract"
)

func TestParseSetupAccountAffirmative(t *testing.T) {
	for _, profileName := range []string{setupcontract.ProfileDevelopment, setupcontract.ProfileProduction} {
		t.Run(profileName, func(t *testing.T) {
			args := setupcontract.AccountSetupArgs(profileName)
			if len(args) < 2 || args[0] != "setup" {
				t.Fatalf("AccountSetupArgs(%q) = %v", profileName, args)
			}
			opts, err := ParseSetupOptions(args[1:])
			if err != nil {
				t.Fatalf("ParseSetupOptions(%v): %v", args[1:], err)
			}
			if opts.Subcommand != "account" || opts.Profile != profileName {
				t.Fatalf("opts = %+v, want account profile %q", opts, profileName)
			}
			if opts.Environment != "" || opts.Resources != "" || opts.Scenarios != "" ||
				opts.Onboarding != "" || opts.SudoMode != "" || opts.Yes != "" ||
				opts.ResultPath != "" || opts.SelectionB64 != "" || opts.ScenarioName != "" ||
				opts.ExplainName != "" || opts.Phase != "" {
				t.Fatalf("account parser selected host fields: %+v", opts)
			}
			if opts.DryRun || opts.BootstrapOnly || opts.CredentialPassphraseStdin ||
				opts.IncludeOptional || opts.MaintenanceWindow || opts.RestartAPI ||
				opts.Verbose || opts.JSON {
				t.Fatalf("account parser selected host flags: %+v", opts)
			}

			account, err := projectsetup.ResolveAccount(opts.Profile)
			if err != nil {
				t.Fatalf("ResolveAccount(%q): %v", opts.Profile, err)
			}
			if account.Environment != profileName || account.Resources != "none" ||
				account.Scenarios != "none" || account.Onboarding != setupcontract.OnboardingNone {
				t.Fatalf("account profile = %+v", account)
			}
			if !account.SkipGeneratedPackages || !account.SkipScenarioCLIs {
				t.Fatalf("account profile did not skip generated/scenario CLI work: %+v", account)
			}
			if !slices.Equal(account.BootstrapTools, []string{"git", "go", "node", "pnpm"}) {
				t.Fatalf("account bootstrap tools = %v", account.BootstrapTools)
			}
		})
	}
}

func TestParseSetupAccountRejectsHostSurface(t *testing.T) {
	cases := map[string][]string{
		"missing profile":      {"account"},
		"missing value":        {"account", "--profile"},
		"minimal profile":      {"account", "--profile", "minimal"},
		"minimal alias":        {"account", "--profile", "presence"},
		"unknown profile":      {"account", "--profile", "staging"},
		"resources selector":   {"account", "--profile", "production", "--resources", "none"},
		"scenarios selector":   {"account", "--profile", "production", "--scenarios", "none"},
		"onboarding selector":  {"account", "--profile", "production", "--onboarding", "none"},
		"environment selector": {"account", "--profile", "production", "--environment", "production"},
		"dry run":              {"account", "--profile", "production", "--dry-run"},
		"sudo mode":            {"account", "--profile", "production", "--sudo-mode", "skip"},
		"sudo mode equals":     {"account", "--profile=production", "--sudo-mode=ask"},
		"include optional":     {"account", "--profile", "production", "--include-optional"},
		"maintenance window":   {"account", "--profile", "production", "--maintenance-window"},
		"bootstrap only":       {"account", "--profile", "production", "--bootstrap-only"},
		"yes":                  {"account", "--profile", "production", "--yes", "yes"},
		"result file":          {"account", "--profile", "production", "--result-file", "/tmp/result.json"},
		"selection payload":    {"account", "--profile", "production", "--selection-b64", "abc"},
		"develop flag":         {"account", "--profile", "production", "--restart-api"},
		"unknown option":       {"account", "--profile", "production", "--bogus"},
		"positional":           {"account", "extra"},
		"extra positional":     {"account", "--profile", "production", "extra"},
		"account after flags":  {"--profile", "production", "account"},
		"prefixed setup":       {"setup", "account", "--profile", "production"},
		"develop prefix":       {"develop", "account", "--profile", "production"},
	}
	for name, args := range cases {
		t.Run(name, func(t *testing.T) {
			if opts, err := ParseSetupOptions(args); err == nil {
				t.Fatalf("ParseSetupOptions(%v) accepted host surface: %+v", args, opts)
			}
		})
	}
}

// TestHostSetupNegativeControlStillParsesBroadHostFlags distinguishes the
// scoped account command from ordinary host setup, which must retain its broad
// lifecycle surface.
func TestHostSetupNegativeControlStillParsesBroadHostFlags(t *testing.T) {
	opts, err := ParseSetupOptions([]string{
		"--profile", "production",
		"--resources", "none",
		"--scenarios", "none",
		"--onboarding", "none",
		"--sudo-mode", "skip",
		"--dry-run",
	})
	if err != nil {
		t.Fatalf("ParseSetupOptions(host setup): %v", err)
	}
	if opts.Subcommand != "" || opts.Profile != "production" ||
		opts.Resources != "none" || opts.Scenarios != "none" ||
		opts.Onboarding != onboardinghandoff.ModeNone || opts.SudoMode != "skip" || !opts.DryRun {
		t.Fatalf("host setup options = %+v", opts)
	}
}

func TestAccountSubcommandNotReachableThroughDevelop(t *testing.T) {
	for _, args := range [][]string{
		{"account", "--profile", "production"},
		{"--profile", "production", "account"},
	} {
		if opts, err := ParseDevelopOptions(args); err == nil {
			t.Fatalf("ParseDevelopOptions(%v) accepted account subcommand: %+v", args, opts)
		}
	}
}
