package agentaccess

import (
	"context"
	"errors"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"testing"
)

func TestPairingRequiresSameTabDocumentAcrossReconnect(t *testing.T) {
	e := &entry{sessionID: "s", tabID: "17", tabURL: "https://example.org/login", socketConnected: true}
	b := &Broker{entries: map[string]*entry{"s": e}}
	if err := b.confirmDocument(e, "17", "doc", "https://example.org"); !errors.Is(err, errReconnect) || e.socketConnected || e.continuityVerified {
		t.Fatal("first lease cannot authorize observation", err)
	}
	for _, tc := range [][3]string{{"18", "doc", "https://example.org"}, {"17", "new", "https://example.org"}, {"17", "doc", "https://example.net"}, {"17", "", "https://example.org"}} {
		if b.confirmDocument(e, tc[0], tc[1], tc[2]) == nil || e.continuityVerified {
			t.Fatal("accepted a different document", tc)
		}
	}
	if err := b.confirmDocument(e, "17", "doc", "https://example.org"); err != nil || !e.continuityVerified {
		t.Fatal(err)
	}
}

func TestBridgeBudgetRequiresBoundOwnerAndStopsAtLimit(t *testing.T) {
	e := &entry{backend: "user_attached", sessionID: "s", ownerID: "o", leaseID: "l"}
	req := sessionpermission.ActionRequest{SessionID: "s", OwnerID: "o", LeaseID: "l"}
	meter := bridgeTransferBudget{}
	ctx := context.WithValue(context.Background(), selectedTabUsage{}, e)
	if meter.AuthorizeBrowserBytes(ctx, req, 100) != nil {
		t.Fatal("fresh lease rejected")
	}
	e.evidenceBytes = 100
	if !errors.Is(meter.AuthorizeBrowserBytes(ctx, req, 100), ErrBrowserTransferBudgetExceeded) {
		t.Fatal("budget ignored")
	}
	req.LeaseID = "another"
	if meter.AuthorizeBrowserBytes(ctx, req, 500) == nil {
		t.Fatal("wrong lease accepted")
	}
}
