package access

import _ "embed"

//go:embed schema.sql
var schemaSQL string

// Schema returns the access domain's SQL contribution.
func Schema() string { return schemaSQL }
