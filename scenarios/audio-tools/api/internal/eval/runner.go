//go:build audio_lab

package eval

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/audioformat"
	"audio-tools/internal/protoint"
	trustfloor "audio-tools/internal/qualification"
	"audio-tools/internal/stt"
	"audio-tools/internal/stt/diarization"
	"audio-tools/internal/stt/egress"
	"audio-tools/internal/stt/ingress"
	sttpipeline "audio-tools/internal/stt/pipeline"
	"audio-tools/internal/stt/segmenter"
	"audio-tools/internal/stt/strategy"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

// RunnerDeps contains the explicit ports needed to turn an experiment recipe
// into replay sessions. Transport packages provide adapters for corpus loading
// and optional speaker stages; the runner never depends on a handler package.
type RunnerDeps struct {
	LoadClips            func(context.Context, []string) ([]Clip, error)
	NewProvider          func() sttchain.Provider
	NewProviderForEngine func(string) sttchain.Provider
	Defaults             stt.StreamConfig
	Diarization          diarization.Client
	// SpeechActivityURL is the optional local neural VAD endpoint injected at
	// composition. Empty preserves the energy-only fallback for every replay.
	SpeechActivityURL    string
	NewSpeakerIsolation  func() egress.SpeakerIsolation
	NewSpeakerExtraction func() ingress.TargetExtractor
	// Snapshot factories are used by experiment-condition runners. They keep
	// resource adapters at composition while allowing each condition to bind a
	// fresh, isolated speaker stage.
	NewSpeakerIsolationForConfig  func(sttpipeline.SpeakerConfig, *sttpipeline.SpeakerClient) egress.SpeakerIsolation
	NewSpeakerExtractionForConfig func(sttpipeline.SpeakerConfig, *sttpipeline.SpeakerClient) ingress.TargetExtractor
	// Speaker fields are experiment metadata owned by the composition layer;
	// factories above turn a selected snapshot into pipeline stages.
	SpeakerConfig              *sttpipeline.SpeakerConfig
	SpeakerExtractionEnabled   bool
	SpeakerVerificationEnabled bool
	SpeakerResource            *sttpipeline.SpeakerClient
}

type reportRunner struct{ deps RunnerDeps }

var (
	errEvalNotConfigured  = errors.New("eval service not configured (no corpus/database)")
	errEvalNoProvider     = errors.New("eval requires a transcription provider (Whisper) — none configured")
	errEvalEmptyCorpus    = errors.New("corpus is empty — record clips before running an eval")
	errEvalInvalidRequest = errors.New("invalid eval request")
)

func RunReportWithOptions(ctx context.Context, deps RunnerDeps, clipIDs []string, strategies []*evalv1.EvalStrategy, realtimeRepeats, chunkMs int32, opts EvalOptions) (EvalReport, error) {
	if deps.LoadClips == nil {
		return EvalReport{}, errEvalNotConfigured
	}
	if deps.NewProvider == nil {
		return EvalReport{}, errEvalNoProvider
	}
	clips, err := deps.LoadClips(ctx, clipIDs)
	if err != nil {
		return EvalReport{}, err
	}
	if len(clips) == 0 {
		return EvalReport{}, errEvalEmptyCorpus
	}
	return RunReportForClipsWithOptions(ctx, deps, clips, strategies, realtimeRepeats, chunkMs, opts)
}

func RunReportForClipsWithOptions(ctx context.Context, deps RunnerDeps, clips []Clip, strategies []*evalv1.EvalStrategy, realtimeRepeats, chunkMs int32, opts EvalOptions) (EvalReport, error) {
	deps.Defaults.DenoiseEnabled = opts.DenoiseEnabled
	h := reportRunner{deps: deps}
	if h.deps.NewProvider == nil {
		return EvalReport{}, errEvalNoProvider
	}
	if len(clips) == 0 {
		return EvalReport{}, errEvalEmptyCorpus
	}
	specs, err := h.buildSpecs(strategies, opts.VADProbabilityThresholds)
	if err != nil {
		return EvalReport{}, fmt.Errorf("%w: %v", errEvalInvalidRequest, err)
	}
	clips = h.prepareDiarization(ctx, clips)
	opts.ChunkMs, opts.QualityPass, opts.RealtimeRepeats = int(chunkMs), true, int(realtimeRepeats)
	return RunReport(ctx, clips, specs, opts), nil
}

