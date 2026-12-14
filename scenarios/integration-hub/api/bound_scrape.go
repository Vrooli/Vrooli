package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	firecrawlScrapeURL = "https://api.firecrawl.dev/v2/scrape"
	maxScrapeURLBytes  = 2048
	maxScrapeOutput    = 1536 << 10
)

type boundScrapeRequest struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

type boundScrapeResponse struct {
	URL      string `json:"url"`
	Title    string `json:"title,omitempty"`
	Markdown string `json:"markdown"`
}

// boundScrape makes one explicitly bound Firecrawl request with a fixed
// provider destination and response format. The Hub never accepts a URL for
// its own outbound request and never returns raw HTML or provider errors.
func (v providerVerifier) boundScrape(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	owner, err := v.hub.identity(r.Context())
	if err != nil {
		http.Error(w, "verified owner required", http.StatusUnauthorized)
		return
	}
	in, ok := decodeBoundScrapeRequest(w, r)
	if !ok {
		http.Error(w, "expected Firecrawl connection id and HTTPS page URL", http.StatusBadRequest)
		return
	}
	release, ok := v.hub.scrapeChecks.reserve(w, owner, in.ID)
	if !ok {
		return
	}
	defer release()
	v.executeBoundScrape(w, r, owner, in)
}

func decodeBoundScrapeRequest(w http.ResponseWriter, r *http.Request) (boundScrapeRequest, bool) {
	var in boundScrapeRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaErr != nil || !strings.EqualFold(mediaType, "application/json") || dec.Decode(&in) != nil || dec.Decode(new(any)) != io.EOF {
		return boundScrapeRequest{}, false
	}
	in.ID = strings.TrimSpace(in.ID)
	in.URL = strings.TrimSpace(in.URL)
	if in.ID == "" || len(in.ID) > 128 || !validScrapeURL(in.URL) {
		return boundScrapeRequest{}, false
	}
	return in, true
}

func validScrapeURL(raw string) bool {
	if raw == "" || len(raw) > maxScrapeURLBytes || strings.ContainsAny(raw, "\r\n\x00#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".test"} {
		if host == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

func firecrawlPageFetchBound(record ConnectionRecord) bool {
	if record.ConnectorID != "firecrawl" || !hasGrantedScope(record, "search") {
		return false
	}
	for _, binding := range record.Bindings {
		if binding.GetScenarioSlug() == "web-search" && binding.GetContext() == "page-fetch" {
			return true
		}
	}
	return false
}

func (v providerVerifier) executeBoundScrape(w http.ResponseWriter, r *http.Request, owner string, in boundScrapeRequest) {
	ctx, cancel := context.WithTimeout(r.Context(), 28*time.Second)
	defer cancel()
	_, _, key, ok := v.connectionKeyWithBinding(ctx, w, owner, in.ID, "firecrawl", firecrawlPageFetchBound, "bind Firecrawl to web-search with context page-fetch")
	if !ok {
		return
	}
	body, err := json.Marshal(struct {
		URL             string   `json:"url"`
		Formats         []string `json:"formats"`
		OnlyMainContent bool     `json:"onlyMainContent"`
	}{URL: in.URL, Formats: []string{"markdown"}, OnlyMainContent: true})
	if err != nil {
		http.Error(w, "could not prepare scrape request", http.StatusInternalServerError)
		return
	}
	upstream, err := http.NewRequestWithContext(ctx, http.MethodPost, firecrawlScrapeURL, bytes.NewReader(body))
	if err != nil {
		http.Error(w, "could not prepare scrape request", http.StatusInternalServerError)
		return
	}
	upstream.Header.Set("Authorization", "Bearer "+key)
	upstream.Header.Set("Content-Type", "application/json")
	upstream.Header.Set("Accept", "application/json")
	client := &http.Client{Transport: v.transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(upstream)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		http.Error(w, "Firecrawl scrape unavailable", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		http.Error(w, "Firecrawl scrape failed; check provider status and credits", http.StatusBadGateway)
		return
	}
	raw, bounded := readProviderResponse(response.Body)
	if !bounded {
		http.Error(w, "Firecrawl returned an oversized response", http.StatusBadGateway)
		return
	}
	result, ok := decodeFirecrawlScrape(raw, in.URL, key)
	if !ok {
		http.Error(w, "Firecrawl returned an invalid response", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func decodeFirecrawlScrape(raw []byte, requestedURL, key string) (boundScrapeResponse, bool) {
	var envelope struct {
		Success bool `json:"success"`
		Data    struct {
			Markdown string `json:"markdown"`
			Metadata struct {
				Title     string `json:"title"`
				SourceURL string `json:"sourceURL"`
			} `json:"metadata"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &envelope) != nil || !envelope.Success || envelope.Data.Markdown == "" {
		return boundScrapeResponse{}, false
	}
	result := boundScrapeResponse{URL: requestedURL, Title: envelope.Data.Metadata.Title, Markdown: envelope.Data.Markdown}
	if source := strings.TrimSpace(envelope.Data.Metadata.SourceURL); source != "" {
		if !validScrapeURL(source) {
			return boundScrapeResponse{}, false
		}
		result.URL = source
	}
	if strings.Contains(result.URL, key) || strings.Contains(result.Title, key) || strings.Contains(result.Markdown, key) {
		return boundScrapeResponse{}, false
	}
	if len(result.Markdown) > maxScrapeOutput {
		return boundScrapeResponse{}, false
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > maxScrapeOutput {
		return boundScrapeResponse{}, false
	}
	return result, true
}
