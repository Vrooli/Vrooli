package classification

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	inferenceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference/inference_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

const (
	qualityCatalog  = "../../../.vrooli/memory-categories.json"
	qualityGold     = "testdata/quality.json"
	qualityEnum     = "classify.fast"
	qualityDecision = "decide.local.accurate"
)

type qualityExample struct {
	ID, Kind, Body, Evidence, Hint, ImportKey string
	Expected                                  []string
}

type qualityCounts struct {
	TP, TN, FP, FN, Errors, PositiveErrors int
	Precision, Recall                      *float64
}

func (c *qualityCounts) add(expected bool, answer decision) {
	switch {
	case answer.failure != "":
		c.Errors++
		if expected {
			c.PositiveErrors++
		}
	case expected && answer.match:
		c.TP++
	case expected:
		c.FN++
	case answer.match:
		c.FP++
	default:
		c.TN++
	}
	if n := c.TP + c.FP; n > 0 {
		value := float64(c.TP) / float64(n)
		c.Precision = &value
	}
	if n := c.TP + c.FN + c.PositiveErrors; n > 0 {
		value := float64(c.TP) / float64(n)
		c.Recall = &value
	}
}

type qualityAnswer struct {
	Fixture, Kind, Category                 string
	Expected, Matched                       bool
	Failure                                 string             `json:",omitempty"`
	Method, Provider, Model, Role, Locality string             `json:",omitempty"`
	LatencyMS                               int64              `json:",omitempty"`
	Candidates                              []qualityCandidate `json:",omitempty"`
}

type qualityCandidate struct {
	Role, Status string
	Reason       string `json:",omitempty"`
}

type qualityResult struct {
	GoldSHA256 string
	Pin        string
	Fixtures   int
	Exact      int
	Total      qualityCounts
	Categories map[string]qualityCounts
	Kinds      map[string]qualityCounts
	Methods    map[string]qualityCounts
	Versions   map[string]string
	ElapsedMS  map[string]int64
	Answers    []qualityAnswer
}

type qualityClient struct {
	t *testing.T
	DecideClient
	pin     string
	results []*inferencev1.DecideResponse
}

func (c *qualityClient) DecideBatch(ctx context.Context, req *connect.Request[inferencev1.DecideBatchRequest]) (*connect.Response[inferencev1.DecideBatchResponse], error) {
	require.Equal(c.t, decisionRole, req.Msg.GetRole())
	require.Equal(c.t, sharedv1.Profile_PROFILE_LOCAL_ONLY, req.Msg.GetProfile())
	require.Equal(c.t, sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL, req.Msg.GetPrivacyClass())
	require.NotEmpty(c.t, req.Msg.GetPrivacyProvenance())
	req.Msg.PrivacyProvenance = "source_ledger.synthetic_quality_validation"
	req.Msg.PinResourceRole = c.pin
	c.results = nil
	response, err := c.DecideClient.DecideBatch(ctx, req)
	if response != nil {
		c.results = response.Msg.GetResults()
	}
	return response, err
}

func loadQualityExamples(t *testing.T, catalog []Category) ([]qualityExample, string) {
	t.Helper()
	raw, err := os.ReadFile(qualityGold)
	require.NoError(t, err)
	var fixtures []qualityExample
	require.NoError(t, json.Unmarshal(raw, &fixtures))
	require.NotEmpty(t, fixtures)

	ids := make(map[string]bool)
	for _, fixture := range fixtures {
		require.NotEmpty(t, fixture.ID)
		require.NotEmpty(t, fixture.Body, fixture.ID)
		require.NotEmpty(t, fixture.Kind, fixture.ID)
		require.NotNil(t, fixture.Expected, fixture.ID)
		require.False(t, ids[fixture.ID], fixture.ID)
		ids[fixture.ID] = true
		labels := make(map[string]bool)
		for _, expected := range fixture.Expected {
			require.False(t, labels[expected], "%s repeats %s", fixture.ID, expected)
			labels[expected] = true
			require.True(t, slices.ContainsFunc(catalog, func(c Category) bool {
				return c.ID == expected
			}), "%s has unknown category %s", fixture.ID, expected)
		}
	}
	for _, category := range catalog {
		positives := 0
		for _, fixture := range fixtures {
			if slices.Contains(fixture.Expected, category.ID) {
				positives++
			}
		}
		require.Positive(t, positives, "%s needs positives", category.ID)
		require.Less(t, positives, len(fixtures), "%s needs negatives", category.ID)
	}
	return fixtures, fmt.Sprintf("%x", sha256.Sum256(raw))
}

