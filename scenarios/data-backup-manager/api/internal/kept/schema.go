package kept

import _ "embed"

//go:embed schema.sql
var schemaSQL string

// Schema is the kept domain's part of the database.
func Schema() string { return schemaSQL }
