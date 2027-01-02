package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"
	"mime/multipart"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/httpc"
)

type SpeakerProfile struct {
	ID                 string  `json:"id"`
	DisplayName        string  `json:"display_name"`
	CreatedAt          string  `json:"created_at"`
	UpdatedAt          string  `json:"updated_at"`
	ModelName          string  `json:"model_name"`
	EmbeddingDim       int     `json:"embedding_dim"`
	SampleRate         int     `json:"sample_rate"`
	ClipCount          int     `json:"clip_count"`
	TotalVoicedSeconds float64 `json:"total_voiced_seconds"`
	Notes              string  `json:"notes"`
}

type SpeakerProfileList struct {
	Profiles []SpeakerProfile `json:"profiles"`
	Count    int              `json:"count"`
}

// SpeakerProfileClip is one labeled enrollment clip's metadata (the raw
// embedding never crosses the wire).
type SpeakerProfileClip struct {
	ClipID               string  `json:"clip_id"`
	Label                string  `json:"label"`
	VoicedSeconds        float64 `json:"voiced_seconds"`
	AudioSeconds         float64 `json:"audio_seconds"`
	SelfConsistencyScore float64 `json:"self_consistency_score"`
	VadModel             string  `json:"vad_model"`
	CreatedAt            string  `json:"created_at"`
	EmbeddingDim         int     `json:"embedding_dim"`
}

// SpeakerProfileDetail is the GET /v1/profiles/{id} response: profile metadata
// plus its clip list.
type SpeakerProfileDetail struct {
	SpeakerProfile
	Clips []SpeakerProfileClip `json:"clips"`
}

type SpeakerProfileClipList struct {
	ProfileID string               `json:"profile_id"`
	Clips     []SpeakerProfileClip `json:"clips"`
	Count     int                  `json:"count"`
}

// SpeakerClipDeleteResult is the DELETE .../clips/{clip_id} response. When the
// deleted clip was the profile's last, DeletedProfile is true and the profile
// is gone.
type SpeakerClipDeleteResult struct {
	ProfileID          string  `json:"profile_id"`
	ClipID             string  `json:"clip_id"`
	DeletedProfile     bool    `json:"deleted_profile"`
	ClipCount          int     `json:"clip_count"`
	TotalVoicedSeconds float64 `json:"total_voiced_seconds"`
}

type SpeakerResourceInfo struct {
	ExtractionBatchMaxTotalSamples int     `json:"extraction_batch_max_total_samples"`
	StreamExtractionBatch          bool    `json:"stream_extraction_batch"`
	Backend                        string  `json:"backend"`
	Model                          string  `json:"model"`
	Device                         string  `json:"device"`
	SampleRate                     int     `json:"sample_rate"`
	Version                        string  `json:"version"`
	EmbeddingDim                   int     `json:"embedding_dim"`
	ExtractionModel                string  `json:"extraction_model"`
	ExtractionModelRevision        string  `json:"extraction_model_revision"`
	MinVerifyVoicedSeconds         float64 `json:"min_verify_voiced_seconds"`
}

// CanShareSeparation checks the largest possible response, including
// duplicate IDs and a full source for every match. Older workers advertised
// only the two-second window contract. Never split a recording to fit.
func (i SpeakerResourceInfo) CanShareSeparation(samples, profiles int) bool {
	if !i.StreamExtractionBatch || profiles < 2 || profiles > MaxSpeakerBatchProfiles || samples <= 0 {
		return false
	}
	limit := i.ExtractionBatchMaxTotalSamples
	if limit == 0 {
		return samples <= 2*audioformat.CanonicalSampleRate
	}
	// Reserve 64 KiB for the bounded profile IDs, JSON and base64 padding.
	const maxSamples = (maxSpeakerJSONResponseBytes - (64 << 10)) * 3 / 4 / audioformat.CanonicalBytesPerSample
	return samples <= min(limit, maxSamples)/profiles
}