func evaluateClassification(t *testing.T, client *qualityClient, catalog []Category, fixtures []qualityExample) qualityResult {
	t.Helper()
	items := make([]observation, len(fixtures))
	for i, f := range fixtures {
		items[i] = observation{kind: f.Kind, body: f.Body, evidence: f.Evidence, hint: f.Hint, importKey: f.ImportKey}
	}
	report := qualityResult{
		Pin: client.pin, Fixtures: len(fixtures),
		Categories: map[string]qualityCounts{}, Kinds: map[string]qualityCounts{}, Methods: map[string]qualityCounts{},
		Versions: map[string]string{}, ElapsedMS: map[string]int64{},
	}
	wrong := make(map[string]bool)
	for _, category := range catalog {
		start := time.Now()
		for from := 0; from < len(items); from += batchSize {
			to := min(from+batchSize, len(items))
			ctx, cancel := context.WithTimeout(t.Context(), decisionTimeout)
			decisions, routeErr := classify(ctx, client, category, items[from:to])
			cancel()
			if len(decisions) == 0 {
				require.Error(t, routeErr)
				decisions = make([]decision, to-from)
				for i := range decisions {
					decisions[i].failure = routeErr.Error()
				}
			}
			resultIndex := 0
			for i, d := range decisions {
				f := fixtures[from+i]
				expected := slices.Contains(f.Expected, category.ID)
				answer := qualityAnswer{
					Fixture: f.ID, Kind: f.Kind, Category: category.ID,
					Expected: expected, Matched: d.match, Failure: d.failure, Method: d.method,
				}
				if !matchesSource(category.Sources, items[from+i]) {
					if resultIndex < len(client.results) {
						result := client.results[resultIndex]
						answer.Method = result.GetMethod().String()
						answer.Provider = result.GetProvider()
						answer.Model = result.GetModel()
						answer.Role = result.GetResourceRole()
						answer.Locality = result.GetLocality()
						answer.LatencyMS = result.GetLatencyMs()
						for _, attempt := range result.GetCandidates() {
							answer.Candidates = append(answer.Candidates, qualityCandidate{
								Role: attempt.GetResourceRole(), Status: attempt.GetStatus().String(), Reason: attempt.GetReason(),
							})
						}
					}
					resultIndex++
				}
				report.Answers = append(report.Answers, answer)
				report.Total.add(expected, d)
				count := report.Categories[category.ID]
				count.add(expected, d)
				report.Categories[category.ID] = count
				count = report.Kinds[f.Kind]
				count.add(expected, d)
				report.Kinds[f.Kind] = count
				count = report.Methods[answer.Method]
				count.add(expected, d)
				report.Methods[answer.Method] = count
				if d.failure != "" || d.match != expected {
					wrong[f.ID] = true
				}
			}
		}
		report.Versions[category.ID] = buildDefinition(category).version
		report.ElapsedMS[category.ID] = time.Since(start).Milliseconds()
	}
	report.Exact = len(fixtures) - len(wrong)
	return report
}

func qualityLoopback(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "http" && u.User == nil &&
		(u.Path == "" || u.Path == "/") && u.RawQuery == "" && u.Fragment == "" &&
		net.ParseIP(u.Hostname()).IsLoopback()
}

