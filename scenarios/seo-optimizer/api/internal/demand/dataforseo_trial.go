package demand

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DataForSEOTrialConfig is deliberately opt-in. Credential strings come from
// the scenario's private secret injection at process start and are never
// included in status, errors, or logs.
type DataForSEOTrialConfig struct {
	Enabled             bool
	OperatorSignInReady bool
	TrialCreditUSD      float64
	PaidBalanceUSD      float64
	PaidBalanceKnown    bool
	NoPaymentDetails    bool
	AutoTopUpDisabled   bool
	TaskPriceUSD        float64
	PriceCheckedAt      time.Time
	Login               string
	Password            string
}

// DataForSEOTrialConfigFromEnv reads only named values; it never logs or
// returns the credential strings. Enablement requires an explicit answer ID
// and a fresh re-check of the existing trial conditions.
func DataForSEOTrialConfigFromEnv(getenv func(string) string) DataForSEOTrialConfig {
	if getenv == nil {
		return DataForSEOTrialConfig{}
	}
	price, _ := strconv.ParseFloat(strings.TrimSpace(getenv("DATAFORSEO_TRIAL_TASK_PRICE_USD")), 64)
	credit, _ := strconv.ParseFloat(strings.TrimSpace(getenv("DATAFORSEO_TRIAL_CREDIT_USD")), 64)
	paid, paidErr := strconv.ParseFloat(strings.TrimSpace(getenv("DATAFORSEO_PAID_BALANCE_USD")), 64)
	checked, _ := time.Parse(time.RFC3339, strings.TrimSpace(getenv("DATAFORSEO_TRIAL_PRICE_CHECKED_AT")))
	return DataForSEOTrialConfig{
		Enabled:             strings.EqualFold(getenv("DATAFORSEO_TRIAL_ENABLED"), "true"),
		OperatorSignInReady: strings.TrimSpace(getenv("DATAFORSEO_TRIAL_OPERATOR_ACK")) == "SP2-DATAFORSEO-SIGNIN-20261203:ready",
		TrialCreditUSD:      credit,
		PaidBalanceUSD:      paid,
		PaidBalanceKnown:    paidErr == nil && !math.IsNaN(paid) && !math.IsInf(paid, 0),
		NoPaymentDetails:    strings.EqualFold(getenv("DATAFORSEO_NO_PAYMENT_DETAILS"), "true"),
		AutoTopUpDisabled:   strings.EqualFold(getenv("DATAFORSEO_AUTO_TOP_UP_DISABLED"), "true"),
		TaskPriceUSD:        price,
		PriceCheckedAt:      checked,
		Login:               getenv("DATAFORSEO_LOGIN"),
		Password:            getenv("DATAFORSEO_PASSWORD"),
	}
}

type DataForSEOTrialStatus struct {
	Available        bool    `json:"available"`
	Reason           string  `json:"reason"`
	Provider         string  `json:"provider"`
	TaskLimit        int     `json:"task_limit"`
	SpendLimitUSD    float64 `json:"spend_limit_usd"`
	PerTaskLimitUSD  float64 `json:"per_task_limit_usd"`
	CredentialsReady bool    `json:"credentials_ready"`
}

