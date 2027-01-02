// Package maclogin checks the paired service's own account. Only Apple
// authenticates a user and decides whether to allow Screen Sharing.
package maclogin

import (
	"context"
	_ "embed"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/platform-go/desktopowner"
)

//go:embed policy.js
var policyProbe string

type Account struct {
	Name        string
	Management  desktopowner.MacSharingPolicy
	Restriction desktopowner.MacLoginState
	Recovery    string
}

// Inspect takes no caller-supplied account, password or code. The native
// Open Directory decision covers local policy only. An unsupported check
// cannot prevent the operator from signing in through macOS.
func Inspect(parent context.Context) Account {
	if runtime.GOOS != "darwin" || os.Geteuid() == 0 {
		return Account{Recovery: "check_paired_account_before_sign_in"}
	}
	ctx, cancel := context.WithTimeout(parent, 1500*time.Millisecond)
	defer cancel()
	data, err := exec.CommandContext(ctx, "/usr/bin/id", "-un").Output()
	name := strings.TrimSpace(string(data))
	if err != nil || name == "" {
		return Account{Recovery: "check_paired_account_before_sign_in"}
	}
	args := []string{"-l", "JavaScript", "-"}
	managed := managementEnabled(os.ReadFile)
	if managed {
		args = append(args, "management")
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", args...)
	cmd.Stdin = strings.NewReader(policyProbe)
	out, err := cmd.Output()
	if err != nil || ctx.Err() != nil {
		return Account{Name: name, Recovery: "check_mac_policy_service"}
	}
	result, local, _ := strings.Cut(strings.TrimSpace(string(out)), "/")
	account := policyResult(name, result)
	if result == "allowed" && managed {
		account.Management = managementPolicy(ctx, local)
		switch account.Management {
		case desktopowner.MacPolicyManagedControl:
			account.Recovery = "sign_in_with_remote_management"
		case desktopowner.MacPolicyManagedObserve:
			account.Recovery = "review_observe_only_remote_management"
		case desktopowner.MacPolicyManagedUnassigned:
			account.Recovery = "review_missing_remote_management_control"
		default:
			account.Recovery = "check_remote_management_observe_and_control"
		}
	}
	return account
}

func policyResult(name, result string) Account {
	account := Account{Name: name}
	switch result {
	case "allowed":
		account.Recovery = desktopowner.MacConsoleInactive.Recovery()
	case "locked":
		account.Restriction, account.Recovery = desktopowner.MacLoginLocked, "wait_for_macos_to_allow_sign_in"
	case "change":
		account.Restriction, account.Recovery = desktopowner.MacLoginChangeRequired, "complete_password_change_on_mac"
	case "denied":
		account.Restriction, account.Recovery = desktopowner.MacLoginPolicyDenied, "review_mac_account_policy"
	case "directory", "record":
		account.Recovery = "check_paired_directory_account"
	case "decision":
		account.Recovery = "check_account_policy_with_administrator"
	default:
		account.Recovery = "check_mac_policy_service"
	}
	return account
}
