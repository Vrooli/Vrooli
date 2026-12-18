package providers_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/registry"

	"search-hub/internal/providers"
)

func TestRenderBodyPropagatesFederatedScopeWithoutLosingProviderFilters(t *testing.T) {
	template := `{"query":"{{query}}","limit":{{limit}},"scope":"{{scope}}","roles":["implementation"],"families":["FACT_FAMILY_SYMBOLS"]}`
	body, err := providers.RenderBodyWithScope(template, "find Search", 7, "code", "scenario:code-facts")
	require.NoError(t, err)
	var payload struct {
		Query    string   `json:"query"`
		Limit    int      `json:"limit"`
		Scope    string   `json:"scope"`
		Roles    []string `json:"roles"`
		Families []string `json:"families"`
	}
	require.NoError(t, json.Unmarshal([]byte(body), &payload))
	require.Equal(t, "find Search", payload.Query)
	require.Equal(t, 7, payload.Limit)
	require.Equal(t, "scenario:code-facts", payload.Scope)
	require.Equal(t, []string{"implementation"}, payload.Roles)
	require.Equal(t, []string{"FACT_FAMILY_SYMBOLS"}, payload.Families)
}

func TestRenderBodyRejectsUnsupportedScope(t *testing.T) {
	body, err := providers.RenderBodyWithScope(`{"scope":"{{scope_value}}"}`, "recall", 5, "record", "team:problem-triage")
	require.ErrorContains(t, err, `scope "team:problem-triage" is unsupported`)
	require.Empty(t, body)
}

// TestMapResultsCLIHealthFixture is the Phase 3 proof that the generic mapping
// path turns a real cli-health SearchService.Search response into unified
// SearchHits using ONLY the cli-health.commands descriptor's ResultMapping — no
// provider-specific code. This is the no-conditional-monolith invariant made
// concrete: the same MapResults handles every provider; the descriptor differs.
func TestMapResultsCLIHealthFixture(t *testing.T) {
	body := readFixture(t, "cli_health_search.json")

	hits, err := providers.MapResults(cliHealthCommandsDescriptor(), body)
	require.NoError(t, err)
	require.Len(t, hits, 3)

	first := hits[0]
	require.Equal(t, "cli-health.commands", first.ProviderId)
	require.Equal(t, "cli-health", first.ProviderGroup)
	require.Equal(t, "command", first.Type)
	require.Equal(t, "scenario restart", first.Id)
	require.Equal(t, "scenario restart", first.Title)
	require.Equal(t, "Restart a scenario's API and UI processes through the lifecycle system.", first.Snippet)
	require.Equal(t, "scenario restart", first.Path)
	require.InDelta(t, 0.91, first.Score, 1e-9)
	require.Zero(t, first.RerankScore, "pre-rerank: rerank_score stays zero until Phase 6")

	// Order is preserved from the provider response (no re-ranking yet).
	require.Equal(t, "scenario logs", hits[1].Id)
	require.Equal(t, "test-genie execute", hits[2].Id)
	require.InDelta(t, 0.42, hits[2].Score, 1e-9)
}

func TestMapResultsScoreNormalization(t *testing.T) {
	cases := []struct {
		name  string
		scale registryv1.ScoreScale
		raw   float64
		want  float64
	}{
		{"cosine passthrough", registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1, 0.5, 0.5},
		{"cosine clamps high", registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1, 1.4, 1.0},
		{"percent divides", registryv1.ScoreScale_SCORE_SCALE_PERCENT_0_100, 80, 0.8},
		{"percent clamps", registryv1.ScoreScale_SCORE_SCALE_PERCENT_0_100, 140, 1.0},
		{"raw passthrough", registryv1.ScoreScale_SCORE_SCALE_RAW, 12.5, 12.5},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := mappingDescriptor(tc.scale, "", "")
			body := singleResult(t, tc.raw)
			hits, err := providers.MapResults(d, body)
			require.NoError(t, err)
			require.Len(t, hits, 1)
			require.InDelta(t, tc.want, hits[0].Score, 1e-9)
		})
	}
}

