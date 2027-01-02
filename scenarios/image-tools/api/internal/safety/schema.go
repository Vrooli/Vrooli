package safety

import _ "embed"

//go:embed schema.sql
var schemaSQL string

// Schema contributes the owner-scoped receipts, origins, agreements,
// settings and checker feedback. Existing affirmation logs remain archival.
func Schema() string { return schemaSQL }
