package adminsecurity

import (
	"strings"
	"testing"
)

func TestNoticeIdentityAndCopy(t *testing.T) {
	for _, kind := range []Kind{CredentialReset, PasswordChanged, EmailChanged, EmailAndPasswordChanged, NewDevice, PasskeyAdded, PasskeyRemoved, MFAEnrolled, MFADisabled, MFAReset, RecoveryCodesRegenerated} {
		t.Run(string(kind), func(t *testing.T) {
			n := NoticeFor(kind, "private-session")
			key, text, err := n.Content("Owner@example.invalid")
			if err != nil || !strings.HasPrefix(key, "security:"+string(kind)+":") || strings.ContainsAny(key, "@ ") || text == "" || strings.Contains(text, "http") {
				t.Fatal("unexpected notice")
			}
			retry, _, _ := NoticeFor(kind, "private-session").Content(" owner@example.invalid ")
			other, _, _ := n.Content("other@example.invalid")
			next, _, _ := NoticeFor(kind, "next-session").Content("owner@example.invalid")
			if key != retry || key == other || key == next {
				t.Fatal("incorrect retry, recipient or occurrence boundary")
			}
		})
	}
}

func TestNoticeRejectsInvalidInputs(t *testing.T) {
	for _, n := range []Notice{{}, NewNotice("marketing"), NoticeFor(NewDevice, " ")} {
		if _, _, err := n.Content("owner@example.invalid"); err == nil {
			t.Fatal("invalid notice accepted")
		}
	}
	if _, _, err := NewNotice(MFAReset).Content(" "); err == nil {
		t.Fatal("missing recipient accepted")
	}
}
