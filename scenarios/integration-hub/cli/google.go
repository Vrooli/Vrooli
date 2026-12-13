package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// googleCommand exposes the owner-authorized Hub operations without handling
// Google credentials or automatically opening an authorization URL.
func googleCommand(ctx context.Context, client *http.Client, base, assertion string, args []string) (any, error) {
	if len(args) == 0 {
		return nil, errors.New("google requires profile-get, profile-put, start, candidate-list, candidate-get, or candidate-select")
	}
	fs := flag.NewFlagSet("google "+args[0], flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	id := fs.String("id", "", "profile or candidate ID")
	after := fs.String("after", "", "candidate ID from previous page")
	kind := fs.String("kind", "", "web or desktop")
	clientID := fs.String("client-id", "", "Google OAuth client ID")
	redirect := fs.String("redirect-uri", "", "registered callback URI")
	withSend := fs.Bool("request-send-access", false, "request the additional Gmail send scope")
	withModify := fs.Bool("request-modify-access", false, "request the additional Gmail modify scope")
	reauthorize := fs.Bool("reauthorize", false, "request Google consent again for a replacement credential")
	if err := fs.Parse(args[1:]); err != nil {
		return nil, err
	}
	if fs.NArg() != 0 || (args[0] != "candidate-list" && strings.TrimSpace(*id) == "") {
		return nil, errors.New("an ID and no positional arguments are required")
	}
	method, path := "", ""
	var body any
	switch args[0] {
	case "profile-get":
		method, path = http.MethodGet, "/google/client-profile"
	case "profile-put":
		if *kind == "" || *clientID == "" || *redirect == "" {
			return nil, errors.New("profile-put requires --kind, --client-id and --redirect-uri")
		}
		method, path, body = http.MethodPut, "/google/client-profile", map[string]any{"id": *id, "kind": *kind, "client_id": *clientID, "redirect_uri": *redirect}
	case "start":
		method, path, body = http.MethodPost, "/google/oauth/start", map[string]any{"profile_id": *id, "request_send_access": *withSend, "request_modify_access": *withModify, "reauthorize": *reauthorize}
	case "candidate-get":
		method, path = http.MethodGet, "/google/oauth/candidate"
	case "candidate-list":
		method, path = http.MethodGet, "/google/oauth/candidates"
	case "candidate-select":
		method, path, body = http.MethodPost, "/google/oauth/candidate", map[string]any{"candidate_id": *id}
	default:
		return nil, errors.New("unknown google operation")
	}
	endpoint, err := url.Parse(strings.TrimRight(base, "/") + path)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil {
		return nil, errors.New("invalid Integration Hub API base")
	}
	if method == http.MethodGet && args[0] != "candidate-list" {
		query := endpoint.Query()
		query.Set("id", *id)
		endpoint.RawQuery = query.Encode()
	}
	if args[0] == "candidate-list" && *after != "" {
		query := endpoint.Query()
		query.Set("after", *after)
		endpoint.RawQuery = query.Encode()
	}
	return hubJSON(ctx, client, method, endpoint.String(), assertion, body)
}

func hubJSON(ctx context.Context, client *http.Client, method, endpoint, assertion string, body any) (any, error) {
	var reader io.Reader
	if body != nil {
		raw, e := json.Marshal(body)
		if e != nil {
			return nil, e
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if assertion != "" {
		req.Header.Set("Cf-Access-Jwt-Assertion", assertion)
	}
	if client == nil {
		return nil, errors.New("HTTP client unavailable")
	}
	copyClient := *client
	copyClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := copyClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Integration Hub request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("Integration Hub returned HTTP %d", response.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return nil, errors.New("Integration Hub response unavailable")
	}
	var result any
	if json.Unmarshal(raw, &result) != nil {
		return nil, errors.New("invalid Integration Hub response")
	}
	return result, nil
}