func TestMapResultsSupportsIndexedArraySegmentsInNativeRankEvidence(t *testing.T) {
	d := mappingDescriptor(registryv1.ScoreScale_SCORE_SCALE_RAW, "", "")
	d.ResultMapping.ResultsPath = "hits"
	d.ResultMapping.IdField = "stableHitId"
	d.ResultMapping.TitleField = "run.label"
	d.ResultMapping.SnippetField = "snippet"
	d.ResultMapping.ScoreField = "rankEvidence.0.score"
	d.ResultMapping.PathField = "deepLink"
	d.ResultMapping.WeakField = "weak"
	d.ResultMapping.MetadataFields = map[string]string{"run_id": "runId", "event_id": "eventId", "provenance": "provenance"}
	d.ResultMapping.RankEvidenceField = "rankEvidence"
	d.ResultMapping.CoverageField = "coverage"
	d.ResultMapping.DegradationsField = "degradations"
	d.ResultMapping.NextCursorField = "nextPageCursor"
	body := []byte(`{"hits":[{"stableHitId":"hit-1","runId":"run-1","eventId":"evt-1","run":{"label":"Prior correction"},"snippet":"the corrected analysis","provenance":{"harness":"codex","projectScope":"path:/workspace"},"rankEvidence":[{"leg":"CONVERSATION_SEARCH_LEG_LEXICAL","rank":1,"score":0.73,"explanation":"exact phrase"}],"deepLink":"/runs/run-1?event=evt-1","weak":true}],"nextPageCursor":"cursor-2","coverage":{"canonicalVisibleMessages":"8","catalogDocuments":"8","lexicalDocuments":"8","semanticDocuments":"5","pendingDocuments":"3","lexicalRatio":1,"semanticRatio":0.625,"lastReconciledAt":"2026-09-04T20:00:00Z","sourceCheckpoint":"seq:8","orphanDocuments":"0","freshnessLagMs":"25"},"degradations":[{"reason":"CONVERSATION_SEARCH_DEGRADATION_REASON_SEMANTIC_UNAVAILABLE","leg":"CONVERSATION_SEARCH_LEG_SEMANTIC","detail":"vector store unavailable","retryable":true}]}`)

	mapped, err := providers.MapResponse(d, body)
	require.NoError(t, err)
	hits := mapped.Hits
	require.Len(t, hits, 1)
	require.Equal(t, "hit-1", hits[0].Id)
	require.Equal(t, "Prior correction", hits[0].Title)
	require.Equal(t, "/runs/run-1?event=evt-1", hits[0].Path)
	require.InDelta(t, 0.73, hits[0].Score, 1e-9)
	require.NotNil(t, hits[0].Confidence)
	require.True(t, hits[0].Confidence.Weak)
	require.Equal(t, "run-1", hits[0].Metadata.GetFields()["run_id"].GetStringValue())
	require.Equal(t, "codex", hits[0].Metadata.GetFields()["provenance"].GetStructValue().GetFields()["harness"].GetStringValue())
	require.Len(t, hits[0].RankEvidence, 1)
	require.Equal(t, "CONVERSATION_SEARCH_LEG_LEXICAL", hits[0].RankEvidence[0].Leg)
	require.Equal(t, int32(1), hits[0].RankEvidence[0].Rank)
	require.Equal(t, "cursor-2", mapped.NextCursor)
	require.Equal(t, uint64(8), mapped.Coverage.CatalogDocuments)
	require.Equal(t, uint64(5), mapped.Coverage.SemanticDocuments)
	require.Len(t, mapped.Degradations, 1)
	require.True(t, mapped.Degradations[0].Retryable)
}