func (i SpeakerResourceInfo) SeparatesVocalStems() bool {
	return i.ExtractionModel == "spleeter-2stems-fp16"
}

type SpeakerResourceReady struct {
	Status         string `json:"status"`
	ModelLoaded    bool   `json:"model_loaded"`
	ProfileStoreOK bool   `json:"profile_store_ok"`
	TempDirOK      bool   `json:"temp_dir_ok"`
}

// SpeakerEnrollmentResponse is the response to appending one enrollment clip.
//
// In v0.4 the resource adds enrollment-time self-consistency diagnostics: the
// new clip's max-cosine against the strongest existing clip in the same
// profile, plus a warning flag when that score is below the resource's
// self-consistency threshold. The clip is stored regardless — the warning is
// informational, exposed so callers can prompt the user to re-record in
// matching conditions.
type SpeakerEnrollmentResponse struct {
	ProfileID                    string  `json:"profile_id"`
	ClipID                       string  `json:"clip_id"`
	Label                        string  `json:"label"`
	VoicedSeconds                float64 `json:"voiced_seconds"`
	AudioSeconds                 float64 `json:"audio_seconds"`
	ClipCount                    int     `json:"clip_count"`
	TotalVoicedSeconds           float64 `json:"total_voiced_seconds"`
	EmbeddingDim                 int     `json:"embedding_dim"`
	SampleRate                   int     `json:"sample_rate"`
	ModelName                    string  `json:"model_name"`
	VadModel                     string  `json:"vad_model"`
	SelfConsistencyScore         float64 `json:"self_consistency_score"`
	SelfConsistencyThreshold     float64 `json:"self_consistency_threshold"`
	SelfConsistencyWarning       bool    `json:"self_consistency_warning"`
	SelfConsistencyBestClipID    string  `json:"self_consistency_best_clip_id"`
	SelfConsistencyBestClipLabel string  `json:"self_consistency_best_clip_label"`
	CreatedAt                    string  `json:"created_at"`
}

// SpeakerVerifyResult is the parsed response from the resource's /v1/verify
// endpoint. v0.4 dropped centroid aggregation: scoring is now max-over-clips
// only, so ScoreAgg reads "max" and best_clip_id / best_clip_score expose the
// concrete winning clip so callers can surface "which enrollment matched".
type SpeakerVerifyResult struct {
	ProfileID     string  `json:"profile_id"`
	Matched       bool    `json:"matched"`
	Score         float64 `json:"score"`
	Threshold     float64 `json:"threshold"`
	Sufficient    bool    `json:"sufficient"`
	VoicedSeconds float64 `json:"voiced_seconds"`
	DurationMs    float64 `json:"duration_ms"`
	Backend       string  `json:"backend"`
	Model         string  `json:"model"`
	AudioSeconds  float64 `json:"audio_seconds"`
	ScoreAgg      string  `json:"score_agg"`
	VadModel      string  `json:"vad_model"`
	NClips        int     `json:"n_clips"`
	BestClipLabel string  `json:"best_clip_label"`
	BestClipID    string  `json:"best_clip_id"`
	BestClipScore float64 `json:"best_clip_score"`
}

// SpeakerExtractionResult holds the response from the /v1/extract endpoint.
type SpeakerExtractionResult struct {
	Audio        []byte
	Score        float64
	Matched      bool
	DurationMs   float64
	AudioSeconds float64
}

// SpeakerClient is the HTTP client for the managed speaker verification resource.
type SpeakerClient struct {
	// Bootstrap supplies the managed worker starter only when automatic
	// recovery is enabled for this exact resource endpoint.
	StartWorker func(context.Context) error
	BaseURL     string
	Doer        httpc.Doer

	batchUnsupportedUntil atomic.Int64
	verificationFailed    atomic.Bool
	separation            struct {
		sync.Mutex
		worker               SpeakerResourceInfo
		lastMiss, retryAfter time.Time
		delay                time.Duration
	}
}

