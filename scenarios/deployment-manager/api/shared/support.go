package shared

// SupportWalk links a reported problem to the original failure and the latest
// attempt on that platform. Captures and observed text stay in shopper storage.
type SupportWalk struct {
	WalkID        string `json:"walk_id"`
	Version       string `json:"version"`
	Digest        string `json:"digest"`
	Shop          string `json:"shop"`
	Platform      string `json:"platform"`
	Step          string `json:"step"`
	TaskID        string `json:"task_id,omitempty"`
	State         string `json:"state"`
	LatestVersion string `json:"latest_version,omitempty"`
	LatestDigest  string `json:"latest_digest,omitempty"`
	LatestWalkID  string `json:"latest_walk_id,omitempty"`
}
