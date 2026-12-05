package demand

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

type Request struct {
	Line     string `json:"target_line"`
	Target   string `json:"target_name"`
	Query    string `json:"seed_keyword"`
	Location string `json:"target_location,omitempty"`
	Language string `json:"language,omitempty"`
}

type SourceStatus struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

type Evidence struct {
	URL             string     `json:"url"`
	Title           string     `json:"title"`
	Snippet         string     `json:"snippet"`
	Engine          string     `json:"engine"`
	Category        string     `json:"category"`
	Position        int        `json:"position"`
	Score           float64    `json:"score,omitempty"`
	DiscussionCount int        `json:"discussion_count,omitempty"`
	SourceCreatedAt *time.Time `json:"source_created_at,omitempty"`
	SourceUpdatedAt *time.Time `json:"source_updated_at,omitempty"`
}

type SearchSnapshot struct {
	Results        []Evidence
	Degraded       bool
	DegradedReason string
	CacheStatus    string
}

type SearchProvider interface {
	Search(context.Context, string, int) (SearchSnapshot, error)
}

type CommunityProvider interface {
	Search(context.Context, Request, int) (SearchSnapshot, error)
}

type Response struct {
	ResearchID      string         `json:"research_id,omitempty"`
	TargetLine      string         `json:"target_line"`
	TargetName      string         `json:"target_name,omitempty"`
	SeedKeyword     string         `json:"seed_keyword"`
	TargetLocation  string         `json:"target_location,omitempty"`
	Language        string         `json:"language,omitempty"`
	ObservedAt      time.Time      `json:"observed_at"`
	Status          string         `json:"status"`
	Reason          string         `json:"reason"`
	ProviderCostUSD *float64       `json:"provider_cost_usd,omitempty"`
	CostNote        string         `json:"cost_note"`
	Sources         []SourceStatus `json:"sources"`
	Evidence        []Evidence     `json:"evidence,omitempty"`
	Archived        bool           `json:"archived"`
	ArchiveReason   string         `json:"archive_reason,omitempty"`
}

type Service struct {
	search    SearchProvider
	community CommunityProvider
	store     *SQLStore
	now       func() time.Time
}

func NewService(search SearchProvider, store *SQLStore, community ...CommunityProvider) *Service {
	service := &Service{search: search, store: store, now: time.Now}
	if len(community) > 0 {
		service.community = community[0]
	}
	return service
}

