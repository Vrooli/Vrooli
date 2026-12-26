// Package browserbase defines the metadata-only grant between Integration Hub
// and its co-installed Device Control owner. No key or provider URL crosses IPC.
package browserbase

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/localhttp"
)

const (
	Path     = "/api/v1/internal/device-control/browserbase"
	Scenario = "device-control"
	Binding  = "local-browser"
	Scope    = "browser-sessions"
)

var (
	connectionID   = regexp.MustCompile(`^[a-zA-Z0-9][-a-zA-Z0-9._]{0,127}$`)
	digest         = regexp.MustCompile(`^[0-9a-f]{32}$`)
	ErrUnavailable = errors.New("Browserbase connection unavailable")
)

type Request struct {
	ConnectionID string `json:"connection_id"`
}

func (r Request) Valid() bool { return connectionID.MatchString(r.ConnectionID) }

// Grant pins the owner, connection, grant generation and active key version.
// Keep it server-side. Rebinding the same connection mints a fresh grant ID.
type Grant struct {
	ConnectionID string `json:"connection_id"`
	OwnerDigest  string `json:"owner_digest"`
	ID           string `json:"grant_id"`
	Version      string `json:"credential_version"`
}

// Reference constructs only Integration Hub's per-owner API-key address.
// An arbitrary credential path is never accepted over the wire.
func (g Grant) Reference() (string, error) {
	if !(Request{g.ConnectionID}).Valid() || !digest.MatchString(g.OwnerDigest) || !digest.MatchString(g.ID) || g.Version == "" || len(g.Version) > 128 || strings.ContainsAny(g.Version, " \r\n\t\x00") {
		return "", ErrUnavailable
	}
	id := sha256.Sum256([]byte(g.ConnectionID))
	return "vrooli/integration-hub/owners/" + g.OwnerDigest + "/connections/" + hex.EncodeToString(id[:16]), nil
}

// LocalResolver targets only the co-installed variant. A staged Device Control
// instance without a staged Integration Hub cannot resolve live paid accounts.
func LocalResolver() Resolver {
	return Resolver{Transport: localhttp.NewTransport(localhttp.ScenarioNamespace("integration-hub"), false)}
}

type Resolver struct{ Transport http.RoundTripper }

func (c Resolver) Resolve(ctx context.Context, id string) (Grant, error) {
	input := Request{id}
	if c.Transport == nil || !input.Valid() {
		return Grant{}, ErrUnavailable
	}
	body, _ := json.Marshal(input)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, localhttp.BaseURL+Path, bytes.NewReader(body))
	if err != nil {
		return Grant{}, ErrUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	// A single owner-only round trip, without redirects or a network fallback.
	res, err := c.Transport.RoundTrip(req)
	if err != nil {
		return Grant{}, ErrUnavailable
	}
	defer res.Body.Close()
	var g Grant
	d := json.NewDecoder(io.LimitReader(res.Body, 2048))
	d.DisallowUnknownFields()
	if res.StatusCode != http.StatusOK || d.Decode(&g) != nil || d.Decode(new(any)) != io.EOF || g.ConnectionID != id {
		return Grant{}, ErrUnavailable
	}
	if _, err := g.Reference(); err != nil {
		return Grant{}, err
	}
	return g, nil
}
