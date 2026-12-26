package timing

import _ "embed"

//go:embed schema.sql
var schemaSQL string

// Schema returns the timing tables.
func Schema() string { return schemaSQL }
