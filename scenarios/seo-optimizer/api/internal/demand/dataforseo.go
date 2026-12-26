package demand

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	dataForSEOProvider       = "dataforseo-google-ads"
	dataForSEOBaseURL        = "https://api.dataforseo.com"
	dataForSEOVolumeTaskPost = "/v3/keywords_data/google_ads/search_volume/task_post"
	dataForSEOIdeasTaskPost  = "/v3/keywords_data/google_ads/keywords_for_keywords/task_post"
	dataForSEOGrantID        = "SP2-DATAFORSEO-TRIAL-20261121"
	dataForSEOMaxTasks       = 3
	dataForSEOTaskCostUSD    = 0.06
	dataForSEOMaxSpendUSD    = 0.18
)

const (
	dataForSEOVolume = "search_volume"
	dataForSEOIdeas  = "keyword_ideas"
)

// DataForSEO is a dormant, explicit client for the Standard Google Ads search
// volume task. It is deliberately not enabled by main.go: account creation,
// credential loading and task execution remain behind the existing operator
// sign-in/trial gates. Callers must recheck current official pricing before
// constructing this client. Submission and result retrieval are separate so
// the Standard task can complete asynchronously. Neither method retries.
type DataForSEO struct {
	client   *http.Client
	login    string
	password string
	baseURL  string
	now      func() time.Time
}

func NewDataForSEO(login, password string, client *http.Client) (*DataForSEO, error) {
	if strings.TrimSpace(login) == "" || strings.TrimSpace(password) == "" {
		return nil, fmt.Errorf("DataForSEO credentials are required")
	}
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	// Copy caller configuration but disable automatic redirect follow-up: a
	// provider response must never create an implicit second request.
	clientCopy := *client
	clientCopy.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &DataForSEO{client: &clientCopy, login: login, password: password, baseURL: dataForSEOBaseURL, now: time.Now}, nil
}

type DataForSEOTaskRef struct {
	ID                string    `json:"provider_task_id"`
	Kind              string    `json:"task_kind"`
	TargetLine        string    `json:"target_line"`
	TargetName        string    `json:"target_name,omitempty"`
	Keyword           string    `json:"keyword"`
	Location          string    `json:"location"`
	Language          string    `json:"language"`
	PeriodStart       time.Time `json:"period_start"`
	PeriodEnd         time.Time `json:"period_end"`
	SubmittedAt       time.Time `json:"submitted_at"`
	SubmissionCostUSD *float64  `json:"submission_cost_usd"`
}

// submitVolume creates one Standard task and returns its durable provider task
// reference. It does not wait, poll, or submit again. The caller must persist
// this reference before any later retrieval attempt. Only the trial gateway
// calls this after atomically reserving a task slot and budget.
func (d *DataForSEO) submitVolume(ctx context.Context, in Request) (DataForSEOTaskRef, error) {
	return d.submit(ctx, in, dataForSEOVolume)
}

func (d *DataForSEO) submitIdeas(ctx context.Context, in Request) (DataForSEOTaskRef, error) {
	return d.submit(ctx, in, dataForSEOIdeas)
}