func (c DataForSEOTrialConfig) Status(now time.Time) DataForSEOTrialStatus {
	status := DataForSEOTrialStatus{Provider: dataForSEOProvider, TaskLimit: dataForSEOMaxTasks, SpendLimitUSD: dataForSEOMaxSpendUSD, PerTaskLimitUSD: dataForSEOTaskCostUSD,
		CredentialsReady: strings.TrimSpace(c.Login) != "" && strings.TrimSpace(c.Password) != ""}
	switch {
	case !c.Enabled:
		status.Reason = "DataForSEO trial is disabled by default; no provider request was sent."
	case !c.OperatorSignInReady:
		status.Reason = "Operator sign-in decision is not recorded as ready; no provider request was sent."
	case !status.CredentialsReady:
		status.Reason = "Private provider credentials are not configured; no provider request was sent."
	case math.IsNaN(c.TrialCreditUSD) || math.IsInf(c.TrialCreditUSD, 0) || c.TrialCreditUSD < 1.0:
		status.Reason = "The full USD 1.00 trial credit is not confirmed; no provider request was sent."
	case !c.PaidBalanceKnown:
		status.Reason = "Paid balance is not verified as zero; this trial path refuses to run."
	case c.PaidBalanceUSD != 0:
		status.Reason = "A paid balance is present; this trial path refuses to run."
	case !c.NoPaymentDetails:
		status.Reason = "No-payment-details condition is not confirmed; this trial path refuses to run."
	case !c.AutoTopUpDisabled:
		status.Reason = "Automatic top-up is not confirmed disabled; this trial path refuses to run."
	case c.TaskPriceUSD != dataForSEOTaskCostUSD:
		status.Reason = "Current Standard task price is not the approved USD 0.06; no provider request was sent."
	case c.PriceCheckedAt.IsZero() || c.PriceCheckedAt.After(now) || now.Sub(c.PriceCheckedAt) > time.Hour:
		status.Reason = "Official task pricing was not rechecked within the last hour; no provider request was sent."
	default:
		status.Available = true
		status.Reason = "Operator sign-in and trial conditions are recorded; each Standard task is limited to USD 0.06, three tasks / USD 0.18 total, with no payment details or auto-top-up."
	}
	return status
}

type DataForSEOBudget struct {
	TaskCount   int
	SpentUSD    float64
	VolumeTasks int
	IdeasTasks  int
	Halted      bool
}

// ValidateNextDataForSEOTask is shared by the SQL reservation transaction and
// unit tests. It intentionally counts unknown/faulted reservations as spent
// capacity because a failed HTTP response does not prove the provider did not
// accept or charge a task.
func ValidateNextDataForSEOTask(b DataForSEOBudget, kind string) error {
	if kind != dataForSEOVolume && kind != dataForSEOIdeas {
		return fmt.Errorf("unsupported DataForSEO task kind")
	}
	if b.Halted {
		return fmt.Errorf("DataForSEO trial is halted after an unknown or unexpected task outcome")
	}
	if b.TaskCount >= dataForSEOMaxTasks || b.SpentUSD+dataForSEOTaskCostUSD > dataForSEOMaxSpendUSD+1e-9 {
		return fmt.Errorf("DataForSEO trial hard cap reached: maximum %d Standard tasks / USD %.2f total", dataForSEOMaxTasks, dataForSEOMaxSpendUSD)
	}
	if (kind == dataForSEOVolume && b.VolumeTasks >= 2) || (kind == dataForSEOIdeas && b.IdeasTasks >= 1) {
		return fmt.Errorf("DataForSEO trial task-type allowance reached")
	}
	return nil
}

type dataForSEOTaskStore interface {
	ReserveDataForSEOTask(context.Context, Request, string, time.Time) (string, error)
	CompleteDataForSEOTaskSubmission(context.Context, string, DataForSEOTaskRef) error
	MarkDataForSEOTaskUnknown(context.Context, string, string, *DataForSEOTaskRef) error
	PendingProviderTasks(context.Context, string, int) ([]DataForSEOTaskRef, error)
	RecordProviderTaskResults(context.Context, string, []KeywordMetric, time.Time) error
}

type dataForSEOAPI interface {
	submitVolume(context.Context, Request) (DataForSEOTaskRef, error)
	submitIdeas(context.Context, Request) (DataForSEOTaskRef, error)
	fetch(context.Context, DataForSEOTaskRef) ([]KeywordMetric, error)
}

// DataForSEOTrialGateway is the only production path to this provider. It
// reserves budget before POST, persists task IDs before retrieval and never
// performs automatic retries.
type DataForSEOTrialGateway struct {
	config DataForSEOTrialConfig
	store  dataForSEOTaskStore
	api    dataForSEOAPI
	now    func() time.Time
}