// ObserveStreamSeparation allows one cold miss on every retry. Back off only
// for repeated pairs on the same worker. A timely decision, including a
// nonmatch, is evidence the separator can serve this workload again.
func (c *SpeakerClient) ObserveStreamSeparation(worker SpeakerResourceInfo, overBudget bool) {
	const recent = time.Minute
	s := &c.separation
	s.Lock()
	defer s.Unlock()
	now := time.Now()
	switch {
	case !overBudget:
		if s.worker == worker {
			s.lastMiss, s.retryAfter, s.delay = time.Time{}, time.Time{}, 0
		}
	case s.worker != worker:
		s.worker, s.lastMiss, s.retryAfter, s.delay = worker, now, time.Time{}, 0
	case now.Before(s.retryAfter):
		return
	case now.Sub(s.lastMiss) < recent:
		s.delay = min(2*time.Minute, max(30*time.Second, 2*s.delay))
		s.lastMiss, s.retryAfter = time.Time{}, now.Add(s.delay)
	default:
		if now.Sub(s.retryAfter) >= recent {
			s.delay = 0
		}
		s.lastMiss = now
	}
}

func (c *SpeakerClient) StreamSeparationCoolingDown(worker SpeakerResourceInfo) bool {
	s := &c.separation
	s.Lock()
	defer s.Unlock()
	return s.worker == worker && time.Now().Before(s.retryAfter)
}

// Speaker JSON metadata is small (even a profile with many enrollment clips).
// Bound responses from the separately managed speaker resource so a faulty or
// compromised endpoint cannot make a routine lookup consume unbounded memory.
const maxSpeakerJSONResponseBytes = 4 << 20

// Extraction returns one canonical audio window. 64 MiB is far above any
// supported window while bounding an invalid response from the resource.
const maxSpeakerAudioResponseBytes = 64 << 20

const MaxSpeakerBatchProfiles = 32

var errSpeakerProfileMissing = &speakerHTTPError{status: http.StatusNotFound, body: `{"error":"profile not found"}`}

type speakerHTTPError struct {
	status int
	body   string
}

func (e *speakerHTTPError) Error() string {
	return fmt.Sprintf("unexpected status %d: %s", e.status, e.body)
}

// InsufficientVoicedAudioError is a recoverable enrollment rejection returned
// when a clip contains less detected speech than the resource's enrollment
// floor. Keeping the measured values typed lets API callers map this expected
// input condition separately from an unavailable speaker runtime.
type InsufficientVoicedAudioError struct {
	VoicedSeconds  float64
	MinimumSeconds float64
}

func (e *InsufficientVoicedAudioError) Error() string {
	return "insufficient voiced audio"
}

func enrollmentError(err error) error {
	var responseErr *speakerHTTPError
	if !errors.As(err, &responseErr) || responseErr.status != http.StatusUnprocessableEntity {
		return err
	}
	var body struct {
		Error          string  `json:"error"`
		VoicedSeconds  float64 `json:"voiced_seconds"`
		MinimumSeconds float64 `json:"min_voiced_seconds"`
	}
	if json.Unmarshal([]byte(responseErr.body), &body) != nil || body.Error != "insufficient voiced audio" {
		return err
	}
	return &InsufficientVoicedAudioError{VoicedSeconds: body.VoicedSeconds, MinimumSeconds: body.MinimumSeconds}
}

func readBounded(body io.Reader, maxBytes int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > maxBytes {
		return nil, fmt.Errorf("response exceeds %d-byte limit", maxBytes)
	}
	return b, nil
}

// SpeakerModelMismatchError is returned when durable enrollment data belongs
// to a different embedding model. Callers must surface re-enrollment rather
// than treating the failure as a low verification score.
type SpeakerModelMismatchError struct {
	Message string
}