func (d *DataForSEO) submit(ctx context.Context, in Request, kind string) (DataForSEOTaskRef, error) {
	if d == nil || d.client == nil || d.login == "" || d.password == "" {
		return DataForSEOTaskRef{}, fmt.Errorf("DataForSEO client is not configured")
	}
	keyword := strings.TrimSpace(in.Query)
	if keyword == "" || len(keyword) > 80 {
		return DataForSEOTaskRef{}, fmt.Errorf("one keyword of 1 to 80 characters is required")
	}
	if strings.TrimSpace(in.Location) == "" || strings.TrimSpace(in.Language) == "" {
		return DataForSEOTaskRef{}, fmt.Errorf("location and language must be explicit for a comparable volume measurement")
	}
	line := strings.ToUpper(strings.TrimSpace(in.Line))
	if line != "O3" && line != "O14" {
		return DataForSEOTaskRef{}, fmt.Errorf("target line must be O3 or O14")
	}
	now := time.Now().UTC()
	if d.now != nil {
		now = d.now().UTC()
	}
	periodStart, periodEnd := providerWindow(now)
	taskInput := map[string]any{"keywords": []string{keyword}}
	taskInput["location_name"] = strings.TrimSpace(in.Location)
	taskInput["language_name"] = strings.TrimSpace(in.Language)
	taskInput["date_from"] = periodStart.Format("2006-01-02")
	taskInput["date_to"] = periodEnd.Format("2006-01-02")
	endpoint := dataForSEOVolumeTaskPost
	if kind == dataForSEOIdeas {
		endpoint = dataForSEOIdeasTaskPost
	} else if kind != dataForSEOVolume {
		return DataForSEOTaskRef{}, fmt.Errorf("unsupported DataForSEO task kind")
	}
	body, err := json.Marshal([]any{taskInput})
	if err != nil {
		return DataForSEOTaskRef{}, err
	}
	post, err := d.do(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return DataForSEOTaskRef{}, err
	}
	var posted dataForSEOResponse
	if err := json.Unmarshal(post, &posted); err != nil {
		return DataForSEOTaskRef{}, fmt.Errorf("decode DataForSEO task submission: %w", err)
	}
	task, err := posted.singleTask()
	if err != nil {
		return DataForSEOTaskRef{}, err
	}
	if task.ID == "" {
		return DataForSEOTaskRef{}, fmt.Errorf("DataForSEO task submission returned no task id")
	}
	if task.StatusCode < 20000 || task.StatusCode >= 30000 {
		return DataForSEOTaskRef{}, fmt.Errorf("DataForSEO task submission failed with code %d", task.StatusCode)
	}
	return DataForSEOTaskRef{ID: task.ID, Kind: kind, TargetLine: line, TargetName: strings.TrimSpace(in.Target), Keyword: keyword, Location: strings.TrimSpace(in.Location), Language: strings.TrimSpace(in.Language), PeriodStart: periodStart, PeriodEnd: periodEnd, SubmittedAt: now, SubmissionCostUSD: task.Cost}, nil
}

