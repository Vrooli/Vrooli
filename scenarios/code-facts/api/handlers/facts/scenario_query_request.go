package facts

// scenarioQueryRequest is the common JSON input shape for bounded source
// analyses that accept one query, one scenario, and an optional result limit.
type scenarioQueryRequest struct {
	Query    string `json:"query"`
	Scenario string `json:"scenario"`
	Limit    int    `json:"limit"`
}