func (e *SpeakerModelMismatchError) Error() string {
	if e == nil || e.Message == "" {
		return "speaker profile requires re-enrollment"
	}
	return e.Message
}

func (c *SpeakerClient) endpoint(path string) string {
	return strings.TrimRight(c.BaseURL, "/") + path
}

func (c *SpeakerClient) getJSON(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint(path), nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	resp, err := c.Doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body, err := readBounded(resp.Body, maxSpeakerJSONResponseBytes)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func get[T any](ctx context.Context, client *SpeakerClient, path string) (T, error) {
	var out T
	err := client.getJSON(ctx, path, &out)
	return out, err
}

func (c *SpeakerClient) doJSON(req *http.Request, out any) error {
	resp, err := c.Doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var failure struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if json.Unmarshal(body, &failure) == nil && failure.Code == "speaker_model_mismatch" {
			return &SpeakerModelMismatchError{Message: failure.Error}
		}
		return &speakerHTTPError{status: resp.StatusCode, body: strings.TrimSpace(string(body))}
	}
	if out == nil {
		return nil
	}
	body, err := readBounded(resp.Body, maxSpeakerJSONResponseBytes)
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *SpeakerClient) postMultipart(
	ctx context.Context,
	path string,
	fields map[string]string,
	fileField string,
	filename string,
	fileContents []byte,
	out any,
) error {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			return fmt.Errorf("write field %s: %w", key, err)
		}
	}
	part, err := writer.CreateFormFile(fileField, filename)
	if err != nil {
		return fmt.Errorf("create form file: %w", err)
	}
	if _, err := part.Write(fileContents); err != nil {
		return fmt.Errorf("write file body: %w", err)
	}
	if err := writer.Close(); err != nil {
		return fmt.Errorf("close multipart writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(path), &body)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return c.doJSON(req, out)
}

func (c *SpeakerClient) Ready(ctx context.Context) (SpeakerResourceReady, error) {
	return get[SpeakerResourceReady](ctx, c, "/ready")
}

func (c *SpeakerClient) Info(ctx context.Context) (SpeakerResourceInfo, error) {
	return get[SpeakerResourceInfo](ctx, c, "/v1/info")
}

// SpeechInfo is the admission probe for a recording. Status and configuration
// reads use Info or Ready directly. Only the metadata GET may be repeated.
func (c *SpeakerClient) SpeechInfo(ctx context.Context, prepareExtraction bool) (SpeakerResourceInfo, error) {
	if err := ctx.Err(); err != nil {
		return SpeakerResourceInfo{}, err
	}
	path := "/v1/info"
	if prepareExtraction {
		path += "?prepare_extraction=true"
	}
	info, err := get[SpeakerResourceInfo](ctx, c, path)
	if c.StartWorker == nil || !isBackendDown(err) || ctx.Err() != nil {
		return info, err
	}
	if err := c.StartWorker(ctx); err != nil {
		return SpeakerResourceInfo{}, err
	}
	if err := ctx.Err(); err != nil {
		return SpeakerResourceInfo{}, err
	}
	return get[SpeakerResourceInfo](ctx, c, path)
}

func (c *SpeakerClient) ListProfiles(ctx context.Context) (SpeakerProfileList, error) {
	return get[SpeakerProfileList](ctx, c, "/v1/profiles")
}

// Enroll appends one labeled enrollment clip to a profile (creating it if new),
// uploading audio the resource decodes by content sniffing (filename is
// cosmetic) and embeds over its voiced span. Callers normalize to canonical-PCM
// WAV before calling so the enrollment embedding matches the verification
// embedding; filename reflects that.
func (c *SpeakerClient) Enroll(
	ctx context.Context,
	audio []byte,
	profileID, displayName, notes, label, filename string,
) (SpeakerEnrollmentResponse, error) {
	var out SpeakerEnrollmentResponse
	err := c.postMultipart(
		ctx,
		"/v1/profiles",
		map[string]string{
			"profile_id":   profileID,
			"display_name": displayName,
			"notes":        notes,
			"label":        label,
		},
		"audio",
		filename,
		audio,
		&out,
	)
	return out, enrollmentError(err)
}

// GetProfile returns one profile's metadata + clip list.
func (c *SpeakerClient) GetProfile(ctx context.Context, profileID string) (SpeakerProfileDetail, error) {
	return get[SpeakerProfileDetail](ctx, c, "/v1/profiles/"+profileID)
}

// ListClips returns the enrollment clips of a profile.
func (c *SpeakerClient) ListClips(ctx context.Context, profileID string) (SpeakerProfileClipList, error) {
	return get[SpeakerProfileClipList](ctx, c, "/v1/profiles/"+profileID+"/clips")
}

// DeleteClip removes one clip from a profile and recomputes its centroid;
// deleting the last clip deletes the profile (DeletedProfile=true).
func (c *SpeakerClient) DeleteClip(ctx context.Context, profileID, clipID string) (SpeakerClipDeleteResult, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint("/v1/profiles/"+profileID+"/clips/"+clipID), nil)
	if err != nil {
		return SpeakerClipDeleteResult{}, fmt.Errorf("create request: %w", err)
	}
	var out SpeakerClipDeleteResult
	err = c.doJSON(req, &out)
	return out, err
}

