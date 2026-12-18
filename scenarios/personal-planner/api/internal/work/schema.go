package work

import (
	_ "embed"
	"personal-planner/internal/sessionpolicy"
	"personal-planner/internal/workdeps"
)

//go:embed schema.sql
var schemaSQL string

func Schema() string { return schemaSQL + "\n" + workdeps.Schema() + "\n" + sessionpolicy.Schema() }
