// Package evidence owns the observations shared by model selection, measured
// waits, quality reports, model storage, ratings and blind comparisons.
package evidence

import _ "embed"

//go:embed schema.sql
var schema string

func Schema() string { return schema }