func (s *Service) Research(ctx context.Context, in Request) Response {
	in.Line = strings.ToUpper(strings.TrimSpace(in.Line))
	in.Target = strings.TrimSpace(in.Target)
	in.Query = strings.TrimSpace(in.Query)
	in.Location = strings.TrimSpace(in.Location)
	in.Language = strings.TrimSpace(in.Language)
	response := missing(in)
	response.ObservedAt = time.Now().UTC()
	if s != nil && s.now != nil {
		response.ObservedAt = s.now().UTC()
	}
	if s == nil {
		response.Reason = "No demand service is configured; all values remain missing."
		return response
	}

	if s.search == nil {
		response.Sources[4] = SourceStatus{Name: "SERP make-up", Status: "unavailable", Reason: "Live web-search is not configured; location/language scope and cache state are unknown."}
	} else {
		snapshot, err := s.search.Search(ctx, in.Query, 10)
		localeNote := "The current web-search request has no location or language controls; actual SERP scope is unverified."
		switch {
		case err != nil:
			response.Sources[4] = SourceStatus{Name: "SERP make-up", Status: "unavailable", Reason: "Live web-search is unavailable; cache state is unknown. " + localeNote}
		case snapshot.Degraded:
			reason := strings.TrimSpace(snapshot.DegradedReason)
			if reason == "" {
				reason = "The live-search provider degraded this request."
			}
			response.Sources[4] = SourceStatus{Name: "SERP make-up", Status: "unavailable", Reason: reason + " " + localeNote}
		case len(snapshot.Results) == 0:
			response.Sources[4] = SourceStatus{Name: "SERP make-up", Status: "missing", Reason: "The live-search provider returned no results; this does not establish zero demand. " + localeNote}
		default:
			cacheStatus := snapshot.CacheStatus
			if cacheStatus == "" {
				cacheStatus = "unreported"
			}
			response.Sources[4] = SourceStatus{Name: "SERP make-up", Status: "available", Reason: "Results are public web evidence; no volume is inferred from result count. " + localeNote + " Web-search cache status: " + cacheStatus + "."}
			response.CostNote = "Web-search engine charges and local host allocation per query are unmeasured; this result's web-search cache status is " + cacheStatus + "."
			response.Evidence = append(response.Evidence, snapshot.Results...)
		}
	}

	if s.community != nil {
		community, err := s.community.Search(ctx, in, 10)
		switch {
		case err != nil:
			response.Sources[5] = SourceStatus{Name: "Community demand", Status: "unavailable", Reason: "The public community source could not be read; no author identities or bodies were stored."}
		case len(community.Results) > 0:
			response.Sources[5] = SourceStatus{Name: "Community demand", Status: "available", Reason: "Public issue titles and discussion metadata show topics, not market volume or customer count."}
			positionOffset := len(response.Evidence)
			for i := range community.Results {
				community.Results[i].Position = positionOffset + i + 1
			}
			response.Evidence = append(response.Evidence, community.Results...)
		case in.Line == "O14" && strings.Contains(strings.ToLower(in.Target), "n8n"):
			response.Sources[5] = SourceStatus{Name: "Community demand", Status: "missing", Reason: "No matching public GitHub issues were returned; this is not zero demand."}
		}
	}

	response.Status = "missing"
	response.Reason = "No public search evidence was returned; this does not establish zero demand. Volume, intent and provider cost remain unmeasured."
	if len(response.Evidence) > 0 {
		response.Status = "partial"
		response.Reason = "Public SERP and/or community evidence is available. It does not establish search volume, purchase intent, or customer count; Web Search does not report engine charges."
	}
	return s.archive(ctx, in, response)
}

func (s *Service) archive(ctx context.Context, in Request, response Response) Response {
	if s.store == nil {
		response.ArchiveReason = "No durable demand store is configured."
		return response
	}
	researchID, err := s.store.Record(ctx, in, response, response.ObservedAt)
	if err != nil {
		response.ArchiveReason = "The live evidence could not be archived."
		return response
	}
	response.ResearchID = researchID
	response.Archived = true
	return response
}

func missing(in Request) Response {
	return Response{
		TargetLine:      in.Line,
		TargetName:      in.Target,
		SeedKeyword:     in.Query,
		TargetLocation:  in.Location,
		Language:        in.Language,
		Status:          "missing",
		Reason:          "No real demand source is connected; no volume, competition, CPC, intent, or difficulty values were generated.",
		ProviderCostUSD: nil,
		CostNote:        "Web-search engine charges and local host allocation per query are unmeasured; cache state is unknown until a live response is returned.",
		Sources: []SourceStatus{
			{Name: "Search Console", Status: "missing", Reason: "Operator connection approval required."},
			{Name: "Bing Webmaster keyword stats", Status: "missing", Reason: "Bing Webmaster keyword details are for registered sites; no operator-authorized property/API connection is available."},
			{Name: "Keyword Planner", Status: "missing", Reason: "No operator-approved Ads account or API access is connected."},
			{Name: "Autocomplete", Status: "missing", Reason: "No adapter is connected. Google Places query predictions need an approved API setup and attribution policy; they are not general keyword-volume data."},
			{Name: "SERP make-up", Status: "missing", Reason: "No live search evidence was collected."},
			{Name: "Community demand", Status: "missing", Reason: "No terms-aware source adapter is connected."},
			{Name: "DataForSEO", Status: "missing", Reason: "No provider is connected; no purchase is approved."},
		},
	}
}

type SQLStore struct{ db *sql.DB }

func NewSQLStore(db *sql.DB) *SQLStore { return &SQLStore{db: db} }

