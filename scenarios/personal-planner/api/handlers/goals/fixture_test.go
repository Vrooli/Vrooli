package goals

import (
	"personal-planner/internal/focus"
	"personal-planner/internal/work"
)

// testSchema is Goals' schema with the real Focus and Work tables it reads.
func testSchema() string { return focus.Schema() + "\n" + work.Schema() + "\n" + Schema() }