func compareClassificationQuality(baseline, current qualityResult) error {
	if baseline.GoldSHA256 != current.GoldSHA256 || baseline.Pin != current.Pin ||
		baseline.Fixtures != current.Fixtures || len(baseline.Answers) != len(current.Answers) ||
		len(baseline.Categories) != len(current.Categories) {
		return errors.New("evaluation fixtures, categories, or route pin differ from the baseline")
	}
	if baseline.Total.Errors != 0 || current.Total.Errors != 0 {
		return errors.New("cannot compare evaluations with unanswered decisions")
	}
	type answerKey struct{ category, fixture string }
	answers := make(map[answerKey]qualityAnswer, len(baseline.Answers))
	for _, answer := range baseline.Answers {
		answers[answerKey{answer.Category, answer.Fixture}] = answer
	}
	for _, answer := range current.Answers {
		base, ok := answers[answerKey{answer.Category, answer.Fixture}]
		if !ok || base.Expected != answer.Expected || base.Method != answer.Method ||
			base.Provider != answer.Provider || base.Model != answer.Model ||
			base.Role != answer.Role || base.Locality != answer.Locality {
			return fmt.Errorf("different answering route or denominator for %s/%s", answer.Category, answer.Fixture)
		}
	}
	var regressions []error
	for category, base := range baseline.Categories {
		now, ok := current.Categories[category]
		if !ok {
			return fmt.Errorf("missing category %s", category)
		}
		if now.FP > base.FP || now.FN > base.FN {
			regressions = append(regressions, fmt.Errorf("%s false positives %d -> %d, false negatives %d -> %d",
				category, base.FP, now.FP, base.FN, now.FN))
		}
	}
	if current.Exact < baseline.Exact {
		regressions = append(regressions, fmt.Errorf("exact classifications %d -> %d", baseline.Exact, current.Exact))
	}
	return errors.Join(regressions...)
}

func TestClassificationQualityGold(t *testing.T) {
	catalog, err := LoadCatalog(qualityCatalog)
	require.NoError(t, err)
	loadQualityExamples(t, catalog)
}

func TestClassificationQualityDetectsRegressionAndMissingAnswer(t *testing.T) {
	category := Category{ID: "defect-report", Sources: []SourceRule{{Kind: "typed", RequestKeyPrefix: "quality-example/"}}}
	fixtures := []qualityExample{
		{ID: "source", Kind: "typed", ImportKey: "request:quality-example/one", Expected: []string{category.ID}},
		{ID: "positive", Kind: "observation", Expected: []string{category.ID}},
		{ID: "negative", Kind: "work-record"},
	}
	choices := []string{"matches", "unrelated"}
	var unavailable bool
	stub := decideFunc(func(_ context.Context, req *connect.Request[inferencev1.DecideBatchRequest]) (*connect.Response[inferencev1.DecideBatchResponse], error) {
		if unavailable {
			return nil, connect.NewError(connect.CodeUnavailable, errors.New("planted classifier outage"))
		}
		response := &inferencev1.DecideBatchResponse{}
		require.Len(t, req.Msg.GetItems(), len(choices))
		for i := range req.Msg.GetItems() {
			response.Results = append(response.Results, &inferencev1.DecideResponse{
				Method: inferencev1.DecisionMethod_DECISION_METHOD_LLM_ENUM,
				Model:  "test-model",
				Answers: []*inferencev1.DecisionAnswer{{
					QuestionId: category.ID, Type: inferencev1.DecisionQuestionType_DECISION_QUESTION_TYPE_CHOICE, Choice: choices[i],
				}},
			})
		}
		return connect.NewResponse(response), nil
	})
	client := &qualityClient{t: t, DecideClient: stub}
	evaluate := func() qualityResult {
		return evaluateClassification(t, client, []Category{category}, fixtures)
	}

	baseline := evaluate()
	require.Equal(t, 3, baseline.Exact)
	require.Equal(t, 2, baseline.Total.TP)
	require.Equal(t, 1, baseline.Total.TN)
	require.Equal(t, "ledger-source-rule", baseline.Answers[0].Method)
	require.NoError(t, compareClassificationQuality(baseline, evaluate()))

	differentModel := evaluate()
	differentModel.Answers[1].Model = "another-model"
	require.ErrorContains(t, compareClassificationQuality(baseline, differentModel), "different answering route")

	choices[0], choices[1] = "unrelated", "matches"
	regression := evaluate()
	require.Equal(t, 1, regression.Exact)
	require.Equal(t, 1, regression.Total.FN)
	require.Equal(t, 1, regression.Total.FP)
	require.ErrorContains(t, compareClassificationQuality(baseline, regression), "false positives 0 -> 1, false negatives 0 -> 1")

	choices[0], choices[1] = "malformed", "unrelated"
	incomplete := evaluate()
	require.Equal(t, 2, incomplete.Exact)
	require.Equal(t, 1, incomplete.Total.Errors)
	require.Equal(t, 1, incomplete.Total.PositiveErrors)
	require.InDelta(t, 0.5, *incomplete.Total.Recall, 0.0001)
	require.ErrorContains(t, compareClassificationQuality(baseline, incomplete), "unanswered decisions")

	unavailable = true
	outage := evaluate()
	require.Equal(t, 2, outage.Total.Errors)
	require.Equal(t, 1, outage.Total.TP, "the typed source rule remains available during a model outage")
	require.Equal(t, 0, outage.Total.TN, "a model refusal cannot count as a true negative")
	require.ErrorContains(t, compareClassificationQuality(baseline, outage), "unanswered decisions")
}

