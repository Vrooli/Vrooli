package discovery

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/vrooli/scenarios/api-library/api/internal/httpjson"

	"github.com/vrooli/scenarios/api-library/api/internal/feeds"
)

const (
	communityURL = "https://raw.githubusercontent.com/RitOnchain/awesome-free-ai-apis/main/data/providers.json"
	openAPIURL   = "https://api.apis.guru/v2/list.json"
)

type Checks struct{ Base feeds.Service }

type fingerprint struct {
	SHA256  string `json:"sha256"`
	Entries int    `json:"entries"`
}

func digest(raw []byte, n int) (any, error) {
	if n == 0 {
		return nil, errors.New("empty directory")
	}
	return fingerprint{fmt.Sprintf("%x", sha256.Sum256(raw)), n}, nil
}

func communityDigest(raw []byte) (any, error) {
	var rows []struct{ ID, Website string }
	if err := json.Unmarshal(raw, &rows); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, row := range rows {
		if row.ID == "" || seen[row.ID] || !strings.HasPrefix(row.Website, "https://") {
			return nil, errors.New("invalid community listing")
		}
		seen[row.ID] = true
	}
	return digest(raw, len(rows))
}

func openAPIDigest(raw []byte) (any, error) {
	var records map[string]struct {
		Preferred string
		Versions  map[string]struct{ SwaggerURL string }
	}
	if err := json.Unmarshal(raw, &records); err != nil {
		return nil, err
	}
	for id, item := range records {
		if id == "" || !strings.HasPrefix(item.Versions[item.Preferred].SwaggerURL, "https://api.apis.guru/v2/specs/") {
			return nil, errors.New("invalid preferred API specification")
		}
	}
	return digest(raw, len(records))
}

// Jobs only contact the two directory publishers. Neither search input nor
// URLs inside a listing can influence an outbound request.
func (c Checks) Jobs() []feeds.Service {
	community, specs := c.Base, c.Base
	community.URL, community.MaxBytes, community.Project = communityURL, 2<<20, communityDigest
	specs.URL, specs.MaxBytes, specs.Project = openAPIURL, 24<<20, openAPIDigest
	return []feeds.Service{community, specs}
}

type sourceReport struct {
	feeds.Status
	Name       string       `json:"name"`
	Source     string       `json:"source"`
	Terms      string       `json:"terms"`
	URL        string       `json:"url"`
	Bundled    fingerprint  `json:"bundled"`
	Observed   *fingerprint `json:"observed,omitempty"`
	Comparison string       `json:"comparison"`
}

func (c Checks) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	catalog, err := directory()
	if err != nil {
		http.Error(w, "Directory unavailable", http.StatusServiceUnavailable)
		return
	}
	counts := map[string]int{}
	for _, e := range catalog.Results {
		counts[e.Kind]++
	}
	reports := []sourceReport{}
	for _, job := range c.Jobs() {
		item := sourceReport{URL: job.URL, Comparison: "unknown"}
		switch job.URL {
		case communityURL:
			item.Name = "Awesome Free AI APIs by @RitOnchain"
			item.Source, item.Terms = catalog.Source, catalog.License
			item.Bundled = fingerprint{catalog.CommunityHash, counts["community"]}
		case openAPIURL:
			item.Name = "APIs.guru OpenAPI Directory"
			item.Source, item.Terms = catalog.OpenAPISource, "https://github.com/APIs-guru/openapi-directory#licenses"
			item.Bundled = fingerprint{catalog.OpenAPIHash, counts["openapi"]}
		}
		var prior fingerprint
		item.Status, err = job.Read(r.Context(), &item.Observed, &prior)
		if err != nil {
			http.Error(w, "Directory checks unavailable", http.StatusServiceUnavailable)
			return
		}
		if item.Observed != nil {
			item.Comparison = "changed"
			if *item.Observed == item.Bundled {
				item.Comparison = "matches"
			}
		}
		reports = append(reports, item)
	}
	w.Header().Set("Content-Type", "application/json")
	httpjson.Encode(w, map[string]any{"sources": reports, "expected": len(c.Jobs())})
}
