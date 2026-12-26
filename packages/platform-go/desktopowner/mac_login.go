package desktopowner

import "time"

// Both operations start with a state byte on the authenticated desktop link.
// A successful check also reports the policy the Mac could verify.
// The operator can distinguish an unavailable service from a missing grant
// without exposing local usernames or any desktop content.
type MacLoginState byte

const (
	MacLoginUnavailable MacLoginState = iota
	MacLoginReady
	MacSharingOff
	MacLoginUnsupported
	MacLoginBusy
	MacLoginUnlinked
	MacSharingRestricted
	MacAccountMismatch
	MacLoginLocked
	MacLoginChangeRequired
	MacLoginPolicyDenied
)

func (s MacLoginState) String() string {
	switch s {
	case MacLoginReady:
		return "ready"
	case MacSharingOff:
		return "sharing_off"
	case MacLoginUnsupported:
		return "unsupported"
	case MacLoginBusy:
		return "busy"
	case MacSharingRestricted:
		return "account_restricted"
	case MacLoginLocked:
		return "account_locked"
	case MacLoginChangeRequired:
		return "password_change_required"
	case MacLoginPolicyDenied:
		return "account_policy"
	case MacAccountMismatch:
		return "account_mismatch"
	case MacLoginUnlinked:
		return "unlinked"
	default:
		return "unavailable"
	}
}

const (
	MacLoginLimit    = 5 * time.Minute
	MacLoginPath     = "/api/v1/machines/mac-login"
	MacLoginProtocol = "vrooli-mac-login-v1"
)

// MacSharingPolicy is diagnostic only. The Mac decides whether to admit
// the operator. A directory lookup cannot stand in for authentication.
type MacSharingPolicy byte

const (
	MacPolicyUnknown MacSharingPolicy = iota
	MacPolicyMember
	MacPolicyManaged
	MacPolicyGroupAbsent
	MacPolicyManagedControl
	MacPolicyManagedObserve
	MacPolicyManagedUnassigned
)

func (p MacSharingPolicy) String() string {
	switch p {
	case MacPolicyMember:
		return "member"
	case MacPolicyManaged:
		return "managed"
	case MacPolicyManagedControl:
		return "managed_control"
	case MacPolicyManagedObserve:
		return "managed_observe"
	case MacPolicyManagedUnassigned:
		return "managed_unassigned"
	case MacPolicyGroupAbsent:
		return "no_group"
	default:
		return "unknown"
	}
}

// MacRefusal is a local classification of an Apple service event. The
// original message, account name and address stay on the computer.
type MacRefusal byte

const (
	MacRefusalUnknown MacRefusal = iota
	MacRefusalNotFound
	MacRefusalPrivate
	MacRefusalNoName
	MacRefusalOtherName
	MacRefusalPaired
)

func (r MacRefusal) String() string {
	switch r {
	case MacRefusalNotFound:
		return "no_event"
	case MacRefusalPrivate:
		return "private"
	case MacRefusalNoName:
		return "missing_name"
	case MacRefusalOtherName:
		return "different_name"
	case MacRefusalPaired:
		return "paired"
	default:
		return "unavailable"
	}
}

const MacLoginFieldBytes = 63