func RunReportForCells(ctx context.Context, deps RunnerDeps, clips []Clip, cells []*experimentv1.EvaluationCell, chunkMs int32, opts EvalOptions) (EvalReport, error) {
	deps.Defaults.DenoiseEnabled = opts.DenoiseEnabled
	h := reportRunner{deps: deps}
	if len(clips) == 0 {
		return EvalReport{}, errEvalEmptyCorpus
	}
	if len(cells) == 0 {
		return EvalReport{}, fmt.Errorf("%w: no evaluation cells", errEvalInvalidRequest)
	}
	cellSpecs := make([][]StrategySpec, len(cells))
	for i, cell := range cells {
		if err := validateExecutableCell(cell); err != nil {
			return EvalReport{}, fmt.Errorf("%w: cells[%d]: %v", errEvalInvalidRequest, i, err)
		}
		if opts.DenoiseEnabled && (cell.GetStrategy() == "batch" || cell.GetStrategy() == "buffered_fallback" || cell.GetStrategy() == "passthrough") {
			return EvalReport{}, fmt.Errorf("%w: cells[%d] strategy %q does not run the FFT ingress denoiser; choose vad_segment or overlap_agree", errEvalInvalidRequest, i, cell.GetStrategy())
		}
		specs, err := h.buildCellSpecs([]*experimentv1.EvaluationCell{cell}, opts.VADProbabilityThresholds)
		if err != nil {
			return EvalReport{}, fmt.Errorf("%w: %v", errEvalInvalidRequest, err)
		}
		cellSpecs[i] = specs
	}
	clips = h.prepareDiarization(ctx, clips)
	reports := make([]EvalReport, 0, len(cells))
	for i, cell := range cells {
		specs := cellSpecs[i]
		cellOpts := opts
		cellOpts.ChunkMs, cellOpts.QualityPass, cellOpts.RealtimeRepeats = int(chunkMs), true, 0
		switch cell.GetReplayLane() {
		case experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC:
			start := len(reports)
			completed := 0
			for repeat := int32(0); repeat < cell.GetRepeatCount(); repeat++ {
				repeatSpecs := specs
				if cell.GetRepeatCount() > 1 {
					repeatSpecs = append([]StrategySpec(nil), specs...)
					repeatSpecs[0].Label = fmt.Sprintf("%s [repeat %d/%d]", specs[0].Label, repeat+1, cell.GetRepeatCount())
					repeatSpecs[0].CellID = fmt.Sprintf("%s/repeat-%d", specs[0].CellID, repeat+1)
				}
				repeatReport := RunReport(ctx, clips, repeatSpecs, cellOpts)
				if repeatReport.PerStrategy[0].IncompleteReason() == "" {
					completed++
				}
				reports = append(reports, repeatReport)
			}
			if len(reports)-start > 1 && completed < len(reports)-start {
				reason := fmt.Sprintf("Completed %d/%d deterministic repeats for this provider cell. %s", completed, len(reports)-start, trustfloor.ReplayIncompleteMessage)
				for _, repeatReport := range reports[start:] {
					repeatReport.PerStrategy[0].incompleteCellReason = reason
				}
			}
		case experimentv1.ReplayLane_REPLAY_LANE_REALTIME:
			// A realtime provider cell must retain both measurements: the
			// deterministic pass supplies recognition quality, while the paced
			// repeats supply wall-clock latency. Disabling QualityPass here made
			// a successful D1 run incapable of producing the required corpus
			// acceptance receipt.
			cellOpts.QualityPass, cellOpts.RealtimeRepeats = true, int(cell.GetRepeatCount())
			// Native local engines commonly own one decoder/model session. The
			// generic harness default of eight concurrent replays can leave a
			// provider-side FIFO wedged while the experiment waits for all
			// workers. Provider cells therefore serialize paced sessions; the
			// owner still records one independent latency attempt per clip.
			cellOpts.RealtimeConcurrency = 1
			reports = append(reports, RunReport(ctx, clips, specs, cellOpts))
		default:
			return EvalReport{}, fmt.Errorf("%w: cells[%d] has unsupported replay lane", errEvalInvalidRequest, i)
		}
	}
	report := CombineReports(reports...)
	report.PromotionVerdicts = PromotionVerdicts(report)
	return report, nil
}