func TestLiveClassificationQuality(t *testing.T) {
	gateway := os.Getenv("SOURCE_LEDGER_EVAL_GATEWAY")
	if gateway == "" {
		t.Skip("set SOURCE_LEDGER_EVAL_GATEWAY to run the opt-in local model evaluation")
	}
	require.True(t, qualityLoopback(gateway), "gateway must be an HTTP loopback IP")
	catalogPath := os.Getenv("SOURCE_LEDGER_EVAL_CATALOG")
	if catalogPath == "" {
		catalogPath = qualityCatalog
	}
	pin := os.Getenv("SOURCE_LEDGER_EVAL_PIN")
	require.Contains(t, []string{"", qualityEnum, qualityDecision}, pin)
	catalog, err := LoadCatalog(catalogPath)
	require.NoError(t, err)
	fixtures, digest := loadQualityExamples(t, catalog)
	transport := &http.Transport{}
	defer transport.CloseIdleConnections()
	httpClient := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	client := &qualityClient{t: t, DecideClient: inferenceconnect.NewInferenceServiceClient(httpClient, gateway), pin: pin}
	report := evaluateClassification(t, client, catalog, fixtures)
	report.GoldSHA256 = digest

	raw, err := json.MarshalIndent(report, "", "  ")
	require.NoError(t, err)
	if path := os.Getenv("SOURCE_LEDGER_EVAL_REPORT"); path != "" {
		file, err := os.OpenFile(path, os.O_EXCL|os.O_WRONLY|os.O_CREATE, 0600)
		require.NoError(t, err)
		_, writeErr := file.Write(append(raw, '\n'))
		closeErr := file.Close()
		require.NoError(t, writeErr)
		require.NoError(t, closeErr)
	}
	categories, err := json.Marshal(report.Categories)
	require.NoError(t, err)
	t.Logf("exact=%d/%d categories=%s durations_ms=%v", report.Exact, report.Fixtures, categories, report.ElapsedMS)
	require.Zero(t, report.Total.Errors, "route failures leave quality unmeasured for those examples")
	if path := os.Getenv("SOURCE_LEDGER_EVAL_BASELINE"); path != "" {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		var baseline qualityResult
		require.NoError(t, json.Unmarshal(raw, &baseline))
		require.NoError(t, compareClassificationQuality(baseline, report))
	}
}
