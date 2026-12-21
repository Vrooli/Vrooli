package adminsecurity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/google/uuid"
)

// A Notice is created once by the owner of a successful change. Retries
// reuse it, even when the alert is sent to both sides of an email change.
type Notice struct {
	kind       Kind
	occurrence string
}

type Notifier interface {
	SendSecurityNotification(context.Context, string, Notice) error
}

type Kind string

const (
	CredentialReset          Kind = "admin_credential_reset"
	PasswordChanged          Kind = "password_changed"
	EmailAndPasswordChanged  Kind = "email_and_password_changed"
	EmailChanged             Kind = "email_changed"
	NewDevice                Kind = "new_device_login"
	PasskeyAdded             Kind = "passkey_added"
	PasskeyRemoved           Kind = "passkey_removed"
	MFAEnrolled              Kind = "mfa_enrolled"
	MFADisabled              Kind = "mfa_disabled"
	MFAReset                 Kind = "mfa_reset"
	RecoveryCodesRegenerated Kind = "recovery_codes_regenerated"
)

// Only fixed security copy can enter this channel. No credentials, user
// supplied details, marketing links or device identifiers belong in a notice.
var descriptions = map[Kind]string{
	CredentialReset:          "Your administrator credentials were reset by an operator.",
	PasswordChanged:          "Your administrator password was changed.",
	EmailAndPasswordChanged:  "Your administrator email address and password were changed.",
	EmailChanged:             "Your administrator email address was changed.",
	NewDevice:                "A new device signed in to your administrator account.",
	PasskeyAdded:             "An administrator passkey was added to your account.",
	PasskeyRemoved:           "An administrator passkey was removed from your account.",
	MFAEnrolled:              "Two-factor authentication was enabled for your administrator account.",
	MFADisabled:              "Two-factor authentication was disabled for your administrator account.",
	MFAReset:                 "Two-factor authentication was reset by an operator.",
	RecoveryCodesRegenerated: "Your administrator recovery codes were regenerated.",
}

func NewNotice(kind Kind) Notice {
	return Notice{kind: kind, occurrence: uuid.NewString()}
}

// For changes with an existing durable identity, bind the notice to that
// identity. Do not retain the raw session or credential ID in the notice.
func NoticeFor(kind Kind, id string) Notice {
	if strings.TrimSpace(id) == "" {
		return Notice{}
	}
	return Notice{kind: kind, occurrence: HashSessionID(id)}
}

func (n Notice) Kind() Kind { return n.kind }

func (n Notice) Content(recipient string) (key, detail string, err error) {
	recipient = strings.ToLower(strings.TrimSpace(recipient))
	detail = descriptions[n.kind]
	if recipient == "" || detail == "" || n.occurrence == "" {
		return "", "", errors.New("invalid administrator security notice")
	}
	digest := sha256.Sum256([]byte(n.occurrence + "\x00" + recipient))
	return "security:" + string(n.kind) + ":" + hex.EncodeToString(digest[:]), detail, nil
}
