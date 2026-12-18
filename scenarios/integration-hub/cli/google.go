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
	input, err := parseGoogleArgs(args)
	if err != nil {
		return nil, err
	}
	method, path, body, err := googleOperation(args[0], input)
	if err != nil {
		return nil, err
	}
	endpoint, err := googleEndpoint(base, args[0], path, input)
	if err != nil {
		return nil, err
	}
	return hubJSON(ctx, client, method, endpoint, assertion, body)
}

type googleInput struct {
	id, after, kind, clientID, redirect string
	withSend, withModify, reauthorize   bool
}

func parseGoogleArgs(args []string) (googleInput, error) {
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
		return googleInput{}, err
	}
	if fs.NArg() != 0 || (args[0] != "candidate-list" && strings.TrimSpace(*id) == "") {
		return googleInput{}, errors.New("an ID and no positional arguments are required")
	}
	return googleInput{*id, *after, *kind, *clientID, *redirect, *withSend, *withModify, *reauthorize}, nil
}

func googleOperation(operation string, input googleInput) (string, string, any, error) {
	method, path := "", ""
	var body any
	switch operation {
	case "profile-get":
		method, path = http.MethodGet, "/api/v1/integrations/google/client-profile"
	case "profile-put":
		if input.kind == "" || input.clientID == "" || input.redirect == "" {
			return "", "", nil, errors.New("profile-put requires --kind, --client-id and --redirect-uri")
		}
		method, path, body = http.MethodPut, "/api/v1/integrations/google/client-profile", map[string]any{"id": input.id, "kind": input.kind, "client_id": input.clientID, "redirect_uri": input.redirect}
	case "start":
		method, path, body = http.MethodPost, "/api/v1/integrations/google/oauth/start", map[string]any{"profile_id": input.id, "request_send_access": input.withSend, "request_modify_access": input.withModify, "reauthorize": input.reauthorize}
	case "candidate-get":
		method, path = http.MethodGet, "/api/v1/integrations/google/oauth/candidate"
	case "candidate-list":
		method, path = http.MethodGet, "/api/v1/integrations/google/oauth/candidates"
	case "candidate-select":
		method, path, body = http.MethodPost, "/api/v1/integrations/google/oauth/candidate", map[string]any{"candidate_id": input.id}
	default:
		return "", "", nil, errors.New("unknown google operation")
	}
	return method, path, body, nil
}

func googleEndpoint(base, operation, path string, input googleInput) (string, error) {
	endpoint, err := url.Parse(strings.TrimRight(base, "/") + path)
	if err != nil || endpoint.Host == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil {
		return "", errors.New("invalid Integration Hub API base")
	}
	if operation == "candidate-get" || operation == "profile-get" {
		query := endpoint.Query()
		query.Set("id", input.id)
		endpoint.RawQuery = query.Encode()
	}
	if operation == "candidate-list" && input.after != "" {
		query := endpoint.Query()
		query.Set("after", input.after)
		endpoint.RawQuery = query.Encode()
	}
	return endpoint.String(), nil
}

func hubJSON(ctx context.Context, client *http.Client, method, endpoint, assertion string, body any) (any, error) {
	reader, err := jsonRequestBody(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	if reader != nil {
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
	return decodeHubResponse(response.Body)
}

func jsonRequestBody(body any) (io.Reader, error) {
	if body == nil {
		return nil, nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	return bytes.NewReader(raw), nil
}

func decodeHubResponse(body io.Reader) (any, error) {
	raw, err := io.ReadAll(io.LimitReader(body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return nil, errors.New("Integration Hub response unavailable")
	}
	var result any
	if json.Unmarshal(raw, &result) != nil {
		return nil, errors.New("invalid Integration Hub response")
	}
	return result, nil
}