func (s *SQLStore) Record(ctx context.Context, in Request, response Response, observedAt time.Time) (string, error) {
	if s == nil || s.db == nil {
		return "", fmt.Errorf("demand store is unavailable")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	var researchID string
	sources, err := json.Marshal(response.Sources)
	if err != nil {
		return "", err
	}
	err = tx.QueryRowContext(ctx, `
		INSERT INTO demand_research_runs (
			target_line, target_name, query, target_location, language,
			status, reason, source, source_status, provider_cost_usd, cost_note, observed_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,'web-search.live',$8,$9,$10,$11)
		RETURNING id::text`,
		in.Line, in.Target, in.Query, in.Location, in.Language,
		response.Status, response.Reason, sources, response.ProviderCostUSD, response.CostNote, observedAt,
	).Scan(&researchID)
	if err != nil {
		return "", err
	}
	for _, item := range response.Evidence {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO demand_research_evidence (
				research_id, position, url, title, snippet, engine, category, raw_score,
				discussion_count, source_created_at, source_updated_at
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
			researchID, item.Position, item.URL, item.Title, item.Snippet, item.Engine, item.Category, item.Score, item.DiscussionCount, item.SourceCreatedAt, item.SourceUpdatedAt,
		); err != nil {
			return "", err
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return researchID, nil
}

func (s *SQLStore) List(ctx context.Context, line string, limit int) ([]Response, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("demand store is unavailable")
	}
	line = strings.ToUpper(strings.TrimSpace(line))
	if line != "O3" && line != "O14" {
		return nil, fmt.Errorf("target line must be O3 or O14")
	}
	if limit < 1 || limit > 100 {
		limit = 25
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id::text, target_line, COALESCE(target_name,''), query,
			COALESCE(target_location,''), COALESCE(language,''), observed_at,
			status, reason, source_status, provider_cost_usd, cost_note
		FROM demand_research_runs
		WHERE target_line = $1
		ORDER BY observed_at DESC
		LIMIT $2`, line, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var results []Response
	for rows.Next() {
		var item Response
		var sources []byte
		var providerCost sql.NullFloat64
		if err := rows.Scan(&item.ResearchID, &item.TargetLine, &item.TargetName, &item.SeedKeyword,
			&item.TargetLocation, &item.Language, &item.ObservedAt, &item.Status, &item.Reason,
			&sources, &providerCost, &item.CostNote); err != nil {
			return nil, err
		}
		if providerCost.Valid {
			value := providerCost.Float64
			item.ProviderCostUSD = &value
		}
		if err := json.Unmarshal(sources, &item.Sources); err != nil {
			return nil, err
		}
		item.Archived = true
		results = append(results, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range results {
		evidenceRows, err := s.db.QueryContext(ctx, `
			SELECT position, url, title, COALESCE(snippet,''), COALESCE(engine,''),
				COALESCE(category,''), COALESCE(raw_score,0), COALESCE(discussion_count,0), source_created_at, source_updated_at
			FROM demand_research_evidence
			WHERE research_id = $1::uuid
			ORDER BY position`, results[i].ResearchID)
		if err != nil {
			return nil, err
		}
		for evidenceRows.Next() {
			var evidence Evidence
			var createdAt, updatedAt sql.NullTime
			if err := evidenceRows.Scan(&evidence.Position, &evidence.URL, &evidence.Title,
				&evidence.Snippet, &evidence.Engine, &evidence.Category, &evidence.Score, &evidence.DiscussionCount, &createdAt, &updatedAt); err != nil {
				evidenceRows.Close()
				return nil, err
			}
			if createdAt.Valid {
				evidence.SourceCreatedAt = &createdAt.Time
			}
			if updatedAt.Valid {
				evidence.SourceUpdatedAt = &updatedAt.Time
			}
			results[i].Evidence = append(results[i].Evidence, evidence)
		}
		if err := evidenceRows.Err(); err != nil {
			evidenceRows.Close()
			return nil, err
		}
		evidenceRows.Close()
	}
	return results, nil
}
