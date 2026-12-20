package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliutil"
	authority "github.com/vrooli/vrooli/packages/credential-authority-go"
	credentials "github.com/vrooli/vrooli/packages/credentialclient-go"
)

// Only the human command opens this client. Never pass its credential to a
// child CLI, an agent run, an override URL, a proxy or a redirect target.
type operatorClient struct {
	ctx         context.Context
	base, token string
	http        *http.Client
}

func localOperator(ctx context.Context) (*operatorClient, error) {
	if cliutil.ConfirmLocalOwnerEligible(ctx) != nil {
		return nil, errors.New("commissioning requires the local operator terminal outside agent sessions")
	}
	p := cliutil.LookupScenarioPort(ctx, "treasury", "API_PORT", cliutil.PortCachePolicy{})
	n, err := strconv.Atoi(p.Port)
	if !p.Resolved() || err != nil || n <= 0 || n > 65535 {
		return nil, errors.New("local Treasury API unavailable")
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", n)
	if readTempoService(ctx, base).Direct != "registered" {
		return nil, errors.New("local Treasury does not have the managed Tempo rail")
	}
	a, err := authority.Default()
	if err != nil {
		return nil, errors.New("Treasury credential authority unavailable")
	}
	client, err := credentials.NewInProcess(credentials.InProcessOptions{Authority: a})
	if err != nil {
		return nil, errors.New("Treasury credential client unavailable")
	}
	token, err := client.Resolve(ctx, "vrooli/treasury", "operator-token")
	if err != nil || token == "" {
		return nil, errors.New("Treasury operator credential unavailable. Check vrooli credentials status --identity vrooli/treasury --field operator-token")
	}
	return &operatorClient{ctx, base, token, &http.Client{Transport: &http.Transport{Proxy: nil}, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func adminRPC[I, O any](c *operatorClient, procedure string, in *I, out **O) error {
	req := connect.NewRequest(in)
	req.Header().Set("X-Vrooli-Operator-Token", c.token)
	reply, err := connect.NewClient[I, O](c.http, c.base+procedure).CallUnary(c.ctx, req)
	if err != nil {
		if connect.CodeOf(err) == connect.CodeFailedPrecondition && strings.HasSuffix(procedure, "/CreateBook") {
			return errors.New("Treasury cannot create the custody book. Check for a different beneficiary in this data directory before retrying. No budget or mandate requested")
		}
		return fmt.Errorf("Treasury %s unconfirmed (%s)", procedure, connect.CodeOf(err))
	}
	*out = reply.Msg
	return nil
}
