package bindings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/browserworkflow"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
	programbindings "program-runtime/internal/bindings"
	"program-runtime/internal/programs"
)

const (
	browserGrantReceiptHeader = "X-Vrooli-Browser-Grant-Receipt"
	browserContextPath        = "/api/v1/browser/resolve-context"
	maxBrowserContextBytes    = 16 << 10
)

func IsBrowserSessionBindingID(id string) bool {
	_, ok := programs.LookupBrowserBinding(id)
	return ok
}

type browserContext struct {
	CallerID     string          `json:"caller_id"`
	RunID        string          `json:"run_id"`
	GrantReceipt string          `json:"grant_receipt"`
	Harness      string          `json:"harness"`
	Capability   json.RawMessage `json:"capability"`
}

// browserCapability is the minimum persisted AM contract required to relay
// the opaque receipt. The grant remains invocation-local and Device Control revalidates
// it on every call; this check prevents a generic or incomplete AM context
// response from being treated as browser authority.
type browserCapability struct {
	Enabled      bool   `json:"enabled"`
	GrantReceipt string `json:"grantReceipt"`
	Mode         string `json:"mode"`
	Permissions  struct {
		ProfileID   string `json:"profileId"`
		ProfileMode string `json:"profileMode"`
	} `json:"permissions"`
}

// WorkflowTokens supplies only the dedicated browser workflow service role.
type WorkflowTokens interface {
	Token(context.Context) (string, error)
}

// NewBrowserContextRequestPreparer resolves a fresh grant for each approved
// browser binding. Only a typed workflow procedure at the discovered Device
// Control origin can also receive Program Runtime's scoped service identity.
func NewBrowserContextRequestPreparer(client *http.Client, resolveURL func(context.Context, string) (string, error), workflowTokens WorkflowTokens) programbindings.OutboundRequestPreparer {
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second}
	}
	return func(ctx context.Context, bindingID string, downstream *http.Request) error {
		workflow, scoped := browserworkflow.Lookup(bindingID)
		if !scoped && !IsBrowserSessionBindingID(bindingID) {
			return nil
		}
		if resolveURL == nil || downstream == nil || downstream.URL == nil || downstream.Header == nil {
			return errors.New("browser request or resolver is unavailable")
		}
		for _, name := range []string{cliutil.HeaderAgentIdentityToken, browserGrantReceiptHeader, "Authorization"} {
			if len(downstream.Header.Values(name)) != 0 {
				return errors.New("browser proof headers must be server-derived")
			}
		}
		if scoped {
			raw, err := resolveURL(ctx, "device-control")
			origin, parseErr := discovery.ParseHTTPOrigin(raw)
			if err != nil || parseErr != nil || downstream.Method != http.MethodPost ||
				downstream.URL.String() != origin.String()+workflow.Procedure ||
				(downstream.Host != "" && downstream.Host != origin.Host) {
				return errors.New("browser workflow binding does not match Device Control procedure")
			}
			if workflowTokens == nil {
				return errors.New("browser workflow service identity unavailable")
			}
		}
		caller := provenance.FromContext(ctx)
		token := provenance.ForwardedIdentityToken(ctx)
		if token == "" || !caller.IsVerifiedAgent() || strings.TrimSpace(caller.RunID) == "" {
			return errors.New("verified browser caller identity is required")
		}
		base, err := resolveURL(ctx, "agent-manager")
		origin, parseErr := discovery.ParseHTTPOrigin(base)
		if err != nil || parseErr != nil {
			return errors.New("Agent Manager browser context is unavailable")
		}
		resolveReq, err := http.NewRequestWithContext(ctx, http.MethodPost, origin.String()+browserContextPath, http.NoBody)
		if err != nil {
			return errors.New("could not create Agent Manager browser context request")
		}
		resolveReq.Header.Set(cliutil.HeaderAgentIdentityToken, token)
		resolveReq.Header.Set("Accept", "application/json")
		resolverClient := *client
		resolverClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		response, err := resolverClient.Do(resolveReq)
		if err != nil {
			return errors.New("Agent Manager browser context request failed")
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("Agent Manager browser context denied with status %d", response.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, maxBrowserContextBytes+1))
		if err != nil || len(body) > maxBrowserContextBytes {
			return errors.New("Agent Manager browser context response is invalid")
		}
		var resolved browserContext
		// Resolve-context also carries optional owner, expiry and console metadata.
		// Project only the proof fields we verify below. Never forward the body.
		if err := json.Unmarshal(body, &resolved); err != nil {
			return errors.New("Agent Manager browser context response is invalid")
		}
		if strings.TrimSpace(resolved.CallerID) == "" || strings.TrimSpace(resolved.RunID) == "" || strings.TrimSpace(resolved.GrantReceipt) == "" {
			return errors.New("Agent Manager browser context is incomplete")
		}
		if resolved.RunID != caller.RunID || resolved.CallerID != "run:"+caller.RunID {
			return errors.New("Agent Manager browser context does not match the verified caller")
		}
		var capability browserCapability
		if len(resolved.Capability) == 0 || json.Unmarshal(resolved.Capability, &capability) != nil ||
			!capability.Enabled || strings.TrimSpace(capability.GrantReceipt) == "" ||
			capability.GrantReceipt != resolved.GrantReceipt || strings.TrimSpace(capability.Mode) == "" ||
			strings.TrimSpace(capability.Permissions.ProfileID) == "" || strings.TrimSpace(capability.Permissions.ProfileMode) == "" {
			return errors.New("Agent Manager browser capability is incomplete or mismatched")
		}
		if scoped {
			bearer, err := workflowTokens.Token(ctx)
			if err != nil || bearer == "" || strings.ContainsAny(bearer, ", \t\r\n") {
				return errors.New("browser workflow service identity unavailable")
			}
			downstream.Header.Set("Authorization", "Bearer "+bearer)
		}
		downstream.Header.Set(cliutil.HeaderAgentIdentityToken, token)
		downstream.Header.Set(browserGrantReceiptHeader, resolved.GrantReceipt)
		return nil
	}
}
