package gmail

import (
	"context"
	"errors"
	"strings"
)

var errBoundMailbox = errors.New("bound mailbox unavailable")

// boundMailbox resolves exactly one local, current Gmail binding before the
// caller asks Hub to independently revalidate it. It returns no credentials.
func boundMailbox(ctx context.Context, db BindingDB, binding string) (string, string, error) {
	rows, err := db.QueryContext(ctx, `SELECT b.owner_subject,b.connection_id FROM mail_account_bindings b JOIN mail_accounts a ON a.id=b.account_id AND a.binding_id=b.binding_id WHERE b.binding_id=? AND a.provider='gmail'`, binding)
	if err != nil {
		return "", "", errBoundMailbox
	}
	defer rows.Close()
	var owner, connection string
	if !rows.Next() || rows.Scan(&owner, &connection) != nil || strings.TrimSpace(owner) == "" || strings.TrimSpace(connection) == "" || rows.Next() || rows.Err() != nil {
		return "", "", errBoundMailbox
	}
	if err = rows.Close(); err != nil {
		return "", "", errBoundMailbox
	}
	return owner, connection, nil
}
