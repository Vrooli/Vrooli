package main

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"
)

func getCodeGenTemplatesHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	language := vars["language"]

	// Define templates for common patterns
	templates := map[string]map[string]interface{}{
		"python": {
			"client_class": `import json
from typing import Dict, Any
from urllib.parse import urljoin, urlparse

import requests

class {api_name}Client:
    MAX_RESPONSE_BYTES = 2 * 1024 * 1024

    def __init__(self, api_key: str, base_url: str = "{base_url}"):
        parsed = urlparse(base_url)
        if parsed.scheme != "https" or not parsed.netloc or parsed.username or parsed.password or parsed.query or parsed.fragment:
            raise ValueError("an HTTPS API base URL is required")
        if not api_key or any(char in api_key for char in "\r\n\x00"):
            raise ValueError("a valid API credential is required")
        self.api_key = api_key
        self.base_url = base_url.rstrip("/") + "/"
        self.session = requests.Session()
        self.session.headers.update({auth_header})
    
    def _request(self, method: str, endpoint: str, **kwargs) -> Dict[str, Any]:
        relative = urlparse(endpoint)
        if relative.scheme or relative.netloc or relative.fragment:
            raise ValueError("API endpoint must be relative to the configured host")
        url = urljoin(self.base_url, relative.path.lstrip("/"))
        target = urlparse(url)
        base = urlparse(self.base_url)
        if target.scheme != base.scheme or target.netloc.lower() != base.netloc.lower():
            raise ValueError("API endpoint escaped the configured host")
        if relative.query:
            url += "?" + relative.query
        with self.session.request(method, url, timeout=(5, 15), allow_redirects=False, stream=True, **kwargs) as response:
            if response.status_code >= 300:
                raise requests.HTTPError(f"API request failed with status {response.status_code}")
            chunks = []
            size = 0
            for chunk in response.iter_content(64 * 1024):
                size += len(chunk)
                if size > self.MAX_RESPONSE_BYTES:
                    raise ValueError("API response exceeds the size limit")
                chunks.append(chunk)
            return json.loads(b"".join(chunks))`,
			"auth_patterns": map[string]string{ // #nosec G101 -- generated client examples use caller supplied credentials; no secret is stored here.
				"bearer":  `{"Authorization": f"Bearer {self.api_key}"}`,
				"api_key": `{"X-API-Key": self.api_key}`,
				"basic":   `{"Authorization": f"Basic {self.api_key}"}`,
			},
		},
		"javascript": {
			"client_class": `class {api_name}Client {
    static MAX_RESPONSE_BYTES = 2 * 1024 * 1024;

    constructor(apiKey, baseUrl = '{base_url}') {
        const parsed = new URL(baseUrl);
        if (parsed.protocol !== 'https:' || !parsed.host || parsed.username || parsed.password || parsed.search || parsed.hash) {
            throw new Error('An HTTPS API base URL is required');
        }
        if (!apiKey || /[\r\n\x00]/.test(apiKey)) {
            throw new Error('A valid API credential is required');
        }
        this.apiKey = apiKey;
        this.baseUrl = baseUrl.replace(/\/+$/, '') + '/';
        this.origin = parsed.origin;
        this.headers = { {auth_header} };
    }
    
    async request(method, endpoint, options = {}) {
        const target = new URL(endpoint.replace(/^\/+/, ''), this.baseUrl);
        if (target.origin !== this.origin || target.hash) {
            throw new Error('API endpoint must stay on the configured host');
        }
        const response = await fetch(target, {
            ...options,
            method,
            headers: this.headers,
            redirect: 'error',
            signal: AbortSignal.timeout(15000)
        });

        if (response.status < 200 || response.status >= 300) {
            throw new Error(` + "`HTTP error! status: ${response.status}`" + `);
        }
        const body = await response.arrayBuffer();
        if (body.byteLength > this.constructor.MAX_RESPONSE_BYTES) {
            throw new Error('API response exceeds the size limit');
        }
        return JSON.parse(new TextDecoder().decode(body));
    }
}`,
			"auth_patterns": map[string]string{ // #nosec G101 -- generated client examples use caller supplied credentials; no secret is stored here.
				"bearer":  "'Authorization': `Bearer ${this.apiKey}`",
				"api_key": "'X-API-Key': this.apiKey",
				"basic":   "'Authorization': `Basic ${this.apiKey}`",
			},
		},
		"go": {
			"client_struct": `package {package_name}

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxResponseBytes = 2 << 20

type Client struct {
    Credential string
    BaseURL string
    client *http.Client
}

func NewClient(credential string) (*Client, error) {
    return NewClientWithBaseURL(credential, "{base_url}")
}

func NewClientWithBaseURL(credential, baseURL string) (*Client, error) {
    parsed, err := url.Parse(baseURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" || parsed.RawQuery != "" {
        return nil, errors.New("an HTTPS API base URL is required")
    }
    if strings.TrimSpace(credential) == "" || strings.ContainsAny(credential, "\r\n\x00") {
        return nil, errors.New("a valid API credential is required")
    }
    return &Client{
        Credential: credential,
        BaseURL: strings.TrimRight(baseURL, "/"),
        client: &http.Client{
            Timeout: 15 * time.Second,
            CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
        },
    }, nil
}

func (c *Client) request(ctx context.Context, method, endpoint string, body any) ([]byte, error) {
    target, err := c.endpointURL(endpoint)
    if err != nil {
        return nil, err
    }
    var reqBody []byte
    if body != nil {
        reqBody, err = json.Marshal(body)
        if err != nil {
            return nil, errors.New("encode API request")
        }
    }

    req, err := http.NewRequestWithContext(ctx, method, target, bytes.NewReader(reqBody))
    if err != nil {
        return nil, errors.New("build API request")
    }
    {auth_header}
    req.Header.Set("Content-Type", "application/json")

    resp, err := c.client.Do(req)
    if err != nil {
        return nil, errors.New("API request failed")
    }
    defer resp.Body.Close()

    response, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
    if err != nil {
        return nil, errors.New("read API response")
    }
    if len(response) > maxResponseBytes {
        return nil, errors.New("API response exceeds the size limit")
    }
    if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
        return nil, fmt.Errorf("API request failed with status %d", resp.StatusCode)
    }
    return response, nil
}

func (c *Client) endpointURL(endpoint string) (string, error) {
    base, err := url.Parse(c.BaseURL)
    if err != nil {
        return "", errors.New("invalid API base URL")
    }
    relative, err := url.Parse(endpoint)
    if err != nil || relative.IsAbs() || relative.Host != "" || relative.Fragment != "" {
        return "", errors.New("API endpoint must be relative to the configured host")
    }
    target, err := url.JoinPath(base.String(), strings.TrimPrefix(relative.Path, "/"))
    if err != nil {
        return "", errors.New("invalid API endpoint")
    }
    parsedTarget, err := url.Parse(target)
    if err != nil || parsedTarget.Scheme != base.Scheme || !strings.EqualFold(parsedTarget.Host, base.Host) {
        return "", errors.New("API endpoint escaped the configured host")
    }
    parsedTarget.RawQuery = relative.RawQuery
    return parsedTarget.String(), nil
}`,
			"auth_patterns": map[string]string{ // #nosec G101 -- generated client examples use caller supplied credentials; no secret is stored here.
				"bearer":  `req.Header.Set("Authorization", "Bearer " + c.Credential)`,
				"api_key": `req.Header.Set("X-API-Key", c.Credential)`,
				"basic":   `req.Header.Set("Authorization", "Basic " + c.Credential)`,
			},
		},
	}

	template, exists := templates[language]
	if !exists {
		http.Error(w, "Language not supported", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]interface{}{
		"language":             language,
		"templates":            template,
		"supported_auth_types": []string{"bearer", "api_key", "basic"},
	})
}

// Helper functions for code generation

func getAuthPattern(authType string) string {
	patterns := map[string]string{
		"bearer":  "Authorization: Bearer <token>",
		"api_key": "Check provider documentation for key placement", "none": "No authentication",
		"basic":  "Authorization: Basic <base64>",
		"oauth2": "OAuth 2.0 flow required",
	}

	if pattern, ok := patterns[authType]; ok {
		return pattern
	}
	return "Custom authentication"
}

// titleWords capitalizes the first letter of each punctuation-delimited word.
// It keeps the domain-label behavior without the deprecated strings.Title API.
