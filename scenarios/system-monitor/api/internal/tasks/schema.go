package tasks

import _ "embed"

//go:embed schema.sql
var schemaSQL string

//go:embed files.sql
var filesSQL string

// Schema returns the task-owned DDL applied by System Monitor at startup.
func Schema() string { return schemaSQL + filesSQL }
