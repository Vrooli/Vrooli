package access

import _ "embed"

//go:embed schema.sql
var schemaSQL string

// Schema returns the access domain's tables.
func Schema() string { return schemaSQL }