// ErrInvalidSpeakerProof means the response cannot establish identity for the
// requested profile. Never let a different profile's score enter session smoothing.
var ErrInvalidSpeakerProof = errors.New("invalid speaker verification evidence")

// An explicit zero score is valid. An explicitly empty enrollment cannot
// match. Older providers can omit the clip count.
type speakerVerifyResponse struct {
	SpeakerVerifyResult
	Score  *float64 `json:"score"`
	NClips *int     `json:"n_clips"`
}

func (wire speakerVerifyResponse) forRequest(profileID string, threshold float64) (SpeakerVerifyResult, error) {
	if wire.Score == nil {
		return SpeakerVerifyResult{}, ErrInvalidSpeakerProof
	}
	r := wire.SpeakerVerifyResult
	r.Score = *wire.Score
	if wire.NClips != nil {
		r.NClips = *wire.NClips
		if r.NClips < 0 || (r.NClips == 0 && r.Matched) {
			return SpeakerVerifyResult{}, ErrInvalidSpeakerProof
		}
	}
	if ValidateSpeakerThreshold(threshold) != nil || r.ProfileID == "" || r.ProfileID != strings.TrimSpace(profileID) || !(r.Score >= -1 && r.Score <= 1) {
		return SpeakerVerifyResult{}, ErrInvalidSpeakerProof
	}
	// The service may veto a match but cannot relax the caller's cutoff.
	r.Matched = r.Matched && r.Sufficient && r.Score >= threshold
	r.Threshold = threshold
	return r, nil
}

// VerificationFailed reports a worker failure until a valid verification
// response arrives. Metadata reads never exercise work admission. Neither
// a profile-specific error nor a canceled request diagnoses the worker.
func (c *SpeakerClient) VerificationFailed() bool {
	return c.verificationFailed.Load()
}

func (c *SpeakerClient) observeVerification(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	var status *speakerHTTPError
	var mismatch *SpeakerModelMismatchError
	if (errors.As(err, &status) && status.status < 500) || errors.As(err, &mismatch) {
		return
	}
	c.verificationFailed.Store(err != nil)
}

func (c *SpeakerClient) Verify(
	ctx context.Context,
	audio []byte,
	profileID string,
	threshold float64,
) (SpeakerVerifyResult, error) {
	var out speakerVerifyResponse
	err := c.postMultipart(
		ctx,
		"/v1/verify",
		map[string]string{
			"profile_id": profileID,
			"threshold":  strconv.FormatFloat(threshold, 'f', -1, 64),
		},
		"audio",
		"segment.webm",
		audio,
		&out,
	)
	if err != nil {
		c.observeVerification(ctx, err)
		return SpeakerVerifyResult{}, err
	}
	result, err := out.forRequest(profileID, threshold)
	c.observeVerification(ctx, err)
	return result, err
}