// ValidateProviderCells checks that every explicit cell resolves to a provider
// and uses a strategy that provider supports. Admission and dry-run callers use
// this before persisting work; RunReportForCells repeats the check at execution
// time so persisted recipes remain safe if provider configuration changes.
func ValidateProviderCells(deps RunnerDeps, cells []*experimentv1.EvaluationCell) error {
	if len(cells) == 0 {
		return nil
	}
	_, err := (reportRunner{deps: deps}).buildCellSpecs(cells, nil)
	if err != nil {
		return fmt.Errorf("validate provider cells: %w", err)
	}
	return nil
}

func (h reportRunner) prepareDiarization(ctx context.Context, clips []Clip) []Clip {
	for i := range clips {
		clip := &clips[i]
		if !hasSpeakerReference(clip.TimedReference) || clip.AttributionReviewSkipReason != "" || !clip.AttributionReviewValid {
			continue
		}
		if h.deps.Diarization == nil {
			clip.DiarizationSkipReason = "speaker_diarization_not_configured"
			continue
		}
		if clip.SampleRate != audioformat.CanonicalSampleRate || len(clip.PCM)%audioformat.CanonicalBytesPerSample != 0 || !isCanonicalPCMFormat(clip.Format) {
			clip.DiarizationSkipReason = "speaker_diarization_requires_canonical_pcm"
			continue
		}
		wav := audioformat.WAVFromCanonicalPCM(clip.PCM)
		turns, err := h.deps.Diarization.Diarize(ctx, bytes.NewReader(wav), "reference.wav")
		if err != nil {
			clip.DiarizationSkipReason = "speaker_diarization_unavailable"
			continue
		}
		clip.DiarizationAttempted = true
		clip.DiarizationTurns = make([]DiarizationTurn, 0, len(turns))
		for _, turn := range turns {
			if turn.Speaker < 1 || turn.Speaker > maxDiarizationHypothesisSpeakers {
				continue
			}
			clip.DiarizationTurns = append(clip.DiarizationTurns, DiarizationTurn{
				SpeakerID: fmt.Sprintf("speaker_%d", turn.Speaker), Start: turn.Start, End: turn.End,
			})
		}
	}
	return clips
}

func isCanonicalPCMFormat(format string) bool {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "pcm_s16le", "s16le", "pcm":
		return true
	default:
		return false
	}
}

func RunReportCellsWithOptions(ctx context.Context, deps RunnerDeps, clipIDs []string, cells []*experimentv1.EvaluationCell, chunkMs int32, opts EvalOptions) (EvalReport, error) {
	if deps.LoadClips == nil {
		return EvalReport{}, errEvalNotConfigured
	}
	clips, err := deps.LoadClips(ctx, clipIDs)
	if err != nil {
		return EvalReport{}, err
	}
	return RunReportForCells(ctx, deps, clips, cells, chunkMs, opts)
}

// PromotionVerdicts derives qualification evidence from evaluated strategy rows.
func PromotionVerdicts(report EvalReport) []PromotionVerdict {
	measurements := make([]trustfloor.ReplayMeasurement, 0, len(report.PerStrategy))
	for _, row := range report.PerStrategy {
		reason := row.IncompleteReason()
		if row.EngineID == "" || row.Strategy == "" || (!report.QualityMeasured && reason == "") {
			continue
		}
		measurement := trustfloor.ReplayMeasurement{
			EngineID: row.EngineID, ModelID: row.ModelID, Strategy: string(row.Strategy), PolicyProfile: row.PolicyProfile,
			WER: row.WER, ReplayLane: row.ReplayLane, SafetyObserved: true, SafetyPassed: row.Safety.Passed, IncompleteReason: reason,
		}
		for _, clip := range row.PerClip {
			measurement.ClipDurationsMS = append(measurement.ClipDurationsMS, clip.AudioDurationMs)
		}
		measurements = append(measurements, measurement)
	}
	assessed := trustfloor.EvaluateReplayMeasurements(measurements, trustfloor.DefaultThresholds)
	verdicts := make([]PromotionVerdict, 0, len(assessed))
	for _, verdict := range assessed {
		verdicts = append(verdicts, PromotionVerdict{EngineID: verdict.EngineID, ModelID: verdict.ModelID, Strategy: verdict.Strategy, PolicyProfile: verdict.PolicyProfile, Stable: verdict.Verdict.Stable, Reasons: verdict.Verdict.Reasons})
	}
	return verdicts
}

