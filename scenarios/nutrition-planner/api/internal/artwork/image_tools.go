package artwork

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	ai "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai/ai_v1connect"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	jobs "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs/jobs_v1connect"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	models "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/shared"
)

const operation = "text_to_image"

type ImageTools struct {
	resolve func(context.Context) (string, error)
	http    *http.Client
}

func NewImageTools() *ImageTools {
	return &ImageTools{
		resolve: func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "image-tools")
		},
		http: &http.Client{
			Timeout:       25 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (t *ImageTools) ReadyModel(ctx context.Context) (Model, error) {
	if database.IsTestMode(ctx) {
		return Model{}, ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	base, err := t.resolve(ctx)
	if err != nil || !validBase(base) {
		return Model{}, ErrRemote
	}
	base = strings.TrimRight(base, "/")
	res, err := models.NewModelsServiceClient(t.http, base).ListOperationModels(ctx,
		connect.NewRequest(&modelsv1.ListOperationModelsRequest{Operation: operation}))
	if err != nil {
		return Model{}, ErrRemote
	}
	for _, candidate := range res.Msg.GetCandidates() {
		model, fit := candidate.GetModel(), candidate.GetFit()
		if candidate.GetReadyState() == "ready" && model.GetId() != "" &&
			fit.GetRunnable() && (fit.GetFitClass() == "gpu" || fit.GetFitClass() == "cpu") {
			return Model{ID: model.GetId(), URL: base}, nil
		}
	}
	return Model{}, ErrUnavailable
}

func validBase(base string) bool {
	u, err := url.Parse(base)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" &&
		u.User == nil && u.RawQuery == "" && u.Fragment == ""
}

func (t *ImageTools) Submit(ctx context.Context, j Job) (RemoteJob, error) {
	if database.IsTestMode(ctx) || !validBase(j.providerURL) {
		return RemoteJob{}, ErrRemote
	}
	noAcquire := false
	client := ai.NewAIServiceClient(t.http, j.providerURL)
	req := connect.NewRequest(&aiv1.SubmitStoredAIRequest{
		Operation: operation, OperationId: j.ID,
		Params: &sharedv1.AIParams{Prompt: j.Prompt, ModelOverride: j.ModelID, Variations: 1,
			FallbackPolicy: "local_only", AllowByok: false, AutoAcquire: &noAcquire},
	})
	req.Header().Set("X-Image-Tools-App", "nutrition-planner")
	res, err := client.SubmitStoredAI(ctx, req)
	if err != nil || res.Msg.GetJobId() == "" || res.Msg.GetModelId() != j.ModelID || !localTier(res.Msg.GetTier()) {
		return RemoteJob{}, ErrRemote
	}
	return RemoteJob{ID: res.Msg.GetJobId(), Tier: res.Msg.GetTier(), State: Running}, nil
}

func (t *ImageTools) Inspect(ctx context.Context, j Job) (RemoteJob, error) {
	if database.IsTestMode(ctx) || !validBase(j.providerURL) {
		return RemoteJob{}, ErrRemote
	}
	res, err := jobs.NewJobsServiceClient(t.http, j.providerURL).GetJob(ctx, connect.NewRequest(&jobsv1.GetJobRequest{Id: j.ProviderJobID}))
	if err != nil {
		return RemoteJob{}, ErrRemote
	}
	return decodeRemoteJob(res.Msg.GetJob(), j)
}

func (t *ImageTools) Cancel(ctx context.Context, j Job) (RemoteJob, error) {
	if database.IsTestMode(ctx) || !validBase(j.providerURL) {
		return RemoteJob{}, ErrRemote
	}
	res, err := jobs.NewJobsServiceClient(t.http, j.providerURL).CancelJob(ctx, connect.NewRequest(&jobsv1.CancelJobRequest{Id: j.ProviderJobID}))
	if err != nil {
		return RemoteJob{}, ErrRemote
	}
	return decodeRemoteJob(res.Msg.GetJob(), j)
}

func decodeRemoteJob(remote *jobsv1.Job, j Job) (RemoteJob, error) {
	if remote.GetId() == "" || remote.GetId() != j.ProviderJobID || remote.GetOperation() != operation {
		return RemoteJob{}, ErrRemote
	}
	tier := remote.GetResultMeta()["tier"]
	if tier == "" {
		tier = remote.GetRequest().GetTier()
	}
	if tier == "" {
		tier = j.Tier
	}
	if !localTier(tier) {
		return RemoteJob{}, ErrRemote
	}
	if raw, present := remote.GetResultMeta()["cost_usd"]; present {
		cost, err := strconv.ParseFloat(raw, 64)
		if err != nil || cost != 0 {
			return RemoteJob{}, ErrRemote
		}
	}
	out := RemoteJob{ID: remote.GetId(), Tier: tier}
	switch remote.GetState() {
	case jobsv1.JobState_JOB_STATE_QUEUED, jobsv1.JobState_JOB_STATE_RUNNING, jobsv1.JobState_JOB_STATE_ADMITTING:
		out.State = Running
	case jobsv1.JobState_JOB_STATE_CANCELING:
		out.State = CancelPending
	case jobsv1.JobState_JOB_STATE_CANCELED:
		out.State = Canceled
	case jobsv1.JobState_JOB_STATE_FAILED:
		out.State = Failed
	case jobsv1.JobState_JOB_STATE_SUCCEEDED:
		out.State = AwaitingReview
		out.Result = remote.GetResultRef()
	default:
		return RemoteJob{}, ErrRemote
	}
	return out, nil
}

func localTier(tier string) bool { return tier == "local-gpu" || tier == "local-cpu" }

var outputRef = regexp.MustCompile(`^out/[a-zA-Z0-9-]+\.(png|jpg|jpeg)$`)

func (t *ImageTools) Download(ctx context.Context, j Job, result string) (Image, error) {
	if database.IsTestMode(ctx) || !validBase(j.providerURL) {
		return Image{}, ErrRemote
	}
	if !outputRef.MatchString(result) {
		return Image{}, ErrBadOutput
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.providerURL+"/api/v1/blobs/"+result, nil)
	if err != nil {
		return Image{}, ErrRemote
	}
	res, err := t.http.Do(req)
	if err != nil {
		return Image{}, ErrRemote
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return Image{}, ErrRemote
	}
	const limit = 10 << 20
	data, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return Image{}, ErrRemote
	}
	if len(data) > limit {
		return Image{}, ErrBadOutput
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || validateImageDimensions(config.Width, config.Height) != nil {
		return Image{}, ErrBadOutput
	}
	if _, _, err := image.Decode(bytes.NewReader(data)); err != nil {
		return Image{}, ErrBadOutput
	}
	sum := sha256.Sum256(data)
	return Image{
		Bytes: data, ContentType: fmt.Sprintf("image/%s", format), Hash: hex.EncodeToString(sum[:]),
		Width: config.Width, Height: config.Height,
	}, nil
}
