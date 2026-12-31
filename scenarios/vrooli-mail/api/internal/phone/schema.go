package phone

import _ "embed"

//go:embed schema.sql
var schema string

// Schema is the phone channel's declarative storage contribution.
func Schema() string { return schema }