func validateExecutableCell(cell *experimentv1.EvaluationCell) error {
	if cell == nil {
		return errors.New("cell is required")
	}
	if strings.TrimSpace(cell.GetFaultProfile()) != "" {
		return fmt.Errorf("fault profile %q requires the dedicated fault harness", cell.GetFaultProfile())
	}
	if strings.TrimSpace(cell.GetPolicyProfile()) != "" {
		return fmt.Errorf("policy profile %q requires the policy evaluation harness", cell.GetPolicyProfile())
	}
	switch cell.GetReplayLane() {
	case experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC, experimentv1.ReplayLane_REPLAY_LANE_REALTIME:
		return nil
	case experimentv1.ReplayLane_REPLAY_LANE_PRODUCT_PATH:
		return errors.New("product-path evidence must run through the browser qualification harness")
	default:
		return errors.New("replay lane is required")
	}
}

var defaultStrategyKinds = []string{"batch", "vad_segment", "overlap_agree"}

func (h reportRunner) buildSpecs(requested []*evalv1.EvalStrategy, thresholds []float64) ([]StrategySpec, error) {
	type cfg struct {
		kind, label                string
		stall, win, runs, max, vad int
	}
	wanted := make([]cfg, 0, len(requested))
	if len(requested) == 0 {
		for _, kind := range defaultStrategyKinds {
			wanted = append(wanted, cfg{kind: kind})
		}
	} else {
		for _, strategy := range requested {
			wanted = append(wanted, cfg{kind: strategy.GetKind(), label: strategy.GetLabel(), stall: int(strategy.GetOverlapMaxStallRejects()), win: int(strategy.GetOverlapWindowMs()), runs: int(strategy.GetOverlapCommitRuns()), max: int(strategy.GetOverlapMaxWindowMs()), vad: int(strategy.GetVadSilenceMs())})
		}
	}
	specs := make([]StrategySpec, 0, len(wanted))
	// Legacy strategy requests predate explicit provider cells, but their
	// reports still need a truthful provider identity before they can be used
	// by any provider-neutral evidence producer.
	const legacyEngineID = "whisper-local"
	legacyModelID := h.legacyModelID(legacyEngineID)
	for _, wanted := range wanted {
		label := wanted.label
		if label == "" {
			label = wanted.kind
		}
		variants := thresholdVariants(wanted.kind, thresholds)
		for _, variant := range variants {
			variantLabel := label
			adjust := StreamConfigAdjust{VADSilenceMs: wanted.vad, OverlapMaxStallRejects: wanted.stall, OverlapWindowMs: wanted.win, OverlapCommitRuns: wanted.runs, OverlapMaxWindowMs: wanted.max}
			if variant.set {
				variantLabel = thresholdLabel(label, variant.value)
				adjust.VADProbabilityThreshold, adjust.VADProbabilityThresholdSet = variant.value, true
			} else if variant.isDefault {
				variantLabel = fmt.Sprintf("%s [neural VAD threshold default (%s)]", label, strconv.FormatFloat(variant.value, 'g', -1, 64))
			}
			switch wanted.kind {
			case "batch", "buffered", "buffered_fallback":
				if h.deps.Defaults.DenoiseEnabled {
					return nil, fmt.Errorf("strategy %q does not run the FFT ingress denoiser; choose vad_segment or overlap_agree", wanted.kind)
				}
				specs = append(specs, h.spec(sttchain.StrategyBuffered, variantLabel, stt.PreferenceAuto, true, legacyEngineID, adjust))
			case "vad_segment", "vad":
				specs = append(specs, h.spec(sttchain.StrategyVADSegment, variantLabel, stt.PreferenceVAD, false, legacyEngineID, adjust))
			case "overlap_agree", "overlap":
				specs = append(specs, h.spec(sttchain.StrategyOverlapAgree, variantLabel, stt.PreferenceOverlap, false, legacyEngineID, adjust))
			default:
				return nil, fmt.Errorf("unknown strategy kind %q (want batch|vad_segment|overlap_agree)", wanted.kind)
			}
		}
	}
	for i := range specs {
		specs[i].ModelID = legacyModelID
	}
	return specs, nil
}

