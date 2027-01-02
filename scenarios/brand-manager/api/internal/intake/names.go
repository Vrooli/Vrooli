package intake

import (
	"context"
	_ "embed"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"brand-manager/internal/httpx"
	"brand-manager/internal/workspace"
)

type check struct {
	Source string `json:"source"`
	Result string `json:"result"`
	State  string `json:"state"`
	URL    string `json:"url,omitempty"`
}

var nonLetter = regexp.MustCompile(`[^\pL\pN]+`)

func normal(s string) string { return nonLetter.ReplaceAllString(strings.ToLower(s), "") }

// Observations are dated leads from the operator's prior naming research,
// never a statement of current registration or availability.
//
//go:embed name-audit.json
var nameAudit []byte

type finding struct {
	Name, Note string
}

func matches(name, source, link string, findings []finding) []check {
	out := []check{}
	for _, entry := range findings {
		if normal(entry.Name) == normal(name) {
			out = append(out, check{source, entry.Note, "w", link})
		}
	}
	return out
}

func checkName(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Name           string
		US, Web, Store bool
		SkipWatchlist  bool
	}
	if !decode(w, r, &request) {
		return
	}
	term := normal(request.Name)
	if len(term) < 1 || len(term) > 150 {
		httpx.WriteError(w, 400, "invalid_input", "Enter a shorter name with letters or numbers.")
		return
	}
	out := []check{}
	if request.US {
		var audit []finding
		if err := json.Unmarshal(nameAudit, &audit); err != nil {
			httpx.WriteError(w, 500, "name_check_unavailable", "Cannot read the name audit.")
			return
		}
		out = matches(request.Name, "US trademark lead", "https://tmsearch.uspto.gov/", audit)
	}
	// The editor checks its in-memory watchlist, which can have newer changes.
	// CLI and API callers use the persisted copy by default.
	if !request.SkipWatchlist {
		var settings struct{ Conflicts []finding }
		raw, err := workspace.Settings()
		if err != nil || json.Unmarshal(raw, &settings) != nil {
			httpx.WriteError(w, 500, "name_check_unavailable", "Cannot read the name watchlist.")
			return
		}
		out = append(out, matches(request.Name, "Names to watch", "", settings.Conflicts)...)
	}
	out = append(out, onlineChecks(r.Context(), request.Name, term, request.Web, request.Store)...)
	send(w, out)
}

func appStore(ctx context.Context, name, term string) check {
	u, _ := url.Parse("https://itunes.apple.com/search?entity=software&country=us&limit=50&term=" + url.QueryEscape(name))
	data, _, err := readURL(ctx, u, 4<<20)
	var result struct {
		Results []struct {
			TrackName string
		}
	}
	c := check{Source: "US App Store", Result: "Store search unavailable", State: "q"}
	if err == nil && json.Unmarshal(data, &result) == nil && result.Results != nil {
		c.State = ""
		c.Result = "No exact match in the first 50 results"
		for _, item := range result.Results {
			if normal(item.TrackName) == term {
				c.State = "w"
				c.Result = "Matching listing — " + item.TrackName
				break
			}
		}
	}
	return c
}

func checkDomain(ctx context.Context, host string) check {
	c := check{Source: host, Result: "DNS lookup unavailable", State: "q"}
	if ns, err := net.DefaultResolver.LookupNS(ctx, host); err == nil && len(ns) > 0 {
		c.State = "w"
		c.Result = "Has nameservers"
	} else if e, ok := err.(*net.DNSError); ok && e.IsNotFound {
		c.Result = "No DNS record found. Registration unknown."
	}
	return c
}

func onlineChecks(parent context.Context, name, term string, web, store bool) []check {
	var out []check
	ctx, cancel := context.WithTimeout(parent, 8*time.Second)
	defer cancel()
	if web && len(term) <= 63 {
		for _, suffix := range []string{".com", ".app"} {
			host := term + suffix
			c := checkDomain(ctx, host)
			out = append(out, c)
		}
	}
	if store {
		out = append(out, appStore(ctx, name, term))
	}
	return out
}