func providerWindow(now time.Time) (time.Time, time.Time) {
	now = now.UTC()
	periodEnd := now.AddDate(0, -1, 0)
	periodEnd = time.Date(periodEnd.Year(), periodEnd.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	periodStart := time.Date(periodEnd.Year(), periodEnd.Month()-11, 1, 0, 0, 0, 0, time.UTC)
	return periodStart, periodEnd
}

func providerWindowStart(now time.Time) time.Time {
	start, _ := providerWindow(now)
	return start
}

func providerWindowEnd(now time.Time) time.Time {
	_, end := providerWindow(now)
	return end
}

// FetchVolume retrieves a previously submitted task after its completion is
// known. It performs one GET and no poll/retry. Missing values remain absent;
// returned measurements are not factor scores or cross-candidate forecasts.
func (d *DataForSEO) fetch(ctx context.Context, ref DataForSEOTaskRef) ([]KeywordMetric, error) {
	if d == nil || d.client == nil || d.login == "" || d.password == "" {
		return nil, fmt.Errorf("DataForSEO client is not configured")
	}
	if ref.ID == "" || ref.Keyword == "" || ref.Location == "" || ref.Language == "" || ref.PeriodStart.IsZero() || ref.PeriodEnd.IsZero() {
		return nil, fmt.Errorf("task reference is incomplete")
	}
	endpoint := dataForSEOVolumeTaskPost
	if ref.Kind == dataForSEOIdeas {
		endpoint = dataForSEOIdeasTaskPost
	} else if ref.Kind != dataForSEOVolume {
		return nil, fmt.Errorf("unsupported DataForSEO task kind")
	}
	getPath := endpoint[:strings.LastIndex(endpoint, "/task_post")] + "/task_get/" + url.PathEscape(ref.ID)
	resultBody, err := d.do(ctx, http.MethodGet, getPath, nil)
	if err != nil {
		return nil, err
	}
	var fetched dataForSEOResponse
	if err := json.Unmarshal(resultBody, &fetched); err != nil {
		return nil, fmt.Errorf("decode DataForSEO task result: %w", err)
	}
	resultTask, err := fetched.singleTask()
	if err != nil {
		return nil, err
	}
	if resultTask.StatusCode < 20000 || resultTask.StatusCode >= 30000 || len(resultTask.Result) == 0 {
		return nil, fmt.Errorf("DataForSEO task has no completed result (code %d)", resultTask.StatusCode)
	}
	observed := time.Now().UTC()
	if d.now != nil {
		observed = d.now().UTC()
	}
	cost := resultTask.Cost
	if cost == nil {
		cost = ref.SubmissionCostUSD
	}
	var metrics []KeywordMetric
	sourceURL := "https://docs.dataforseo.com/v3/keywords_data/google_ads/search_volume/task_get/"
	if ref.Kind == dataForSEOIdeas {
		sourceURL = "https://docs.dataforseo.com/v3/keywords_data/google_ads/keywords_for_keywords/task_get/"
	}
	for _, item := range resultTask.Result {
		resultKeyword := strings.TrimSpace(item.Keyword)
		if resultKeyword == "" || (ref.Kind == dataForSEOVolume && !strings.EqualFold(resultKeyword, ref.Keyword)) {
			continue
		}
		metricName := "monthly_search_volume"
		if ref.Kind == dataForSEOIdeas && item.SearchVolume == nil && item.CompetitionIndex == nil {
			metricName = "keyword_idea"
		}
		if ref.Kind == dataForSEOIdeas && item.SearchVolume == nil && item.CompetitionIndex == nil {
			metrics = append(metrics, KeywordMetric{Keyword: resultKeyword, SeedKeyword: ref.Keyword, Name: metricName, Provider: dataForSEOProvider, SourceURL: sourceURL, Location: ref.Location, Language: ref.Language, PeriodStart: &ref.PeriodStart, PeriodEnd: &ref.PeriodEnd, ObservedAt: observed, ProviderTaskID: ref.ID, ProviderCostUSD: cost, CostNote: "Provider returned a related keyword idea but no numeric metric; this is not a volume or demand score."})
			continue
		}
		if item.SearchVolume != nil {
			value := float64(*item.SearchVolume)
			metrics = append(metrics, KeywordMetric{Keyword: resultKeyword, SeedKeyword: ref.Keyword, Name: metricName, Value: &value, Unit: "searches/month", Provider: dataForSEOProvider, SourceURL: sourceURL, Location: ref.Location, Language: ref.Language, PeriodStart: &ref.PeriodStart, PeriodEnd: &ref.PeriodEnd, ObservedAt: observed, ProviderTaskID: ref.ID, ProviderCostUSD: cost, CostNote: "Provider-reported Google Ads monthly search estimate for the prior 12 complete months ending " + ref.PeriodEnd.Format("2006-01-02") + "; local host allocation is unmeasured."})
		}
		if item.CompetitionIndex != nil {
			value := float64(*item.CompetitionIndex)
			metrics = append(metrics, KeywordMetric{Keyword: resultKeyword, SeedKeyword: ref.Keyword, Name: "competition_index", Value: &value, Unit: "index", Provider: dataForSEOProvider, SourceURL: sourceURL, Location: ref.Location, Language: ref.Language, PeriodStart: &ref.PeriodStart, PeriodEnd: &ref.PeriodEnd, ObservedAt: observed, ProviderTaskID: ref.ID, ProviderCostUSD: cost, CostNote: "Advertiser competition index, not organic ranking difficulty; request window " + ref.PeriodStart.Format("2006-01-02") + " to " + ref.PeriodEnd.Format("2006-01-02") + "; local host allocation is unmeasured."})
		}
	}
	if len(metrics) == 0 {
		return nil, nil // No value returned is missing data, never zero demand.
	}
	return metrics, nil
}

func (d *DataForSEO) do(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(d.baseURL, "/")+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.SetBasicAuth(d.login, d.password)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	response, err := d.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("DataForSEO request failed; no automatic retry attempted: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("DataForSEO returned HTTP %d; no automatic retry attempted", response.StatusCode)
	}
	return io.ReadAll(io.LimitReader(response.Body, 8<<20))
}

type dataForSEOResponse struct {
	StatusCode int              `json:"status_code"`
	Tasks      []dataForSEOTask `json:"tasks"`
}

type dataForSEOTask struct {
	ID         string             `json:"id"`
	StatusCode int                `json:"status_code"`
	Cost       *float64           `json:"cost"`
	Result     []dataForSEOResult `json:"result"`
}

type dataForSEOResult struct {
	Keyword          string `json:"keyword"`
	SearchVolume     *int   `json:"search_volume"`
	CompetitionIndex *int   `json:"competition_index"`
}

func (r dataForSEOResponse) singleTask() (dataForSEOTask, error) {
	if r.StatusCode != 20000 {
		return dataForSEOTask{}, fmt.Errorf("DataForSEO returned status code %d", r.StatusCode)
	}
	if len(r.Tasks) != 1 {
		return dataForSEOTask{}, fmt.Errorf("DataForSEO returned %d tasks; expected exactly one", len(r.Tasks))
	}
	return r.Tasks[0], nil
}
