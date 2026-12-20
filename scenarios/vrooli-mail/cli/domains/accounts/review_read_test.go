package accounts

import (
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	"strings"
	"testing"
)

func TestMailReadSelection(t *testing.T) {
	a := &accountsv1.RecoveryAccount{AccountId: "one", Address: "one@example.test", BindingId: "private-binding"}
	b := &accountsv1.RecoveryAccount{AccountId: "two", Address: "two@example.test"}
	page := &accountsv1.ListRecoveryAccountsResponse{Accounts: []*accountsv1.RecoveryAccount{a}}
	args, err := mailReadArgs("session", "", page)
	if err != nil || !strings.Contains(strings.Join(args, " "), "--policy mail-reading --target vrooli-mail:account/one --expires-in 1h") || strings.Contains(strings.Join(args, " "), "private-binding") {
		t.Fatal(args, err)
	}
	page.Accounts = append(page.Accounts, b)
	for _, sel := range []string{"", "unknown", "*"} {
		if _, err := mailReadArgs("session", sel, page); err == nil {
			t.Fatal(sel)
		}
	}
	args, err = mailReadArgs("session", b.Address, page)
	if err != nil || args[6] != "vrooli-mail:account/two" || strings.Contains(strings.Join(args, " "), b.Address) {
		t.Fatal(args, err)
	}
	page.NextAccountId = "next"
	if _, err := mailReadArgs("session", "two", page); err == nil {
		t.Fatal("partial page")
	}
	page.NextAccountId = ""
	for _, session := range []string{"--policy", "*", ""} {
		if _, err := mailReadArgs(session, "one", page); err == nil {
			t.Fatal(session)
		}
	}
	a.AccountId = "*"
	if _, err := mailReadArgs("session", "", page); err == nil {
		t.Fatal("invalid account id")
	}
}