func TestMapResponseCarriesProviderStringDegradedStages(t *testing.T) {
	d := mappingDescriptor(registryv1.ScoreScale_SCORE_SCALE_RAW, "", "")
	d.ResultMapping.DegradationsField = "degradedStages"
	mapped, err := providers.MapResponse(d, []byte(`{"results":[],"degradedStages":["lexical_budget_exhausted","semantic"]}`))
	require.NoError(t, err)
	require.Len(t, mapped.Degradations, 2)
	require.Equal(t, "lexical_budget_exhausted", mapped.Degradations[0].GetReason())
	require.Equal(t, "provider", mapped.Degradations[0].GetLeg())
	require.True(t, mapped.Degradations[0].GetRetryable())
	require.Equal(t, "semantic", mapped.Degradations[1].GetReason())
	require.False(t, mapped.Degradations[1].GetRetryable())
}

func TestMapResultsFilterField(t *testing.T) {
	// One endpoint, two leaves: keep only kind == "surface".
	d := mappingDescriptor(registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1, "kind", "surface")
	body := []byte(`{"results":[
		{"id":"a","title":"Login page","score":0.8,"kind":"surface"},
		{"id":"b","title":"Login widget","score":0.7,"kind":"widget"},
		{"id":"c","title":"Home page","score":0.6,"kind":"surface"}
	]}`)

	hits, err := providers.MapResults(d, body)
	require.NoError(t, err)
	require.Len(t, hits, 2)
	require.Equal(t, "a", hits[0].Id)
	require.Equal(t, "c", hits[1].Id)
}

func TestMapResultsPresenceField(t *testing.T) {
	// ui-health-style: one endpoint returns all surfaces; the widgets leaf keeps
	// only results where the `widget` object is populated (presence, not value —
	// there is no "widget" kind to equality-filter on).
	d := &registryv1.ProviderDescriptor{
		ProviderId:    "ui-health.widgets",
		ProviderGroup: "ui-health",
		Type:          "widget",
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath:   "results",
			IdField:       "filePath",
			TitleField:    "displayName",
			ScoreField:    "score",
			PathField:     "filePath",
			ScoreScale:    registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
			PresenceField: "widget",
		},
	}
	body := []byte(`{"results":[
		{"displayName":"Plain page","filePath":"a.tsx","score":0.8},
		{"displayName":"Chat widget","filePath":"b.tsx","score":0.7,"widget":{"slug":"chat","entry":"Chat"}},
		{"displayName":"Empty widget obj","filePath":"c.tsx","score":0.6,"widget":{}},
		{"displayName":"Null widget","filePath":"d.tsx","score":0.5,"widget":null}
	]}`)

	hits, err := providers.MapResults(d, body)
	require.NoError(t, err)
	require.Len(t, hits, 1, "only the populated-widget surface is kept (empty/null/absent are dropped)")
	require.Equal(t, "b.tsx", hits[0].Id)
	require.Equal(t, "Chat widget", hits[0].Title)
}

func TestMapResultsConfidenceAndLocations(t *testing.T) {
	d := &registryv1.ProviderDescriptor{
		ProviderId:    "architecture-cartographer.domain-map",
		ProviderGroup: "architecture-cartographer",
		Type:          "domain",
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath:     "results",
			IdField:         "id",
			TitleField:      "id",
			SnippetField:    "responsibility",
			ScoreField:      "score",
			ScoreScale:      registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
			ConfidenceField: "confidence",
			LocationsField:  "paths",
		},
	}
	body := []byte(`{"results":[{
		"id":"plan-manager/authoring",
		"responsibility":"Turn intent into plans.",
		"score":0.033,
		"paths":["scenarios/plan-manager/api/internal/authoring/","packages/proto/schemas/plan-manager/v1/authoring/"],
		"confidence":{"weak":true,"regime":"fused"}
	}]}`)

	hits, err := providers.MapResults(d, body)
	require.NoError(t, err)
	require.Len(t, hits, 1)

	h := hits[0]
	require.Equal(t, "scenarios/plan-manager/api/internal/authoring/", h.Path, "first location becomes back-compatible path")
	require.Equal(t, []string{
		"scenarios/plan-manager/api/internal/authoring/",
		"packages/proto/schemas/plan-manager/v1/authoring/",
	}, h.Locations)
	require.NotNil(t, h.GetConfidence())
	require.True(t, h.GetConfidence().GetWeak())
	require.Equal(t, "fused", h.GetConfidence().GetRegime())
}