type speakerVerifyOutcome struct {
	result SpeakerVerifyResult
	err    error
}

func (c *SpeakerClient) verifyBatch(ctx context.Context, audio []byte, profileIDs []string, threshold float64) ([]speakerVerifyOutcome, error) {
	ids, err := json.Marshal(profileIDs)
	if err != nil {
		return nil, fmt.Errorf("encode speaker profile ids: %w", err)
	}
	var out struct {
		Results []*speakerVerifyResponse `json:"results"`
		Errors  map[int]struct {
			Status  int    `json:"status"`
			Message string `json:"error"`
			Code    string `json:"code"`
		} `json:"errors"`
	}
	err = c.postMultipart(ctx, "/v1/verify-batch", map[string]string{
		"profile_ids": string(ids),
		"threshold":   strconv.FormatFloat(threshold, 'f', -1, 64),
	}, "audio", "segment.webm", audio, &out)
	if err != nil {
		return nil, err
	}
	if len(out.Results) != len(profileIDs) {
		return nil, fmt.Errorf("speaker verification returned %d results for %d profiles", len(out.Results), len(profileIDs))
	}
	// One embedding feeds every profile. Validate the whole batch before a
	// first match or an insufficient span can settle the policy decision.
	var first *SpeakerVerifyResult
	outcomes := make([]speakerVerifyOutcome, len(out.Results))
	for i, result := range out.Results {
		if result == nil {
			outcomes[i].err = errSpeakerProfileMissing
			continue
		}
		bound, err := result.forRequest(profileIDs[i], threshold)
		if err != nil {
			return nil, fmt.Errorf("speaker verification result %d: %w", i, err)
		}
		outcomes[i].result = bound
		if first == nil {
			first = &outcomes[i].result
		} else if first.Sufficient != bound.Sufficient || first.VoicedSeconds != bound.VoicedSeconds || first.AudioSeconds != bound.AudioSeconds {
			return nil, fmt.Errorf("speaker verification result %d has conflicting audio evidence: %w", i, ErrInvalidSpeakerProof)
		}
	}
	for i, issue := range out.Errors {
		if i < 0 || i >= len(outcomes) || out.Results[i] != nil || issue.Status < 400 || issue.Status > 599 {
			return nil, fmt.Errorf("speaker verification returned an invalid error at position %d", i)
		}
		if issue.Code == "speaker_model_mismatch" {
			outcomes[i].err = &SpeakerModelMismatchError{Message: issue.Message}
		} else {
			outcomes[i].err = &speakerHTTPError{status: issue.Status, body: issue.Message}
		}
	}
	return outcomes, nil
}

// verifyProfiles yields results in configured order. Older resource versions
// resume unary verification only when they explicitly lack the batch route.
func (c *SpeakerClient) verifyProfiles(ctx context.Context, audio []byte, profileIDs []string, threshold float64) iter.Seq2[SpeakerVerifyResult, error] {
	return func(yield func(SpeakerVerifyResult, error) bool) {
		for group := range slices.Chunk(profileIDs, MaxSpeakerBatchProfiles) {
			if len(group) > 1 && time.Now().Unix() >= c.batchUnsupportedUntil.Load() {
				results, err := c.verifyBatch(ctx, audio, group, threshold)
				if err == nil {
					for _, outcome := range results {
						c.observeVerification(ctx, outcome.err)
						if !yield(outcome.result, outcome.err) {
							return
						}
					}
					continue
				}
				var status *speakerHTTPError
				if !errors.As(err, &status) || (status.status != http.StatusNotFound && status.status != http.StatusMethodNotAllowed) {
					c.observeVerification(ctx, err)
					if !yield(SpeakerVerifyResult{}, err) {
						return
					}
					continue
				}
				c.batchUnsupportedUntil.Store(time.Now().Add(time.Minute).Unix())
			}
			for _, id := range group {
				result, err := c.Verify(ctx, audio, id, threshold)
				if !yield(result, err) {
					return
				}
			}
		}
	}
}