func (h reportRunner) legacyModelID(engineID string) string {
	var provider sttchain.Provider
	if h.deps.NewProviderForEngine != nil {
		provider = h.deps.NewProviderForEngine(engineID)
	}
	if provider == nil && h.deps.NewProvider != nil {
		provider = h.deps.NewProvider()
	}
	if provider == nil || strings.TrimSpace(provider.Model()) == "" {
		return "whisper-unknown"
	}
	return provider.Model()
}

type StreamConfigAdjust struct {
	VADSilenceMs, OverlapMaxStallRejects, OverlapWindowMs, OverlapCommitRuns, OverlapMaxWindowMs int
	VADProbabilityThreshold                                                                      float64
	VADProbabilityThresholdSet                                                                   bool
}

func (h reportRunner) spec(kind sttchain.StrategyKind, label string, preference stt.StrategyPreference, batch bool, engineID string, adjust StreamConfigAdjust) StrategySpec {
	cfg := h.streamConfigForEngine(preference, engineID)
	if adjust.VADSilenceMs > 0 {
		cfg.VADSilenceMs = adjust.VADSilenceMs
	}
	if adjust.OverlapMaxStallRejects >= 0 && (preference == stt.PreferenceOverlap) {
		cfg.OverlapMaxStallRejects = adjust.OverlapMaxStallRejects
	}
	if adjust.OverlapWindowMs > 0 {
		cfg.OverlapWindowMs = adjust.OverlapWindowMs
	}
	if adjust.OverlapCommitRuns > 0 {
		cfg.OverlapCommitRuns = adjust.OverlapCommitRuns
	}
	if adjust.OverlapMaxWindowMs > 0 {
		cfg.OverlapMaxWindowMs = adjust.OverlapMaxWindowMs
	}
	if adjust.VADProbabilityThresholdSet {
		cfg.NeuralVADProbabilityThreshold = adjust.VADProbabilityThreshold
		cfg.NeuralVADProbabilityThresholdSet = true
	}
	return StrategySpec{Kind: kind, Label: label, EngineID: engineID, BuildSession: func(clip Clip) (Session, *MeteredProvider) {
		meter := h.newMeterForEngine(clip, engineID)
		if meter == nil {
			return nil, nil
		}
		if batch {
			return batchSession(meter, clip.Format), meter
		}
		return h.segmenterSession(meter, cfg, clip, engineID), meter
	}}
}

const evalEngineID = "eval-whisper-local"

func (h reportRunner) newMeterForEngine(clip Clip, engineID string) *MeteredProvider {
	if engineID == "" {
		engineID = evalEngineID
	}
	if h.deps.NewProviderForEngine != nil {
		if provider := h.deps.NewProviderForEngine(engineID); provider != nil {
			return NewMeteredProvider(provider, float64(clip.SampleRate*2))
		}
	}
	if h.deps.NewProvider == nil {
		return nil
	}
	return NewMeteredProvider(h.deps.NewProvider(), float64(clip.SampleRate*2))
}

func (h reportRunner) streamConfigForEngine(preference stt.StrategyPreference, engineID string) stt.StreamConfig {
	if engineID == "" {
		engineID = evalEngineID
	}
	cfg := h.deps.Defaults
	if cfg.Mode == "" {
		cfg = stt.Defaults()
	}
	cfg.Mode, cfg.StrategyPreference, cfg.EngineID = stt.ModeAuto, preference, engineID
	return cfg
}

