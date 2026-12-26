package desktopowner

// MacSessionIssue is a bounded explanation for a failed local session
// preflight. Neither account names nor IDs cross the Bridge.
type MacSessionIssue string

const (
	MacConsoleInactive   MacSessionIssue = "mac_console_inactive"
	MacConsoleMismatch   MacSessionIssue = "mac_console_mismatch"
	MacConsoleUnverified MacSessionIssue = "mac_console_unverified"
	MacSessionUnverified MacSessionIssue = "mac_session_unverified"
)

func (issue MacSessionIssue) Error() string { return string(issue) }

func (issue MacSessionIssue) Recovery() string {
	switch issue {
	case MacConsoleInactive:
		return "sign_in_to_the_paired_mac_account"
	case MacConsoleMismatch:
		return "switch_to_the_paired_mac_account"
	case MacConsoleUnverified:
		return "check_the_paired_mac_login"
	case MacSessionUnverified:
		return "restart_the_companion_in_the_paired_mac_login"
	}
	return ""
}

func macConsoleIssue(owner, effective int) MacSessionIssue {
	switch {
	case owner < 0 || effective <= 0:
		return MacConsoleUnverified
	case owner == 0:
		return MacConsoleInactive
	case owner != effective:
		return MacConsoleMismatch
	default:
		return ""
	}
}