func (c *SpeakerClient) Extract(
	ctx context.Context,
	audio []byte,
	profileID string,
	verify bool,
) (SpeakerExtractionResult, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	if err := writer.WriteField("profile_id", profileID); err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("write profile_id: %w", err)
	}
	verifyStr := "true"
	if !verify {
		verifyStr = "false"
	}
	if err := writer.WriteField("verify", verifyStr); err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("write verify: %w", err)
	}
	part, err := writer.CreateFormFile("audio", "segment.webm")
	if err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("create form file: %w", err)
	}
	if _, err := part.Write(audio); err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("write audio: %w", err)
	}
	if err := writer.Close(); err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("close writer: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint("/v1/extract"), &body)
	if err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := c.Doer.Do(req)
	if err != nil {
		return SpeakerExtractionResult{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var failure struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		if json.Unmarshal(respBody, &failure) == nil && failure.Code == "speaker_model_mismatch" {
			return SpeakerExtractionResult{}, &SpeakerModelMismatchError{Message: failure.Error}
		}
		return SpeakerExtractionResult{}, fmt.Errorf("extract: unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	audioBytes, err := readBounded(resp.Body, maxSpeakerAudioResponseBytes)
	if err != nil {
		return SpeakerExtractionResult{}, fmt.Errorf("read response body: %w", err)
	}

	result := SpeakerExtractionResult{Audio: audioBytes}
	if s := resp.Header.Get("X-Speaker-Score"); s != "" {
		_, _ = fmt.Sscanf(s, "%f", &result.Score)
	}
	if s := resp.Header.Get("X-Speaker-Matched"); s != "" {
		result.Matched = strings.EqualFold(s, "true")
	}
	if s := resp.Header.Get("X-Duration-Ms"); s != "" {
		_, _ = fmt.Sscanf(s, "%f", &result.DurationMs)
	}
	if s := resp.Header.Get("X-Audio-Seconds"); s != "" {
		_, _ = fmt.Sscanf(s, "%f", &result.AudioSeconds)
	}
	return result, nil
}

func (c *SpeakerClient) DeleteProfile(ctx context.Context, profileID string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, c.endpoint("/v1/profiles/"+profileID), nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	resp, err := c.Doer.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// ExtractProfiles shares separation across profiles for one bounded recording.
// A nil entry indicates an unavailable enrollment, distinct from an unmatched one.
func (c *SpeakerClient) ExtractProfiles(ctx context.Context, audio []byte, profiles []string) ([]*SpeakerExtractionResult, error) {
	ids, err := json.Marshal(profiles)
	if err != nil {
		return nil, err
	}
	var response struct {
		Results []*struct {
			ProfileID string `json:"profile_id"`
			Matched   *bool  `json:"matched"`
			Audio     []byte `json:"audio"`
		} `json:"results"`
	}
	if err := c.postMultipart(ctx, "/v1/extract-batch", map[string]string{"profile_ids": string(ids)}, "audio", "window.wav", audio, &response); err != nil {
		return nil, err
	}
	if len(response.Results) != len(profiles) {
		return nil, fmt.Errorf("incomplete extraction batch")
	}
	results := make([]*SpeakerExtractionResult, len(profiles))
	for i, row := range response.Results {
		if row == nil {
			continue
		}
		if row.ProfileID != profiles[i] || row.Matched == nil || *row.Matched != (len(row.Audio) > 0) {
			return nil, fmt.Errorf("invalid extraction result at index %d", i)
		}
		results[i] = &SpeakerExtractionResult{Matched: *row.Matched, Audio: row.Audio}
	}
	return results, nil
}