func (h reportRunner) segmenterSession(meter *MeteredProvider, cfg stt.StreamConfig, clip Clip, engineID string) Session {
	// Legacy strategy requests do not carry an explicit engine id. The
	// stream config has already resolved that request to the evaluation
	// engine, and the chain's LocalEngines map must use the same key or the
	// segmenter sees no eligible provider and silently selects
	// BufferedFallback. Keep the resolved id in one place so the harness
	// actually exercises the requested VAD/Overlap strategy.
	if engineID == "" {
		engineID = cfg.EngineID
	}
	if engineID == "" {
		engineID = evalEngineID
	}
	chain := sttchain.NewChain(sttchain.Options{EnableLocal: true, LocalEngines: map[string]sttchain.Provider{engineID: meter}})
	selector := stt.NewSelector(providerBatchExecutor{provider: meter})
	selector.SpeechActivityURL = h.deps.SpeechActivityURL
	deps := segmenter.Deps{Chain: chain, Selector: selector}
	if h.deps.NewSpeakerIsolation != nil {
		deps.SpeakerIsolation = h.deps.NewSpeakerIsolation()
	}
	if h.deps.NewSpeakerExtraction != nil {
		deps.SpeakerExtraction = h.deps.NewSpeakerExtraction()
	}
	seg := segmenter.New(deps)
	// The portable-voice cohort is English. Keep the evaluation stream
	// metadata aligned with the browser/CLI product path; an empty language
	// hint lets Kyutai select a non-English token stream and can turn a valid
	// English clip into a catastrophic hallucination.
	start := sttchain.StreamStart{
		InputFormat: "pcm_s16le", InputSampleRate: protoint.FromInt(clip.SampleRate),
		Language: "en", EngineID: engineID,
	}
	return func(ctx context.Context, chunks <-chan sttchain.AudioChunk, events chan<- sttchain.StreamEvent) error {
		return seg.Run(ctx, start, cfg, chunks, events)
	}
}

func (h reportRunner) buildCellSpecs(cells []*experimentv1.EvaluationCell, thresholds []float64) ([]StrategySpec, error) {
	if len(cells) == 0 {
		return nil, fmt.Errorf("no evaluation cells")
	}
	if h.deps.NewProviderForEngine == nil {
		return nil, fmt.Errorf("provider-neutral cell factory is not configured")
	}
	specs := make([]StrategySpec, 0, len(cells))
	for i, cell := range cells {
		if cell == nil || cell.GetEngineId() == "" {
			return nil, fmt.Errorf("cells[%d].engine_id is required", i)
		}
		engineID := cell.GetEngineId()
		provider := h.deps.NewProviderForEngine(engineID)
		if provider == nil {
			return nil, fmt.Errorf("cells[%d] names unavailable engine %q", i, engineID)
		}
		preference, kind, batch, ok := evaluationCellStrategy(cell.GetStrategy())
		if !ok {
			return nil, fmt.Errorf("cells[%d] has unsupported strategy %q", i, cell.GetStrategy())
		}
		traits := provider.Traits()
		if batch && !traits.Batch {
			return nil, fmt.Errorf("cells[%d] engine %q does not support batch transcription", i, engineID)
		}
		if !traits.Supports(kind) {
			return nil, fmt.Errorf("cells[%d] engine %q does not support strategy %q", i, engineID, kind)
		}
		label := cell.GetLabel()
		if label == "" {
			label = engineID + ":" + cell.GetStrategy()
		}
		for _, variant := range thresholdVariants(cell.GetStrategy(), thresholds) {
			variantLabel := label
			adjust := StreamConfigAdjust{}
			if variant.set {
				variantLabel = thresholdLabel(label, variant.value)
				adjust.VADProbabilityThreshold, adjust.VADProbabilityThresholdSet = variant.value, true
			} else if variant.isDefault {
				variantLabel = fmt.Sprintf("%s [neural VAD threshold default (%s)]", label, strconv.FormatFloat(variant.value, 'g', -1, 64))
			}
			cfg := h.streamConfigForEngine(preference, engineID)
			if adjust.VADProbabilityThresholdSet {
				cfg.NeuralVADProbabilityThreshold = adjust.VADProbabilityThreshold
				cfg.NeuralVADProbabilityThresholdSet = true
			}
			spec := h.spec(kind, variantLabel, preference, batch, engineID, adjust)
			spec.ModelID, spec.PolicyProfile, spec.ReplayLane, spec.FaultProfile, spec.CellID = provider.Model(), cell.GetPolicyProfile(), evaluationReplayLaneName(cell.GetReplayLane()), cell.GetFaultProfile(), engineID+"/"+cell.GetStrategy()+"/"+evaluationReplayLaneName(cell.GetReplayLane())
			if variant.set {
				spec.CellID += "/vad-threshold:" + strconv.FormatFloat(variant.value, 'g', -1, 64)
			}
			spec.BuildSession = func(clip Clip) (Session, *MeteredProvider) {
				meter := h.newMeterForEngine(clip, engineID)
				if meter == nil {
					return nil, nil
				}
				if batch {
					return batchSession(meter, clip.Format), meter
				}
				return h.segmenterSession(meter, cfg, clip, engineID), meter
			}
			specs = append(specs, spec)
		}
	}
	return specs, nil
}

