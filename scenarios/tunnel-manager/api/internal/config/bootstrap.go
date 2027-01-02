package config

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// CloudflareBootstrapAPI is the narrow adopt-or-create seam. It keeps the
// bootstrap policy testable without making the credential authority or the
// Cloudflare HTTP transport part of the policy itself.
type CloudflareBootstrapAPI interface {
	VerifyToken(context.Context, string) error
	ListAccounts(context.Context, string) ([]CloudflareAccount, error)
	ListTunnels(context.Context, string, string) ([]CloudflareTunnel, error)
	CreateTunnel(context.Context, string, string, string) (CloudflareTunnel, error)
	ConnectorToken(context.Context, string, string, string) (string, error)
	RotateConnectorSecret(context.Context, string, string, string, string) error
}

type CloudflareAccount struct{ ID string }

type CloudflareTunnel struct {
	ID      string
	Name    string
	Deleted bool
}

type BootstrapRequest struct {
	APIToken               string
	UseStoredAPIToken      bool
	RotateConnectorToken   bool
	AccountID              string
	TunnelID               string
	TunnelName             string
	ExistingConnectorToken string
	DryRun                 bool
}

type BootstrapResult struct {
	AccountID string `json:"account_id"`
	TunnelID  string `json:"tunnel_id"`
	Adopted   bool   `json:"adopted"`
	Created   bool   `json:"created"`
	Written   bool   `json:"written"`
}

// BootstrapCloudflare validates the account before adopting or creating a
// tunnel. Fetch every derived value before writing the credential set.
func BootstrapCloudflare(ctx context.Context, api CloudflareBootstrapAPI, authority CredentialAuthority, request BootstrapRequest) (BootstrapResult, error) {
	if api == nil || authority == nil {
		return BootstrapResult{}, fmt.Errorf("Cloudflare bootstrap requires an API and credential authority")
	}
	request.APIToken = strings.TrimSpace(request.APIToken)
	if request.APIToken == "" {
		return BootstrapResult{}, fmt.Errorf("Cloudflare API token is required")
	}
	identity, err := cloudflareIdentity()
	if err != nil {
		return BootstrapResult{}, err
	}
	if err := applyConnectorHint(authority, identity, &request); err != nil {
		return BootstrapResult{}, err
	}
	account, err := bootstrapAccount(ctx, api, request)
	if err != nil {
		return BootstrapResult{}, err
	}
	result, err := bootstrapTunnel(ctx, api, account, request)
	if err != nil || request.DryRun {
		return result, err
	}
	return completeBootstrap(ctx, api, authority, identity, request.APIToken, result)
}

func completeBootstrap(ctx context.Context, api CloudflareBootstrapAPI, authority CredentialAuthority, identity credentialauthority.Identity, token string, result BootstrapResult) (BootstrapResult, error) {
	connector, err := api.ConnectorToken(ctx, token, result.AccountID, result.TunnelID)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("fetch Cloudflare connector token: %w", err)
	}
	if err := storeBootstrap(authority, identity, result, token, connector); err != nil {
		return BootstrapResult{}, err
	}
	result.Written = true
	return result, nil
}

// A connector only supplies missing coordinates. The provider must confirm
// them using the operator's API token, which we never decode.
func applyConnectorHint(authority CredentialAuthority, id credentialauthority.Identity, r *BootstrapRequest) error {
	hint := strings.TrimSpace(r.ExistingConnectorToken)
	if hint == "" {
		stored, err := optionalCredential(authority, id, "cloudflare-connector-token")
		if err != nil {
			return err
		}
		hint = stored
	}
	account, tunnel := decodeCloudflareTunnelToken(hint)
	r.AccountID = strings.TrimSpace(r.AccountID)
	r.TunnelID = strings.TrimSpace(r.TunnelID)
	if r.AccountID == "" {
		r.AccountID = account
	}
	if r.TunnelID == "" {
		r.TunnelID = tunnel
	}
	return nil
}

func bootstrapAccount(ctx context.Context, api CloudflareBootstrapAPI, request BootstrapRequest) (string, error) {
	if err := api.VerifyToken(ctx, request.APIToken); err != nil {
		return "", fmt.Errorf("verify Cloudflare API token: %w", err)
	}
	accounts, err := api.ListAccounts(ctx, request.APIToken)
	if err != nil {
		return "", fmt.Errorf("list Cloudflare accounts: %w", err)
	}
	id := request.AccountID
	if id == "" {
		if len(accounts) != 1 {
			return "", fmt.Errorf("Cloudflare bootstrap found %d accounts; supply an account id to disambiguate", len(accounts))
		}
		id = strings.TrimSpace(accounts[0].ID)
	}
	if id == "" {
		return "", fmt.Errorf("Cloudflare account id is empty")
	}
	for _, a := range accounts {
		if strings.EqualFold(strings.TrimSpace(a.ID), id) {
			return id, nil
		}
	}
	return "", fmt.Errorf("Cloudflare account %q is not visible to the supplied token", id)
}

func visibleTunnel(tunnels []CloudflareTunnel, id string) bool {
	for _, tunnel := range tunnels {
		if !tunnel.Deleted && strings.EqualFold(strings.TrimSpace(tunnel.ID), strings.TrimSpace(id)) {
			return true
		}
	}
	return false
}

