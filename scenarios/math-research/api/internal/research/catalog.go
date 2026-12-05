package research

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"
)

const (
	catalogWOWII           = "wowii"
	catalogLeftToSolve     = "left-to-solve"
	catalogUnsolvedScience = "unsolved-science"
	wowiiPage              = "https://www.uhd.edu/academics/sciences/mathematics-statistics/wowii/"
	wowiiConjectures       = wowiiPage + "files/conjectures.json"
	wowiiDefinitions       = wowiiPage + "files/definitions.json"
	leftToSolve            = "https://lefttosolve.com/"
	maxCatalogBody         = 4 << 20
	maxDefinitionIDs       = 32
)

// CatalogSource is the canonical projection of public metadata. Text is kept
// as published, including markup, and is data for review.
type CatalogSource struct {
	Catalog        string                 `json:"catalog"`
	ExternalID     string                 `json:"external_id"`
	PageURL        string                 `json:"page_url"`
	DataURL        string                 `json:"data_url"`
	Title          string                 `json:"title"`
	Statement      string                 `json:"statement"`
	Format         string                 `json:"format"`
	Status         string                 `json:"status"`
	Substatus      string                 `json:"substatus,omitempty"`
	Announced      string                 `json:"announced,omitempty"`
	Collection     string                 `json:"collection,omitempty"`
	Reference      string                 `json:"reference,omitempty"`
	UpstreamCommit string                 `json:"upstream_commit,omitempty"`
	DefinitionsURL string                 `json:"definitions_url,omitempty"`
	Definitions    []CatalogDefinition    `json:"definitions,omitempty"`
	Verification   *CatalogVerification   `json:"verification,omitempty"`
	References     []CatalogReference     `json:"references,omitempty"`
	RelatedRecords []CatalogRelatedRecord `json:"related_records,omitempty"`
}

func (source CatalogSource) matchesURL(sourceURL string) bool {
	return sourceURL == source.PageURL || sourceURL == source.DataURL || sourceURL == source.Reference
}

type CatalogDefinition struct {
	ID         int32  `json:"id"`
	Text       string `json:"text,omitempty"`
	Referenced bool   `json:"referenced"`
}

type CatalogSnapshot struct {
	ID         string        `json:"snapshot_id"`
	SHA256     string        `json:"sha256"`
	CapturedAt time.Time     `json:"captured_at"`
	Source     CatalogSource `json:"source"`
}

type catalogReader struct {
	client      *http.Client
	githubQuota *githubSearchQuota
}

func newCatalogReader() catalogReader {
	return catalogReader{githubQuota: &githubSearchQuota{}, client: &http.Client{
		Timeout: 12 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}}
}

func (r catalogReader) lookup(ctx context.Context, catalog, externalID string, additional []int32) (CatalogSource, error) {
	if err := requireID("external problem ID", externalID); err != nil {
		return CatalogSource{}, err
	}
	switch catalog {
	case catalogWOWII:
		if len(additional) > maxDefinitionIDs || slices.ContainsFunc(additional, func(id int32) bool { return id < 1 }) {
			return CatalogSource{}, fmt.Errorf("%w: provide at most %d positive definition IDs", ErrInvalid, maxDefinitionIDs)
		}
		return r.wowii(ctx, externalID, additional)
	case catalogLeftToSolve, catalogUnsolvedScience:
		if len(additional) != 0 {
			return CatalogSource{}, fmt.Errorf("%w: additional definition IDs apply to %s", ErrInvalid, catalogWOWII)
		}
		if catalog == catalogUnsolvedScience {
			return r.unsolvedScience(ctx, externalID)
		}
		return r.leftToSolve(ctx, externalID)
	default:
		return CatalogSource{}, fmt.Errorf("%w: catalog must be %s, %s or %s", ErrInvalid, catalogWOWII, catalogLeftToSolve, catalogUnsolvedScience)
	}
}

func (r catalogReader) wowii(ctx context.Context, externalID string, additional []int32) (CatalogSource, error) {
	var entries struct {
		Conjectures []struct {
			ID          json.RawMessage `json:"id"`
			Statement   string          `json:"statement"`
			Status      string          `json:"status"`
			Substatus   string          `json:"substatus"`
			Announced   string          `json:"date-of-announcement"`
			Batch       string          `json:"batch"`
			Definitions []int32         `json:"definitions"`
		} `json:"conjecture"`
	}
	if err := r.getJSON(ctx, wowiiConjectures, &entries); err != nil {
		return CatalogSource{}, err
	}
	if len(entries.Conjectures) == 0 {
		return CatalogSource{}, fmt.Errorf("%w: %s returned an empty catalog", ErrCatalogUnavailable, catalogWOWII)
	}
	for _, row := range entries.Conjectures {
		// UHD publishes numeric IDs and string IDs such as "122a".
		id := string(row.ID)
		if len(id) > 0 && id[0] == '"' {
			if err := json.Unmarshal(row.ID, &id); err != nil {
				return CatalogSource{}, fmt.Errorf("%w: invalid %s conjecture ID", ErrCatalogUnavailable, catalogWOWII)
			}
		}
		if id != externalID {
			continue
		}
		source := CatalogSource{
			Catalog: catalogWOWII, ExternalID: externalID, PageURL: wowiiPage, DataURL: wowiiConjectures,
			Title: "Written on the Wall II Conjecture " + id, Statement: row.Statement, Format: "html",
			Status: row.Status, Substatus: row.Substatus, Announced: row.Announced, Collection: row.Batch,
		}
		if len(row.Definitions) > 0 || len(additional) > 0 {
			definitions, err := r.wowiiDefinitions(ctx, row.Definitions, additional)
			if err != nil {
				return CatalogSource{}, err
			}
			source.DefinitionsURL = wowiiDefinitions
			source.Definitions = definitions
		}
		return source, nil
	}
	return CatalogSource{}, fmt.Errorf("%w: %s problem %q", ErrNotFound, catalogWOWII, externalID)
}