type probabilityThresholdVariant struct {
	value     float64
	set       bool
	isDefault bool
}

func thresholdVariants(strategyKind string, thresholds []float64) []probabilityThresholdVariant {
	if strategyKind != "vad_segment" && strategyKind != "vad" && strategyKind != "overlap_agree" && strategyKind != "overlap" {
		return []probabilityThresholdVariant{{}}
	}
	if len(thresholds) == 0 {
		return []probabilityThresholdVariant{{value: strategy.DefaultSpeechActivityThreshold, isDefault: true}}
	}
	variants := make([]probabilityThresholdVariant, 0, len(thresholds))
	for _, threshold := range thresholds {
		variants = append(variants, probabilityThresholdVariant{value: threshold, set: true})
	}
	return variants
}

func thresholdLabel(label string, threshold float64) string {
	return fmt.Sprintf("%s [neural VAD threshold %s]", label, strconv.FormatFloat(threshold, 'g', -1, 64))
}

func evaluationReplayLaneName(lane experimentv1.ReplayLane) string {
	switch lane {
	case experimentv1.ReplayLane_REPLAY_LANE_DETERMINISTIC:
		return "deterministic"
	case experimentv1.ReplayLane_REPLAY_LANE_REALTIME:
		return "realtime"
	case experimentv1.ReplayLane_REPLAY_LANE_PRODUCT_PATH:
		return "product_path"
	default:
		return "unspecified"
	}
}

func evaluationCellStrategy(kind string) (stt.StrategyPreference, sttchain.StrategyKind, bool, bool) {
	switch kind {
	case "batch", "buffered_fallback":
		return stt.PreferenceAuto, sttchain.StrategyBuffered, true, true
	case "vad_segment":
		return stt.PreferenceVAD, sttchain.StrategyVADSegment, false, true
	case "overlap_agree", "overlap":
		return stt.PreferenceOverlap, sttchain.StrategyOverlapAgree, false, true
	case "passthrough":
		return stt.PreferencePassthrough, sttchain.StrategyPassthrough, false, true
	default:
		return "", "", false, false
	}
}

type providerBatchExecutor struct{ provider sttchain.Provider }

func (e providerBatchExecutor) Execute(ctx context.Context, request sttchain.Request) (*sttchain.Result, error) {
	return e.provider.Transcribe(ctx, request)
}

func batchSession(meter *MeteredProvider, format string) Session {
	if format == "" {
		format = "pcm_s16le"
	}
	return func(ctx context.Context, chunks <-chan sttchain.AudioChunk, events chan<- sttchain.StreamEvent) error {
		defer close(events)
		var audio []byte
		for chunk := range chunks {
			audio = append(audio, chunk.Audio...)
		}
		result, err := meter.Transcribe(ctx, sttchain.Request{Audio: audio, Format: format})
		if err != nil {
			return fmt.Errorf("batch transcription failed: %w", err)
		}
		if result == nil {
			return fmt.Errorf("batch transcription returned no result")
		}
		transcript := result.Text
		events <- sttchain.StreamEvent{Kind: sttchain.StreamEventSegment, Segment: &sttchain.SegmentEvent{Text: transcript}}
		events <- sttchain.StreamEvent{Kind: sttchain.StreamEventDone, Done: &sttchain.DoneEvent{FinalText: transcript}}
		return nil
	}
}