func bootstrapTunnel(ctx context.Context, api CloudflareBootstrapAPI, account string, r BootstrapRequest) (BootstrapResult, error) {
	tunnels, err := api.ListTunnels(ctx, r.APIToken, account)
	if r.TunnelID != "" {
		if err != nil {
			return BootstrapResult{}, fmt.Errorf("confirm Cloudflare tunnel: %w", err)
		}
		if !visibleTunnel(tunnels, r.TunnelID) {
			return BootstrapResult{}, fmt.Errorf("Cloudflare tunnel %q is not visible in account %q", r.TunnelID, account)
		}
		return BootstrapResult{AccountID: account, TunnelID: r.TunnelID, Adopted: true}, nil
	}
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("list Cloudflare tunnels: %w", err)
	}
	return adoptOrCreateTunnel(ctx, api, account, tunnels, r)
}

func adoptOrCreateTunnel(ctx context.Context, api CloudflareBootstrapAPI, account string, tunnels []CloudflareTunnel, r BootstrapRequest) (BootstrapResult, error) {
	name := strings.TrimSpace(r.TunnelName)
	if name == "" {
		name = "vrooli"
	}
	for _, tunnel := range tunnels {
		if !tunnel.Deleted && strings.EqualFold(strings.TrimSpace(tunnel.Name), name) {
			return tunnelResult(account, tunnel, true)
		}
	}
	if r.DryRun {
		return BootstrapResult{AccountID: account}, nil
	}
	tunnel, err := api.CreateTunnel(ctx, r.APIToken, account, name)
	if err != nil {
		return BootstrapResult{}, fmt.Errorf("create Cloudflare tunnel: %w", err)
	}
	return tunnelResult(account, tunnel, false)
}

func tunnelResult(account string, tunnel CloudflareTunnel, adopted bool) (BootstrapResult, error) {
	id := strings.TrimSpace(tunnel.ID)
	if id == "" {
		return BootstrapResult{}, fmt.Errorf("Cloudflare tunnel id is empty")
	}
	return BootstrapResult{AccountID: account, TunnelID: id, Adopted: adopted, Created: !adopted}, nil
}

func optionalCredential(authority CredentialAuthority, id credentialauthority.Identity, field string) (string, error) {
	value, err := authority.Resolve(id, field)
	if errors.Is(err, credentialauthority.ErrUnconfigured) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read Cloudflare credential %s: %w", field, err)
	}
	return value, nil
}

type bootstrapValue struct{ field, value string }

func storeBootstrap(authority CredentialAuthority, id credentialauthority.Identity, result BootstrapResult, token, connector string) error {
	values := []bootstrapValue{
		{"cloudflare-api-token", token},
		{"cloudflare-account-id", result.AccountID},
		{"cloudflare-tunnel-id", result.TunnelID},
		{"cloudflare-connector-token", strings.TrimSpace(connector)},
	}
	// A failed read is not proof of absence. Never roll back by deleting an
	// unreadable credential, or change fields whose writes were never attempted.
	previous := make(map[string]string, len(values))
	for _, v := range values {
		if v.value == "" {
			return fmt.Errorf("Cloudflare bootstrap returned an empty %s", v.field)
		}
		old, err := authority.Resolve(id, v.field)
		if errors.Is(err, credentialauthority.ErrUnconfigured) {
			continue
		}
		if err != nil {
			return fmt.Errorf("read Cloudflare bootstrap credential %s: %w", v.field, err)
		}
		previous[v.field] = old
	}
	for i, v := range values {
		if err := authority.Put(id, v.field, v.value); err != nil {
			restoreErr := restoreBootstrap(authority, id, values[:i+1], previous)
			return errors.Join(fmt.Errorf("write Cloudflare bootstrap credential %s: %w", v.field, err), restoreErr)
		}
	}
	return nil
}

func restoreBootstrap(authority CredentialAuthority, id credentialauthority.Identity, attempted []bootstrapValue, previous map[string]string) error {
	var failures []error
	for _, v := range attempted {
		var err error
		if old, ok := previous[v.field]; ok {
			err = authority.Put(id, v.field, old)
		} else {
			err = authority.Delete(id, v.field)
		}
		if err != nil && !errors.Is(err, credentialauthority.ErrUnconfigured) {
			failures = append(failures, fmt.Errorf("restore Cloudflare credential %s: %w", v.field, err))
		}
	}
	return errors.Join(failures...)
}

// decodeCloudflareTunnelToken extracts only the non-secret account and tunnel
// coordinates from the connector token formats emitted by cloudflared. It is
// best-effort: API discovery remains authoritative and malformed tokens are
// simply ignored rather than becoming an alternate credential source.
func decodeCloudflareTunnelToken(token string) (accountID, tunnelID string) {
	candidates := []string{token}
	parts := strings.Split(token, ".")
	if len(parts) >= 2 {
		candidates = append(candidates, parts[1])
	}
	for _, candidate := range candidates {
		for _, encoding := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.RawStdEncoding, base64.StdEncoding} {
			decoded, err := encoding.DecodeString(strings.TrimSpace(candidate))
			if err != nil {
				continue
			}
			var payload struct {
				AccountID string `json:"a"`
				TunnelID  string `json:"t"`
			}
			if json.Unmarshal(decoded, &payload) == nil && strings.TrimSpace(payload.AccountID) != "" && strings.TrimSpace(payload.TunnelID) != "" {
				return strings.TrimSpace(payload.AccountID), strings.TrimSpace(payload.TunnelID)
			}
		}
	}
	return "", ""
}