func NewDataForSEOTrialGateway(config DataForSEOTrialConfig, store dataForSEOTaskStore, client *http.Client) *DataForSEOTrialGateway {
	g := &DataForSEOTrialGateway{config: config, store: store, now: time.Now}
	if config.Status(time.Now().UTC()).Available {
		g.api, _ = NewDataForSEO(config.Login, config.Password, client)
	}
	return g
}

func (g *DataForSEOTrialGateway) Status() DataForSEOTrialStatus {
	if g == nil {
		return DataForSEOTrialStatus{Provider: dataForSEOProvider, Reason: "DataForSEO provider is unavailable; no request was sent."}
	}
	status := g.config.Status(g.now().UTC())
	if status.Available && (g.store == nil || g.api == nil) {
		status.Available = false
		status.Reason = "DataForSEO trial store or client is unavailable; no provider request was sent."
	}
	return status
}

func (g *DataForSEOTrialGateway) Submit(ctx context.Context, in Request, kind string) (DataForSEOTaskRef, error) {
	if status := g.Status(); !status.Available {
		return DataForSEOTaskRef{}, fmt.Errorf("%s", status.Reason)
	}
	now := g.now().UTC()
	reservationID, err := g.store.ReserveDataForSEOTask(ctx, in, kind, now)
	if err != nil {
		return DataForSEOTaskRef{}, err
	}
	var ref DataForSEOTaskRef
	switch kind {
	case dataForSEOVolume:
		ref, err = g.api.submitVolume(ctx, in)
	case dataForSEOIdeas:
		ref, err = g.api.submitIdeas(ctx, in)
	default:
		return DataForSEOTaskRef{}, fmt.Errorf("unsupported DataForSEO task kind")
	}
	if err != nil {
		_ = g.store.MarkDataForSEOTaskUnknown(ctx, reservationID, "Provider response details were withheld; no retry was attempted.", nil)
		return DataForSEOTaskRef{}, fmt.Errorf("DataForSEO task submission failed or had an unknown outcome; reservation remains charged against the cap and will not be retried")
	}
	if ref.SubmissionCostUSD != nil && *ref.SubmissionCostUSD > dataForSEOTaskCostUSD+1e-9 {
		_ = g.store.MarkDataForSEOTaskUnknown(ctx, reservationID, "Provider-reported cost exceeded the approved per-task limit; stop further tasks.", &ref)
		return DataForSEOTaskRef{}, fmt.Errorf("provider-reported task cost exceeded the approved USD 0.06 limit; stop all further tasks")
	}
	if err := g.store.CompleteDataForSEOTaskSubmission(ctx, reservationID, ref); err != nil {
		_ = g.store.MarkDataForSEOTaskUnknown(ctx, reservationID, "Provider accepted the task but durable task-ID persistence failed; do not submit again.", &ref)
		return DataForSEOTaskRef{}, fmt.Errorf("provider task accepted but its ID could not be durably saved; do not submit again")
	}
	return ref, nil
}

func (g *DataForSEOTrialGateway) Fetch(ctx context.Context, line, taskID string) ([]KeywordMetric, error) {
	if status := g.Status(); !status.Available {
		return nil, fmt.Errorf("%s", status.Reason)
	}
	pending, err := g.store.PendingProviderTasks(ctx, line, 100)
	if err != nil {
		return nil, err
	}
	var ref *DataForSEOTaskRef
	for i := range pending {
		if pending[i].ID == taskID {
			ref = &pending[i]
			break
		}
	}
	if ref == nil {
		return nil, fmt.Errorf("task is not pending for the selected target line")
	}
	metrics, err := g.api.fetch(ctx, *ref)
	if err != nil {
		return nil, fmt.Errorf("task result is not available or could not be read; no task resubmission occurred")
	}
	if err := g.store.RecordProviderTaskResults(ctx, taskID, metrics, g.now().UTC()); err != nil {
		return nil, fmt.Errorf("provider result could not be archived; no task resubmission occurred")
	}
	return metrics, nil
}
