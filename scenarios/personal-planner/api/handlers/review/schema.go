package review

import (
	"personal-planner/internal/estimates"
	r "personal-planner/internal/review"
)

// Schema registers Review's tables and the estimate padding settings it serves.
func Schema() string { return r.Schema() + "\n" + estimates.Schema() }