func TestMapResultsBareWeakRegimeCompatibility(t *testing.T) {
	d := mappingDescriptor(registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1, "", "")
	d.ResultMapping.WeakField = "weak"
	d.ResultMapping.RegimeField = "regime"
	body := []byte(`{"results":[{"id":"x","title":"X","score":0.5,"weak":true,"regime":"cosine"}]}`)

	hits, err := providers.MapResults(d, body)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.True(t, hits[0].GetConfidence().GetWeak())
	require.Equal(t, "cosine", hits[0].GetConfidence().GetRegime())
}

func TestMapResultsRecordsLessonCarried(t *testing.T) {
	// swarm-manager.records now federates through the RICH POST
	// /api/v1/records/search endpoint, whose response is
	// {hits:[{record:{...},score}]}. The descriptor maps the record's
	// trigger→title and approach→snippet (nested dot-paths) so a federated hit
	// carries the LESSON — how a prior agent solved the problem — not just an id
	// (the regression this whole adoption loop fixes: the old thin /search/ai
	// descriptor surfaced only record_id + scenario). Mirrors the result_mapping
	// in swarm-manager's `.vrooli/search.json`.
	d := recordsDescriptor()
	body := []byte(`{"hits":[{"record":{` +
		`"id":"rec-abc123","kind":"fix","scenario":"web-console",` +
		`"trigger":"voice auto-stop silence race",` +
		`"approach":"debounce the VAD stop events behind a 300ms timer so a mid-utterance silence dip never ends the turn",` +
		`"outcome":"shipped"},"score":0.83}]}`)

	hits, err := providers.MapResults(d, body)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Equal(t, "swarm-manager.records", hits[0].ProviderId)
	require.Equal(t, "swarm-manager", hits[0].ProviderGroup)
	require.Equal(t, "record", hits[0].Type)
	require.Equal(t, "rec-abc123", hits[0].Id)
	require.Equal(t, "rec-abc123", hits[0].Path)
	require.Equal(t, "voice auto-stop silence race", hits[0].Title, "title nests from record.trigger")
	require.Equal(t,
		"debounce the VAD stop events behind a 300ms timer so a mid-utterance silence dip never ends the turn",
		hits[0].Snippet,
		"the approach (the lesson) must ride through as the snippet, not just an id")
	require.InDelta(t, 0.83, hits[0].Score, 1e-9)
}

func TestMapResultsErrors(t *testing.T) {
	d := mappingDescriptor(registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1, "", "")

	t.Run("malformed json", func(t *testing.T) {
		_, err := providers.MapResults(d, []byte("{not json"))
		require.Error(t, err)
	})

	t.Run("results_path not an array", func(t *testing.T) {
		_, err := providers.MapResults(d, []byte(`{"results":{"oops":true}}`))
		require.Error(t, err)
	})

	t.Run("missing results yields empty, not error", func(t *testing.T) {
		hits, err := providers.MapResults(d, []byte(`{"results":[]}`))
		require.NoError(t, err)
		require.Empty(t, hits)
	})

	t.Run("absent results_path yields empty, not error (no-match response)", func(t *testing.T) {
		// A provider (e.g. ui-health) that omits the results key entirely on a
		// zero-result query must map to an honest empty group, never a degraded
		// mapping error. Regression guard for the F.5/G.4/I.4 adapter bug.
		hits, err := providers.MapResults(d, []byte(`{"total":0}`))
		require.NoError(t, err)
		require.Empty(t, hits)
	})

	t.Run("null results_path yields empty, not error", func(t *testing.T) {
		hits, err := providers.MapResults(d, []byte(`{"results":null}`))
		require.NoError(t, err)
		require.Empty(t, hits)
	})

	t.Run("numeric id coerced to string", func(t *testing.T) {
		hits, err := providers.MapResults(d, []byte(`{"results":[{"id":42,"title":"t","score":0.5}]}`))
		require.NoError(t, err)
		require.Len(t, hits, 1)
		require.Equal(t, "42", hits[0].Id)
	})
}