func (r catalogReader) wowiiDefinitions(ctx context.Context, referenced, additional []int32) ([]CatalogDefinition, error) {
	var response struct {
		Definitions []struct {
			ID   int32  `json:"id"`
			Text string `json:"def"`
		} `json:"definition"`
	}
	if err := r.getJSON(ctx, wowiiDefinitions, &response); err != nil {
		return nil, err
	}
	if len(response.Definitions) == 0 {
		return nil, fmt.Errorf("%w: %s returned an empty definition catalog", ErrCatalogUnavailable, catalogWOWII)
	}
	texts := make(map[int32]string, len(response.Definitions))
	for _, definition := range response.Definitions {
		texts[definition.ID] = definition.Text
	}
	definitions := make([]CatalogDefinition, 0, len(referenced)+len(additional))
	seen := make(map[int32]bool, len(referenced)+len(additional))
	for _, id := range referenced {
		if !seen[id] {
			definitions = append(definitions, CatalogDefinition{ID: id, Text: texts[id], Referenced: true})
			seen[id] = true
		}
	}
	additional = slices.Clone(additional)
	slices.Sort(additional)
	for _, id := range slices.Compact(additional) {
		if texts[id] == "" {
			return nil, fmt.Errorf("%w: %s definition %d", ErrNotFound, catalogWOWII, id)
		}
		if !seen[id] {
			definitions = append(definitions, CatalogDefinition{ID: id, Text: texts[id]})
		}
	}
	return definitions, nil
}

func (r catalogReader) leftToSolve(ctx context.Context, externalID string) (CatalogSource, error) {
	// This public JSON endpoint also returns fields for the site's own tools.
	// Decode only the published statement and bibliographic metadata.
	var row struct {
		ID             string `json:"id"`
		Title          string `json:"title"`
		Statement      string `json:"statement"`
		Kind           string `json:"kind"`
		Category       string `json:"category"`
		Source         string `json:"source"`
		Reference      string `json:"ref"`
		UpstreamCommit string `json:"upstreamCommit"`
	}
	endpoint := leftToSolve + "api/problems/" + externalID
	if err := r.getJSON(ctx, endpoint, &row); err != nil {
		return CatalogSource{}, err
	}
	if row.ID != externalID {
		return CatalogSource{}, fmt.Errorf("%w: %s returned a different problem ID", ErrCatalogUnavailable, catalogLeftToSolve)
	}
	return CatalogSource{
		Catalog: catalogLeftToSolve, ExternalID: row.ID, PageURL: leftToSolve + "p/" + externalID,
		DataURL: endpoint, Title: row.Title, Statement: row.Statement, Format: "markdown", Status: row.Kind,
		Substatus: row.Category, Collection: row.Source, Reference: row.Reference, UpstreamCommit: row.UpstreamCommit,
	}, nil
}

func (r catalogReader) getJSON(ctx context.Context, endpoint string, out any) error {
	_, err := r.getPublicJSON(ctx, endpoint, out, nil)
	return err
}

func (r catalogReader) getPublicJSON(ctx context.Context, endpoint string, out any, headers map[string]string) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "Vrooli Math Research/1.0")
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := r.client.Do(request)
	if err != nil {
		return 0, fmt.Errorf("%w: retrieve public JSON: %w", ErrCatalogUnavailable, err)
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotFound {
		return response.StatusCode, fmt.Errorf("%w: %s", ErrNotFound, endpoint)
	}
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, fmt.Errorf("%w: %s returned HTTP %s", ErrCatalogUnavailable, endpoint, strconv.Itoa(response.StatusCode))
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCatalogBody+1))
	if err != nil {
		return response.StatusCode, fmt.Errorf("%w: read %s: %w", ErrCatalogUnavailable, endpoint, err)
	}
	if len(body) > maxCatalogBody || !utf8.Valid(body) {
		return response.StatusCode, fmt.Errorf("%w: %s did not return bounded UTF-8 JSON", ErrCatalogUnavailable, endpoint)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return response.StatusCode, fmt.Errorf("%w: decode %s: %w", ErrCatalogUnavailable, endpoint, err)
	}
	return response.StatusCode, nil
}

func newCatalogSnapshot(source CatalogSource, capturedAt time.Time) (CatalogSnapshot, error) {
	if err := requireText("upstream statement", source.Statement); err != nil {
		return CatalogSnapshot{}, fmt.Errorf("%w: %v", ErrCatalogUnavailable, err)
	}
	canonical, err := json.Marshal(source)
	if err != nil {
		return CatalogSnapshot{}, err
	}
	hash := digest(string(canonical))
	return CatalogSnapshot{ID: source.Catalog + "-" + hash, SHA256: hash, CapturedAt: capturedAt.UTC(), Source: source}, nil
}

func validateCatalogSnapshot(snapshot CatalogSnapshot) error {
	canonical, err := newCatalogSnapshot(snapshot.Source, snapshot.CapturedAt)
	if err != nil {
		return err
	}
	if snapshot.ID != canonical.ID || snapshot.SHA256 != canonical.SHA256 || snapshot.CapturedAt.IsZero() {
		return fmt.Errorf("%w: inconsistent catalog snapshot identity", ErrPrecondition)
	}
	return nil
}
