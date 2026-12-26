package accounts

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
)

var sessionSelector = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
var readAccountID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func mailReadArgs(session, selector string, rows *accountsv1.ListRecoveryAccountsResponse) ([]string, error) {
	if !sessionSelector.MatchString(session) {
		return nil, errors.New("supply the exact Vrooli session")
	}
	if rows == nil || rows.NextAccountId != "" {
		return nil, errors.New("cannot confirm one account. Inspect accounts recovery-list --local-owner and request approval for an exact ID")
	}
	if len(rows.Accounts) == 0 {
		return nil, errors.New("no registered mailboxes. Connect Gmail through Integration Hub and register its binding with vrooli-mail accounts register")
	}
	var id string
	for _, row := range rows.Accounts {
		if row == nil || !readAccountID.MatchString(row.AccountId) {
			return nil, errors.New("invalid owner account metadata")
		}
		if selector != "" && selector != row.AccountId && selector != row.Address {
			continue
		}
		if id != "" {
			return nil, errors.New("multiple accounts match. Specify --account with one exact account ID")
		}
		id = row.AccountId
	}
	if id == "" {
		return nil, errors.New("no exact match in your registered accounts")
	}
	return []string{"agent", "authorize", session, "--policy", "mail-reading", "--target", "vrooli-mail:account/" + id, "--expires-in", "1h", "--reason", "Read the selected mailbox for integration setup. No drafting or sending."}, nil
}

func (h *handlers) reviewRead(ctx cliapp.RunContext) error {
	if !ctx.BoolFlag("local-owner") || ctx.JSON() {
		return errors.New("use --local-owner in your own terminal without --json")
	}
	session := ctx.Flag("session")
	if !sessionSelector.MatchString(session) {
		return errors.New("supply the exact Vrooli session")
	}
	selector := strings.TrimSpace(ctx.Flag("account"))
	if ctx.FlagProvided("account") && selector == "" {
		return errors.New("empty account selector")
	}
	rows, err := h.listRecovery(ctx)
	if err != nil {
		return err
	}
	args, err := mailReadArgs(session, selector, rows)
	if err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	fmt.Fprintln(ctx.Stderr(), "Check the selected account and session on the approval page. Approval replaces the session's previous grant.")
	cmd := exec.CommandContext(bounded, "vrooli", args...)
	cmd.Stdout, cmd.Stderr = ctx.Stdout(), ctx.Stderr()
	if err := cmd.Run(); err != nil {
		return errors.New("read request unconfirmed. Check Agent Manager before retrying")
	}
	return nil
}
