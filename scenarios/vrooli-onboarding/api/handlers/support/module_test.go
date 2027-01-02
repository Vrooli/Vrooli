package support

import (
	"errors"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/support"
)

func TestSupportResponsesStayPrivate(t *testing.T) {
	view := support.View{SignedIn: true, Support: entitlementclient.Support{Supporter: true, Through: "plan", CheckedAt: time.Now()}}
	got, err := answer(view, nil)
	if err != nil || !got.Msg.GetSupporter() || got.Msg.GetThrough() != "plan" || got.Msg.GetCheckedAt() == nil || got.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("plan response: %+v, %v", got, err)
	}
	_, err = answer(view, errors.Join(support.ErrUnreachable, errors.New("private detail")))
	if connect.CodeOf(err) != connect.CodeUnavailable || strings.Contains(err.Error(), "private detail") {
		t.Errorf("refresh failure: %v", err)
	}
	_, err = answer(view, errors.New("private path"))
	if connect.CodeOf(err) != connect.CodeInternal || strings.Contains(err.Error(), "private path") {
		t.Errorf("invitation failure: %v", err)
	}
}