// cliHealthCommandsDescriptor builds the cli-health.commands descriptor the
// fixture test maps against. It mirrors the result_mapping in cli-health's
// `.vrooli/search.json` (id/title/path = "name", snippet = "description"). It is
// inlined here because search-hub no longer ships any provider descriptor — the
// generic adapter is exercised against a representative descriptor, and the real
// one now lives in cli-health's own SSOT and is self-registered at boot.
func cliHealthCommandsDescriptor() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "cli-health.commands",
		ProviderGroup: "cli-health",
		Bucket:        registryv1.Bucket_BUCKET_DO,
		Type:          "command",
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath:  "results",
			IdField:      "name",
			TitleField:   "name",
			ScoreField:   "score",
			SnippetField: "description",
			PathField:    "name",
			ScoreScale:   registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
		},
	}
}

// recordsDescriptor mirrors swarm-manager.records' result_mapping from its
// `.vrooli/search.json`: the rich /api/v1/records/search response nests the
// narrative under record.{id,trigger,approach}, so a federated hit carries the
// lesson. Inlined here for the same reason as cliHealthCommandsDescriptor —
// search-hub ships no provider descriptors; the real one self-registers from the
// scenario's own SSOT at boot.
func recordsDescriptor() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "swarm-manager.records",
		ProviderGroup: "swarm-manager",
		Bucket:        registryv1.Bucket_BUCKET_KNOW,
		Type:          "record",
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath:  "hits",
			IdField:      "record.id",
			TitleField:   "record.trigger",
			SnippetField: "record.approach",
			ScoreField:   "score",
			PathField:    "record.id",
			ScoreScale:   registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
		},
	}
}

// mappingDescriptor builds a minimal descriptor whose result items live at
// results[] with flat id/title/score fields, plus an optional filter.
func mappingDescriptor(scale registryv1.ScoreScale, filterField, filterValue string) *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "fixture.leaf",
		ProviderGroup: "fixture",
		Type:          "thing",
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath: "results",
			IdField:     "id",
			TitleField:  "title",
			ScoreField:  "score",
			PathField:   "id",
			ScoreScale:  scale,
			FilterField: filterField,
			FilterValue: filterValue,
		},
	}
}

func singleResult(t *testing.T, score float64) []byte {
	t.Helper()
	return []byte(`{"results":[{"id":"x","title":"X","score":` +
		strconv.FormatFloat(score, 'f', -1, 64) + `}]}`)
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return b
}

// measureDescriptor builds a measures-provider descriptor whose ResultMapping
// carries a measure_field, so MapResults decodes the per-item measure object
// into SearchHit.Measure (the only switch that turns on the carrier).
func measureDescriptor() *registryv1.ProviderDescriptor {
	return &registryv1.ProviderDescriptor{
		ProviderId:    "measures-health.measures",
		ProviderGroup: "measures-health",
		Type:          "measure",
		ResultMapping: &registryv1.ResultMapping{
			ResultsPath:  "results",
			IdField:      "measure.measure_id",
			TitleField:   "measure.measure_id",
			SnippetField: "measure.answer",
			ScoreField:   "score",
			ScoreScale:   registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1,
			MeasureField: "measure",
		},
	}
}

