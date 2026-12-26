package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/secrets-manager-native-host/protocol"
)

var errDeviceRequired = errors.New("pair this browser")

type devicePair struct {
	ID         string    `json:"id"`
	Code       string    `json:"code"`
	ClaimToken string    `json:"claim_token"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// A browser installation may opt into a private localhost vault. The native
// process owns the revocable device identity. Content scripts and Chrome
// storage receive neither the claim token nor the device token.
type hostConfig struct {
	ProjectTransport bool   `json:"project_transport,omitempty"`
	URL              string `json:"url"`
	Device           string `json:"device_token,omitempty"`
}

func configPath() string {
	root, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(root, "vrooli", "secrets-manager", "browser.json")
}
func localVault(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && u.Port() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == ""
}
func loadConfig() hostConfig {
	path := configPath()
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 4096 {
		return hostConfig{}
	}
	raw, err := os.ReadFile(path)
	var c hostConfig
	if err != nil || json.Unmarshal(raw, &c) != nil || !localVault(c.URL) {
		return hostConfig{}
	}
	return c
}
func (c hostConfig) save() error {
	if !localVault(c.URL) || c.Device == "" || configPath() == "" {
		return protocol.ErrUnauthorized
	}
	path := configPath()
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".pair-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(c)
	closeErr := file.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func (a *httpAuthority) pair(ctx context.Context, operation string) (map[string]string, error) {
	if !localVault(a.baseURL) {
		return nil, protocol.ErrUnauthorized
	}
	if operation == "pair" {
		var pending devicePair
		if err := a.call(ctx, "", "", "/api/v1/devices/pair", map[string]string{"kind": "extension"}, &pending); err != nil {
			return nil, err
		}
		if pending.ClaimToken == "" || pending.Code == "" || !validID(pending.ID) || !pending.ExpiresAt.After(time.Now()) {
			return nil, protocol.ErrUnauthorized
		}
		a.pending = pending
		return map[string]string{"code": pending.Code}, nil
	}
	p := a.pending
	if p.ClaimToken == "" || !p.ExpiresAt.After(time.Now()) {
		return nil, protocol.ErrUnauthorized
	}
	var result struct {
		Device string `json:"device_token"`
	}
	if err := a.call(ctx, "", "", "/api/v1/devices/pair/"+p.ID+"/claim", map[string]string{"claim_token": p.ClaimToken}, &result); err != nil {
		return nil, err
	}
	if result.Device == "" {
		return map[string]string{"status": "pending"}, nil
	}
	a.pending = devicePair{}
	if err := (hostConfig{URL: a.baseURL, Device: result.Device}).save(); err != nil {
		return nil, protocol.ErrAuthorityUnavailable
	}
	a.transportToken = result.Device
	return map[string]string{"status": "joined"}, nil
}
func validID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/?#%\\")
}
