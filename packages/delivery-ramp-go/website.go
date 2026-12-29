package deliveryramp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
)

type WebsiteClient struct {
	Request func(context.Context, string, string, any) ([]byte, error)
}
type RemoteProfile struct {
	ID      int64  `json:"id"`
	Tag     string `json:"tag"`
	APIBase string `json:"api_base"`
	Status  string `json:"status"`
}

func (c WebsiteClient) ListRemoteProfiles(ctx context.Context) ([]RemoteProfile, error) {
	body, err := c.Request(ctx, "GET", "/api/v1/admin/remote-profiles", nil)
	if err != nil {
		return nil, fmt.Errorf("list remote profiles: %w", err)
	}
	var profiles []RemoteProfile
	if err := json.Unmarshal(body, &profiles); err == nil {
		return profiles, nil
	}
	var wrapped struct {
		Profiles []RemoteProfile `json:"profiles"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return nil, fmt.Errorf("decode remote profiles: %w", err)
	}
	return wrapped.Profiles, nil
}

// ProxyRequest sends one LPBS operation through the named site. The proxy
// validates path and query separately, so URL parameters must remain typed.
func (c WebsiteClient) ProxyRequest(ctx context.Context, profileTag, method, path string, payload interface{}) ([]byte, error) {
	profileID, err := c.ResolveProfileID(ctx, profileTag)
	if err != nil {
		return nil, err
	}

	route, err := url.ParseRequestURI(path)
	if err != nil || route.IsAbs() || route.Host != "" {
		return nil, fmt.Errorf("expected relative website route")
	}
	query, err := url.ParseQuery(route.RawQuery)
	if err != nil {
		return nil, err
	}
	args := map[string]string{}
	for key, values := range query {
		if len(values) != 1 {
			return nil, fmt.Errorf("duplicate website parameter %q", key)
		}
		args[key] = values[0]
	}
	proxyPayload := map[string]interface{}{
		"method": method,
		"path":   route.Path, "query": args,
	}
	if payload != nil {
		payloadBytes, err := json.Marshal(payload)
		if err != nil {
			return nil, fmt.Errorf("encode proxy body: %w", err)
		}
		headers := map[string]string{"Content-Type": "application/json"}
		proxyPayload["headers"] = headers
		proxyPayload["body"] = json.RawMessage(payloadBytes)
	}

	return c.Request(ctx, "POST",
		"/api/v1/admin/remote-profiles/"+url.PathEscape(profileID)+"/proxy",
		proxyPayload)
}

// ResolveProfileID looks up a remote profile by tag and returns its ID as a string.
func (c WebsiteClient) ResolveProfileID(ctx context.Context, profileTag string) (string, error) {
	profiles, err := c.ListRemoteProfiles(ctx)
	if err != nil {
		return "", err
	}
	for _, p := range profiles {
		if p.Tag == profileTag {
			return fmt.Sprintf("%d", p.ID), nil
		}
	}
	return "", fmt.Errorf("remote profile %q not found", profileTag)
}