// TestMapResultsMeasureCarrier_Executed proves a read-only measure that was
// auto-executed carries its answer + executed_query through the generic adapter
// into SearchHit.measure — no measure-specific code in the adapter, only the
// descriptor's measure_field.
func TestMapResultsMeasureCarrier_Executed(t *testing.T) {
	body := []byte(`{"results":[{
		"score":0.91,
		"measure":{
			"measure_id":"backlog.completed",
			"scenario":"swarm-manager",
			"params":{"window":"this_week"},
			"answer":"42 backlog items completed (this_week)",
			"effect":"read",
			"executed_query":"SELECT count(*) ...",
			"confidence":1.0
		}
	}]}`)

	hits, err := providers.MapResults(measureDescriptor(), body)
	require.NoError(t, err)
	require.Len(t, hits, 1)

	h := hits[0]
	require.InDelta(t, 0.91, h.Score, 1e-9)
	require.Equal(t, "backlog.completed", h.Id, "id_field reaches into the measure object")
	require.Equal(t, "42 backlog items completed (this_week)", h.Snippet)

	m := h.GetMeasure()
	require.NotNil(t, m, "measure carrier must be populated")
	require.Equal(t, "backlog.completed", m.GetMeasureId())
	require.Equal(t, "swarm-manager", m.GetScenario())
	require.Equal(t, "this_week", m.GetParams()["window"])
	require.Equal(t, "42 backlog items completed (this_week)", m.GetAnswer())
	require.Equal(t, "read", m.GetEffect())
	require.Equal(t, "SELECT count(*) ...", m.GetExecutedQuery())
	require.InDelta(t, 1.0, m.GetConfidence(), 1e-9)
	require.Empty(t, m.GetNeeds())
}

// TestMapResultsMeasureCarrier_Needs proves an under-specified measure carries
// needs[] and no answer.
func TestMapResultsMeasureCarrier_Needs(t *testing.T) {
	body := []byte(`{"results":[{
		"score":0.8,
		"measure":{
			"measure_id":"backlog.completed",
			"scenario":"swarm-manager",
			"needs":["initiative"],
			"effect":"read",
			"confidence":1.0
		}
	}]}`)

	hits, err := providers.MapResults(measureDescriptor(), body)
	require.NoError(t, err)
	require.Len(t, hits, 1)

	m := hits[0].GetMeasure()
	require.NotNil(t, m)
	require.Equal(t, []string{"initiative"}, m.GetNeeds())
	require.Empty(t, m.GetAnswer(), "an unresolved measure carries no answer")
	require.Empty(t, m.GetExecutedQuery())
}

// TestMapResultsMeasureCarrier_WriteUnexecuted proves a write measure carries
// resolved params but no answer (the confirmation case).
func TestMapResultsMeasureCarrier_WriteUnexecuted(t *testing.T) {
	body := []byte(`{"results":[{
		"score":0.95,
		"measure":{
			"measure_id":"backlog.archive",
			"scenario":"swarm-manager",
			"params":{"window":"last_month"},
			"effect":"write",
			"confidence":1.0
		}
	}]}`)

	hits, err := providers.MapResults(measureDescriptor(), body)
	require.NoError(t, err)
	m := hits[0].GetMeasure()
	require.NotNil(t, m)
	require.Equal(t, "write", m.GetEffect())
	require.Equal(t, "last_month", m.GetParams()["window"])
	require.Empty(t, m.GetAnswer(), "a write measure is never auto-executed")
}

// TestMapResultsNoMeasureField_LeavesMeasureNil proves a retrieval provider
// (no measure_field) leaves SearchHit.measure unset even if items happen to
// carry a "measure" key — the carrier is opt-in via the descriptor.
func TestMapResultsNoMeasureField_LeavesMeasureNil(t *testing.T) {
	d := mappingDescriptor(registryv1.ScoreScale_SCORE_SCALE_COSINE_0_1, "", "")
	body := []byte(`{"results":[{"id":"x","title":"X","score":0.5,"measure":{"measure_id":"should.be.ignored"}}]}`)
	hits, err := providers.MapResults(d, body)
	require.NoError(t, err)
	require.Len(t, hits, 1)
	require.Nil(t, hits[0].GetMeasure(), "no measure_field ⇒ measure stays nil")
}
