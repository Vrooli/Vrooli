package shared

import "errors"

// Only these owner decisions may cross the repair boundary. Remote messages
// can contain identity data and should never become a shopper-facing error.
var (
	ErrRepairApproval = errors.New("Agent Manager needs your approval. Review the request before trying again.")
	ErrRepairRefused  = errors.New("Agent Manager declined the task. Check your permissions before trying again.")
)
