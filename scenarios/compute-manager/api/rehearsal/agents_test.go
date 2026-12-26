//go:build rehearsal && linux

package rehearsal

import (
	"net/http"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	rentalconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental/rental_v1connect"
)

// Somebody who only says they are an agent buys nothing, and is never taken
// for the person whose computer it is. A review is open to anyone here: it
// holds and buys nothing.
func TestAnAgentThatCannotProveItself(real *testing.T) {
	p := ready(real)
	agent := rentalconnect.NewRentalServiceClient(http.DefaultClient, p.api)
	seen := must[*rentalv1.Review](p)(p.review(rent(small, "Mine", time.Hour)))
	press := connect.NewRequest(&rentalv1.ApplyChangeRequest{Digest: seen.GetDigest(), IdempotencyKey: uuid.NewString()})
	press.Header().Set("X-Agent-Identity-Token", "not-a-token")
	if _, err := agent.ApplyChange(p.Context(), press); err == nil {
		p.Errorf("an agent nobody knows pressed a person's button")
	}
	if n := len(p.cloud(hetzner).Writes); n != 0 {
		p.Errorf("the provider was asked %d times", n)
	}
	// Without the app that holds agents' money, the page says so.
	allowed := must[*connect.Response[accountsv1.ListAgentAllowancesResponse]](p)(p.accounts.ListAgentAllowances(p.Context(), connect.NewRequest(&accountsv1.ListAgentAllowancesRequest{}))).Msg
	if allowed.GetUnavailableReason() == "" || len(allowed.GetAllowances()) != 0 {
		p.Errorf("without Treasury agents may spend: %v", allowed)
	}
	p.agree()
}
