
-- SEO Optimizer Database Schema
-- Core tables for SEO analysis and optimization

-- Websites/Projects being optimized
CREATE TABLE IF NOT EXISTS websites (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(255) NOT NULL,
    url VARCHAR(500) NOT NULL UNIQUE,
    description TEXT,
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- SEO Audits for websites
CREATE TABLE IF NOT EXISTS audits (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    website_id UUID REFERENCES websites(id) ON DELETE CASCADE,
    audit_type VARCHAR(50) NOT NULL, -- 'technical', 'content', 'performance', 'mobile'
    score INTEGER CHECK (score >= 0 AND score <= 100),
    issues JSONB DEFAULT '[]',
    recommendations JSONB DEFAULT '[]',
    metadata JSONB DEFAULT '{}',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Keywords tracking
CREATE TABLE IF NOT EXISTS keywords (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    website_id UUID REFERENCES websites(id) ON DELETE CASCADE,
    keyword VARCHAR(255) NOT NULL,
    search_volume INTEGER,
    difficulty INTEGER CHECK (difficulty >= 0 AND difficulty <= 100),
    opportunity_score DECIMAL(5,2),
    current_rank INTEGER,
    target_rank INTEGER,
    metadata JSONB DEFAULT '{}',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    UNIQUE(website_id, keyword)
);

-- Sourced demand research. Run rows preserve query, line, timestamp, source, and
-- per-query provider cost/cache note; result rows retain cited public evidence.
-- Search result position is evidence about the observed result page, not a
-- search-volume estimate or a keyword difficulty score.
CREATE TABLE IF NOT EXISTS demand_research_runs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    target_line VARCHAR(8) NOT NULL CHECK (target_line IN ('O3', 'O14')),
    target_name VARCHAR(255),
    query TEXT NOT NULL,
    target_location VARCHAR(100),
    language VARCHAR(20),
    status VARCHAR(32) NOT NULL,
    reason TEXT NOT NULL,
    source VARCHAR(64) NOT NULL,
    source_status JSONB NOT NULL DEFAULT '[]',
    provider_cost_usd NUMERIC(12,6) NOT NULL DEFAULT 0,
    cost_note TEXT NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_demand_research_runs_target_query
    ON demand_research_runs(target_line, query, observed_at DESC);

-- Typed provider measurements live beside their query run. Missing numeric
-- values and costs remain NULL; source records are never interpreted as
-- estimates merely because a keyword idea exists.
CREATE TABLE IF NOT EXISTS demand_keyword_metrics (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    research_id UUID NOT NULL REFERENCES demand_research_runs(id) ON DELETE CASCADE,
    keyword TEXT NOT NULL,
    seed_keyword TEXT NOT NULL,
    metric_name VARCHAR(64) NOT NULL,
    metric_value DOUBLE PRECISION CHECK (metric_value IS NULL OR metric_value >= 0),
    unit VARCHAR(32) NOT NULL DEFAULT '',
    provider VARCHAR(64) NOT NULL,
    source_url TEXT NOT NULL,
    target_location VARCHAR(255),
    language VARCHAR(64),
    period_start DATE,
    period_end DATE,
    observed_at TIMESTAMPTZ NOT NULL,
    provider_task_id VARCHAR(255),
    provider_cost_usd NUMERIC(12,6),
    cost_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (research_id, keyword, metric_name, provider)
);

CREATE INDEX IF NOT EXISTS idx_demand_keyword_metrics_comparison
    ON demand_keyword_metrics(provider, target_location, language, keyword, observed_at DESC);

ALTER TABLE demand_keyword_metrics ADD COLUMN IF NOT EXISTS seed_keyword TEXT NOT NULL DEFAULT '';
UPDATE demand_keyword_metrics SET seed_keyword=keyword WHERE seed_keyword='';

CREATE TABLE IF NOT EXISTS demand_provider_tasks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    grant_id VARCHAR(64) NOT NULL DEFAULT 'SP2-DATAFORSEO-TRIAL-20261121',
    provider VARCHAR(64) NOT NULL,
    provider_task_id VARCHAR(255),
    task_kind VARCHAR(32) NOT NULL DEFAULT 'search_volume' CHECK (task_kind IN ('search_volume', 'keyword_ideas')),
    estimated_cost_usd NUMERIC(12,6) NOT NULL DEFAULT 0.06,
    target_line VARCHAR(8) NOT NULL CHECK (target_line IN ('O3', 'O14')),
    target_name VARCHAR(255),
    keyword TEXT NOT NULL,
    target_location VARCHAR(255) NOT NULL,
    language VARCHAR(64) NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    state VARCHAR(24) NOT NULL CHECK (state IN ('reserved', 'submitted', 'retrieved', 'no_result', 'failed', 'unknown')),
    submitted_at TIMESTAMPTZ NOT NULL,
    retrieved_at TIMESTAMPTZ,
    provider_cost_usd NUMERIC(12,6),
    cost_note TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (provider, provider_task_id)
);

-- Upgrade the earlier async-reference table into a durable trial-budget
-- ledger. Reservations count against the cap even if the POST outcome is
-- unknown, preventing a retry from exceeding the approved task count/spend.
ALTER TABLE demand_provider_tasks ADD COLUMN IF NOT EXISTS grant_id VARCHAR(64) NOT NULL DEFAULT 'SP2-DATAFORSEO-TRIAL-20261121';
ALTER TABLE demand_provider_tasks ALTER COLUMN provider_task_id DROP NOT NULL;
ALTER TABLE demand_provider_tasks ADD COLUMN IF NOT EXISTS task_kind VARCHAR(32) NOT NULL DEFAULT 'search_volume';
ALTER TABLE demand_provider_tasks ADD COLUMN IF NOT EXISTS estimated_cost_usd NUMERIC(12,6) NOT NULL DEFAULT 0.06;
ALTER TABLE demand_provider_tasks DROP CONSTRAINT IF EXISTS demand_provider_tasks_state_check;
ALTER TABLE demand_provider_tasks ADD CONSTRAINT demand_provider_tasks_state_check CHECK (state IN ('reserved', 'submitted', 'retrieved', 'no_result', 'failed', 'unknown'));
ALTER TABLE demand_provider_tasks DROP CONSTRAINT IF EXISTS demand_provider_tasks_task_kind_check;
ALTER TABLE demand_provider_tasks ADD CONSTRAINT demand_provider_tasks_task_kind_check CHECK (task_kind IN ('search_volume', 'keyword_ideas'));
CREATE INDEX IF NOT EXISTS idx_demand_provider_tasks_grant_budget
    ON demand_provider_tasks(grant_id, state, submitted_at);

CREATE TABLE IF NOT EXISTS demand_research_evidence (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    research_id UUID NOT NULL REFERENCES demand_research_runs(id) ON DELETE CASCADE,
    position INTEGER NOT NULL CHECK (position > 0),
    url TEXT NOT NULL,
    title TEXT NOT NULL,
    snippet TEXT,
    engine VARCHAR(100),
    category VARCHAR(100),
    raw_score DOUBLE PRECISION,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (research_id, position, url)
);

-- Content optimization suggestions
CREATE TABLE IF NOT EXISTS content_optimizations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    website_id UUID REFERENCES websites(id) ON DELETE CASCADE,
    page_url VARCHAR(500) NOT NULL,
    title_suggestion TEXT,
    meta_description TEXT,
    heading_suggestions JSONB DEFAULT '[]',
    keyword_density JSONB DEFAULT '{}',
    readability_score DECIMAL(5,2),
    content_suggestions JSONB DEFAULT '[]',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Competitor analysis
CREATE TABLE IF NOT EXISTS competitors (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    website_id UUID REFERENCES websites(id) ON DELETE CASCADE,
    competitor_url VARCHAR(500) NOT NULL,
    competitor_name VARCHAR(255),
    domain_authority INTEGER,
    organic_traffic_estimate INTEGER,
    top_keywords JSONB DEFAULT '[]',
    backlink_count INTEGER,
    analysis_data JSONB DEFAULT '{}',
    created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Ranking history
CREATE TABLE IF NOT EXISTS ranking_history (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    keyword_id UUID REFERENCES keywords(id) ON DELETE CASCADE,
    position INTEGER,
    search_engine VARCHAR(50) DEFAULT 'google',
    location VARCHAR(100),
    device_type VARCHAR(20) DEFAULT 'desktop',
    recorded_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);

-- Backlinks tracking
CREATE TABLE IF NOT EXISTS backlinks (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    website_id UUID REFERENCES websites(id) ON DELETE CASCADE,
    source_url VARCHAR(500) NOT NULL,
    target_url VARCHAR(500) NOT NULL,
    anchor_text TEXT,
    domain_authority INTEGER,
    link_type VARCHAR(50), -- 'dofollow', 'nofollow', 'sponsored', 'ugc'
    first_seen TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    last_checked TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    is_active BOOLEAN DEFAULT true
);

-- Technical SEO issues
CREATE TABLE IF NOT EXISTS technical_issues (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    website_id UUID REFERENCES websites(id) ON DELETE CASCADE,
    page_url VARCHAR(500),
    issue_type VARCHAR(100) NOT NULL,
    severity VARCHAR(20) NOT NULL, -- 'critical', 'high', 'medium', 'low'
    description TEXT,
    recommendation TEXT,
    status VARCHAR(20) DEFAULT 'open', -- 'open', 'fixed', 'ignored'
    detected_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    resolved_at TIMESTAMP
);

-- Create indexes for better performance
CREATE INDEX IF NOT EXISTS idx_audits_website_id ON audits(website_id);
CREATE INDEX IF NOT EXISTS idx_audits_created_at ON audits(created_at DESC);
CREATE INDEX IF NOT EXISTS idx_keywords_website_id ON keywords(website_id);
CREATE INDEX IF NOT EXISTS idx_keywords_keyword ON keywords(keyword);
CREATE INDEX IF NOT EXISTS idx_ranking_history_keyword_id ON ranking_history(keyword_id);
CREATE INDEX IF NOT EXISTS idx_ranking_history_recorded_at ON ranking_history(recorded_at DESC);
CREATE INDEX IF NOT EXISTS idx_competitors_website_id ON competitors(website_id);
CREATE INDEX IF NOT EXISTS idx_technical_issues_website_id ON technical_issues(website_id);
CREATE INDEX IF NOT EXISTS idx_technical_issues_status ON technical_issues(status);

-- Add update trigger for updated_at columns
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = CURRENT_TIMESTAMP;
    RETURN NEW;
END;
$$ language 'plpgsql';

DROP TRIGGER IF EXISTS update_websites_updated_at ON websites;
CREATE TRIGGER update_websites_updated_at BEFORE UPDATE ON websites
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_keywords_updated_at ON keywords;
CREATE TRIGGER update_keywords_updated_at BEFORE UPDATE ON keywords
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

DROP TRIGGER IF EXISTS update_competitors_updated_at ON competitors;
CREATE TRIGGER update_competitors_updated_at BEFORE UPDATE ON competitors
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();

-- Evidence-backed demand scores. An incomplete record remains unscored and
-- stores missing factors rather than substituting estimated values.
CREATE TABLE IF NOT EXISTS demand_target_scores (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    target_line VARCHAR(8) NOT NULL CHECK (target_line IN ('O3', 'O14')),
    target_name VARCHAR(255),
    query TEXT NOT NULL,
    method_version VARCHAR(64) NOT NULL DEFAULT 'SP2-target-score/1.0-2026-11-21',
    status VARCHAR(16) NOT NULL CHECK (status IN ('scored', 'unscored')),
    score_0_to_100 NUMERIC(8,4),
    formula TEXT NOT NULL,
    meaning TEXT NOT NULL,
    missing JSONB NOT NULL DEFAULT '[]',
    factors JSONB NOT NULL,
    observed_at TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK ((status = 'scored' AND score_0_to_100 IS NOT NULL AND jsonb_array_length(missing) = 0)
        OR (status = 'unscored' AND score_0_to_100 IS NULL AND jsonb_array_length(missing) > 0))
);

CREATE INDEX IF NOT EXISTS idx_demand_target_scores_line_query
    ON demand_target_scores(target_line, query, observed_at DESC);

-- Dated forecast contracts. A plan can be recorded before it is forecastable;
-- unsupported numeric expectations remain NULL until their evidence arrives.
CREATE TABLE IF NOT EXISTS demand_forecast_plans (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    target_line VARCHAR(8) NOT NULL CHECK (target_line IN ('O3','O14')),
    target_name VARCHAR(255) NOT NULL,
    query TEXT NOT NULL,
    comparison_set JSONB NOT NULL,
    comparison_count INTEGER NOT NULL CHECK (comparison_count >= 1),
    created_at TIMESTAMPTZ NOT NULL,
    compare_at TIMESTAMPTZ NOT NULL,
    status VARCHAR(32) NOT NULL CHECK (status IN ('awaiting_inputs','awaiting_comparison_candidates','forecasted','observed')),
    expected_impressions DOUBLE PRECISION,
    expected_clicks DOUBLE PRECISION,
    expected_conversions DOUBLE PRECISION,
    actual_impressions DOUBLE PRECISION,
    actual_clicks DOUBLE PRECISION,
    actual_conversions DOUBLE PRECISION,
    provider_cost_usd NUMERIC(12,6),
    cost_note TEXT NOT NULL,
    missing_inputs JSONB NOT NULL DEFAULT '[]',
    evidence_refs JSONB NOT NULL DEFAULT '[]',
    CHECK (compare_at = created_at + INTERVAL '60 days'),
    CHECK (status <> 'forecasted' OR expected_impressions IS NOT NULL OR expected_clicks IS NOT NULL OR expected_conversions IS NOT NULL),
    CHECK (status <> 'observed' OR actual_impressions IS NOT NULL OR actual_clicks IS NOT NULL OR actual_conversions IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS idx_demand_forecast_plans_line_target
    ON demand_forecast_plans(target_line,target_name,created_at DESC);

ALTER TABLE demand_forecast_plans DROP CONSTRAINT IF EXISTS demand_forecast_plans_comparison_count_check;
ALTER TABLE demand_forecast_plans ADD CONSTRAINT demand_forecast_plans_comparison_count_check CHECK (comparison_count >= 1);
ALTER TABLE demand_forecast_plans DROP CONSTRAINT IF EXISTS demand_forecast_plans_status_check;
ALTER TABLE demand_forecast_plans ADD CONSTRAINT demand_forecast_plans_status_check CHECK (status IN ('awaiting_inputs','awaiting_comparison_candidates','forecasted','observed'));

-- Web Search does not report per-query external-engine charges. Preserve
-- unknown separately from a measured $0 provider charge. Cache status was not
-- captured by historical rows; newer live-search rows record it in cost_note.
ALTER TABLE demand_research_runs ALTER COLUMN provider_cost_usd DROP NOT NULL;
UPDATE demand_research_runs
SET provider_cost_usd = NULL,
    cost_note = 'Search-engine charges and local host allocation are unmeasured; cache status was not captured for this historical row.'
WHERE source = 'web-search.live' AND cost_note LIKE 'No paid provider was called%';
UPDATE demand_research_runs
SET cost_note = 'Search-engine charges and local host allocation are unmeasured; cache status was not captured for this historical row.'
WHERE source = 'web-search.live' AND cost_note LIKE 'Web Search does not report SearXNG engine charges or local host cost per query%';

-- Community-source discussion metadata. Do not store issue bodies or authors.
ALTER TABLE demand_research_evidence ADD COLUMN IF NOT EXISTS discussion_count INTEGER NOT NULL DEFAULT 0;
ALTER TABLE demand_research_evidence ADD COLUMN IF NOT EXISTS source_created_at TIMESTAMPTZ;
ALTER TABLE demand_research_evidence ADD COLUMN IF NOT EXISTS source_updated_at TIMESTAMPTZ;

ALTER TABLE demand_target_scores ADD COLUMN IF NOT EXISTS method_version VARCHAR(64) NOT NULL DEFAULT 'SP2-target-score/1.0-2026-11-21';

-- Earlier demand rows were all labeled web-search.live, including queries
-- whose only returned evidence came from the GitHub community adapter. Recover
-- source labels from the archived status payload instead of retaining that
-- false provider attribution.
WITH source_sets AS (
    SELECT r.id,
        COALESCE(array_agg(DISTINCT CASE entry.item->>'name'
            WHEN 'SERP make-up' THEN 'web-search.live'
            WHEN 'Community demand' THEN 'github-issues'
            WHEN 'Bing Webmaster keyword stats' THEN 'bing-keyword-stats'
            ELSE lower(replace(entry.item->>'name', ' ', '-'))
        END) FILTER (WHERE entry.item->>'status' = 'available'), ARRAY[]::TEXT[]) AS providers
    FROM demand_research_runs r
    LEFT JOIN LATERAL jsonb_array_elements(r.source_status) AS entry(item) ON true
    WHERE r.source = 'web-search.live'
    GROUP BY r.id
)
UPDATE demand_research_runs r
SET source = CASE
    WHEN cardinality(source_sets.providers) = 0 THEN 'no-source'
    WHEN cardinality(source_sets.providers) = 1 THEN source_sets.providers[1]
    ELSE 'multi'
END
FROM source_sets
WHERE r.id = source_sets.id;

-- The public GitHub issue API has no per-call charge. For older records whose
-- only returned source was GitHub, make provider spend explicit while keeping
-- local host allocation in cost_note as unmeasured.
UPDATE demand_research_runs
SET provider_cost_usd = 0,
    cost_note = 'GitHub public issue-search provider spend: USD 0.00 for this query. GitHub cache state and local host allocation are unreported.'
WHERE source = 'github-issues' AND provider_cost_usd IS NULL;
