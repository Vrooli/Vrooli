package requests

import _ "embed"

//go:embed schema.sql
var schema string

// Schema is the time request tables.
func Schema() string { return schema }
