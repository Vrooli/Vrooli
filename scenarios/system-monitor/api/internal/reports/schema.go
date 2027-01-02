package reports

import _ "embed"

//go:embed schema.sql
var schemaSQL string

// Schema returns the report-owned DDL applied by System Monitor at startup.
func Schema() string { return schemaSQL }
