package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/api-core/workspaceipc"
)

// chromeStudioInviteTimeout bounds the Device Control mint without holding the
// owner's share request open.
const chromeStudioInviteTimeout = 8 * time.Second

// chromeStudioInvite is the owner-scoped, one-time request Device Control mints
// for the owner's own Chrome tab. Web Console relays only the pairing code and
// the bridge origin to the extension. It never holds the resulting tab lease,
// and the share needs no agent run.
type chromeStudioInvite struct {
	ID      string    `json:"id"`
	Origin  string    `json:"bridge_origin"`
	Code    string    `json:"pairing_code"`
	Expires time.Time `json:"expires_at"`
}

// chromeSharing mints studio invites for the verified owner through the Device
// Control workspace transport. The owner key is the same partition Device
// Control and Web Console already use for every browser target.
type chromeSharing struct {
	client *http.Client
}

func newChromeSharing() *chromeSharing {
	return &chromeSharing{client: workspaceipc.NewClient("device-control", chromeStudioInviteTimeout)}
}

func (c *chromeSharing) invite(ctx context.Context, owner string) (chromeStudioInvite, bool) {
	if c == nil || c.client == nil || owner == "" {
		return chromeStudioInvite{}, false
	}
	ctx, cancel := context.WithTimeout(ctx, chromeStudioInviteTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, workspaceipc.BaseURL+browserTargetsPath+"/chrome", nil)
	if err != nil {
		return chromeStudioInvite{}, false
	}
	// The gateway keys the invite to the owner that will view the tab.
	request.Header.Set("X-Browser-Target-Owner", owner)
	response, err := c.client.Do(request)
	if err != nil {
		return chromeStudioInvite{}, false
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return chromeStudioInvite{}, false
	}
	var invite chromeStudioInvite
	if json.NewDecoder(io.LimitReader(response.Body, 4<<10)).Decode(&invite) != nil {
		return chromeStudioInvite{}, false
	}
	if invite.ID == "" || invite.Code == "" || invite.Origin == "" || !invite.Expires.After(time.Now()) {
		return chromeStudioInvite{}, false
	}
	return invite, true
}
