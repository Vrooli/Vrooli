package driver

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

// TransferBytes reads cumulative HTTP transfer sizes for the leased context.
// A missing counter (older driver) must never be interpreted as zero use.
func (c *Client) TransferBytes(ctx context.Context, sessionID, executionID, leaseID string) (int64, error) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(executionID) == "" || strings.TrimSpace(leaseID) == "" {
		return 0, errors.New("transfer accounting requires a session, execution and lease")
	}
	query := url.Values{"execution_id": {executionID}, "lease_id": {leaseID}}
	var status struct {
		Bytes  *int64 `json:"transfer_bytes"`
		Errors *int64 `json:"transfer_errors"`
	}
	if err := c.get(ctx, "/session/"+url.PathEscape(sessionID)+"/status?"+query.Encode(), &status); err != nil {
		return 0, err
	}
	if status.Bytes == nil || *status.Bytes < 0 || status.Errors == nil || *status.Errors != 0 {
		return 0, errors.New("driver transfer accounting is incomplete")
	}
	return *status.Bytes, nil
}
