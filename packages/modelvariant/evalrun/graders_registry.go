package evalrun

// GraderDescriptor documents one deterministic grader kind that a suite may
// name. The registry is the operator-facing SSOT: a suite that names an
// unknown kind is rejected by newGraders, and `evaluation graders` lists
// exactly the kinds the runner can execute.
type GraderDescriptor struct {
	Kind        string `json:"kind"`
	Description string `json:"description"`
	Value       string `json:"value,omitempty"`
}

// GraderRegistry returns every implemented grader kind in a stable order.
func GraderRegistry() []GraderDescriptor {
	return []GraderDescriptor{
		{Kind: "exact", Description: "Trimmed output equals the value; set ignore_case to compare case-insensitively.", Value: "expected string"},
		{Kind: "contains", Description: "Output contains the value; set ignore_case for a case-insensitive substring.", Value: "required substring"},
		{Kind: "regex", Description: "Go regular expression matches anywhere in the output.", Value: "regular expression"},
		{Kind: "json_schema", Description: "The first JSON object in the output validates against the value schema.", Value: "JSON Schema"},
		{Kind: "numeric", Description: "The first number in the output is within tolerance of the value.", Value: "expected number"},
		{Kind: "command", Description: "Runs the command with the output on stdin; exit 0 passes.", Value: "argv array"},
		{Kind: "rewrite_v2", Description: "Constrained rewrite with preserved menu paths, emphasized labels, links and privacy statements."},
		{Kind: "rewrite_v1", Description: "Check an English rewrite for changed wording, preserved numeric, date, qualification and code anchors, shared vocabulary and filler phrases."},
		{Kind: "slop", Description: "Fails when the output contains a configured filler phrase; the built-in rubric is SlopPhrases().", Value: "optional comma-separated extra phrases"},
		{Kind: "detector", Description: "Fails when the output reads AI-generated to the local prosedetect detector; too-short output fails closed because it cannot be certified human. value optionally names a fitted calibration JSON file (else the suite's detector_calibration, else the shipped prior).", Value: "optional calibration path"},
	}
}

// SlopPhrases returns the built-in deterministic filler rubric. A caller may
// copy it, but mutations must not change the runner's rubric.
func SlopPhrases() []string {
	return append([]string(nil), slopPhrases...)
}
