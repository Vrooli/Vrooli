package accounts

import _ "embed"

//go:embed schema.sql
var schema string

// Schema is the account domain's declarative storage contribution.
func Schema() string { return schema }
