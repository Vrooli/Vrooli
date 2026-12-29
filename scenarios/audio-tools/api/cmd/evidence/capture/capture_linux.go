package capture

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"audio-tools/cmd/evidence/ops"
	"audio-tools/handlers/stt"
	"audio-tools/internal/capabilities"
	"audio-tools/internal/catalog"
	"audio-tools/internal/evidence"
	"audio-tools/internal/logx"
	"audio-tools/internal/stt/chain"
	sttpipeline "audio-tools/internal/stt/pipeline"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/binaryfetch"
	"github.com/vrooli/vrooli/packages/capacity/whispercpu"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/encoding/protojson"
)

var caseKey = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._@-]{0,159}$")

// CaptureCPU measures first and subsequent requests on the same offline
// worker, with no live resource or settings access. The input manifest is
// frozen before inference. No answer is passed to the recognizer.
func CaptureCPU(ctx context.Context, cohort, modelID, out string) (any, error) {
	m, ok := catalog.DefaultModels().ByID(modelID)
	if !ok || m.Artifact == nil || m.Artifact.Resource != "whisper" || m.Capability != catalog.CapabilitySTT || m.Runtime != "whisper.cpp" {
		return nil, errors.New("expected a catalogued local Whisper model")
	}
	data, err := os.ReadFile(cohort)
	if err != nil {
		return nil, err
	}
	var frozen struct {
		Scope string
		Cases []ops.FrozenCase
	}
	if json.Unmarshal(data, &frozen) != nil || frozen.Scope != "software_regression" || len(frozen.Cases) < evidence.DefaultRule().Dictation.MinComparisons {
		return nil, errors.New("expected a complete software_regression cohort")
	}
	keys, digests := map[string]bool{}, map[string]bool{}
	for _, c := range frozen.Cases {
		if !caseKey.MatchString(c.Key) || keys[c.Key] || digests[c.AudioSHA256] || c.SourceKind != "first_party_control" || c.NoTarget || c.RawSHA256 != "" || strings.TrimSpace(c.Reference) == "" || !filepath.IsAbs(c.AudioPath) {
			return nil, fmt.Errorf("invalid or repeated software control %q", c.Key)
		}
		keys[c.Key], digests[c.AudioSHA256] = true, true
		if info, err := os.Stat(c.AudioPath); err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > sttpipeline.MaxAudioSize {
			return nil, fmt.Errorf("invalid audio file %q", c.Key)
		}
		if digest, err := binaryfetch.FileDigestContext(ctx, c.AudioPath); err != nil || digest != c.AudioSHA256 {
			return nil, fmt.Errorf("audio digest mismatch %q", c.Key)
		}
	}
	out, err = filepath.Abs(out)
	if err != nil {
		return nil, err
	}
	if _, err = os.Lstat(out); !os.IsNotExist(err) {
		return nil, errors.New("capture output must be a new directory")
	}
	if os.Geteuid() != 0 {
		// Share the trial runner's non-blocking CPU/inference slot. The
		// worker re-executes as namespace root while the parent holds it.
		slot := filepath.Join(os.Getenv("HOME"), ".cache", "audio-tools", "inference.lock")
		if err = os.MkdirAll(filepath.Dir(slot), 0700); err != nil {
			return nil, err
		}
		lock, err := os.OpenFile(slot, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		defer lock.Close()
		if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			return nil, fmt.Errorf("local decoder busy: %w", err)
		}
	}
	return whispercpu.RunCPU(ctx, m.Artifact.Name, func(w whispercpu.CPUWorker) (any, error) {
		// Publish only a complete generation. Keep failed measurements under
		// their own name so a retry can collect a new ordinal 1.
		stage, err := os.MkdirTemp(filepath.Dir(out), "."+filepath.Base(out)+".partial-")
		if err != nil {
			return nil, err
		}
		checker := &capabilities.StaticChecker{Available: func() (bool, string) {
			owner, ok := w.Client.LiveOwner()
			return ok && owner == w.Owner, "private worker listener"
		}}
		caps := capabilities.NewRegistry([]capabilities.Def{{ID: "whisper-stt", Enabled: true}}, map[string]capabilities.Checker{"whisper-stt": checker}, 0)
		svc := sttpipeline.NewWhisperTranscriber(caps, "http://private.invalid/asr?output=json", privateOnly{}, nil)
		svc.SetManagedInferenceClient(w.Client)
		chain := sttchain.NewChain(sttchain.Options{Local: sttchain.NewLocalProvider(svc), EnableLocal: true})
		handler := stt.NewConnectHandler(stt.Deps{Chain: chain, Registry: catalog.DefaultEngines(), Logger: logx.Std{}, Clock: schedule.System()})
		var captures []ops.CPUMeasurement
		for i, c := range frozen.Cases {
			audio, err := os.ReadFile(c.AudioPath)
			if err != nil || fmt.Sprintf("%x", sha256.Sum256(audio)) != c.AudioSHA256 {
				return nil, fmt.Errorf("changed audio %q", c.Key)
			}
			req := connect.NewRequest(&sttv1.TranscribeRequest{Audio: audio, Format: commonv1.AudioFormat_AUDIO_FORMAT_WAV})
			req.Header().Set("X-Audio-Model-ID", modelID)
			started := time.Now()
			timeout, cancel := context.WithTimeout(ctx, 5*time.Minute)
			resp, err := handler.Transcribe(timeout, req)
			cancel()
			elapsed := time.Since(started)
			if err != nil {
				return nil, fmt.Errorf("capture %s: %w", c.Key, err)
			}
			r := resp.Msg
			policy := r.PolicyDetails
			current, ok := w.Client.LiveOwner()
			if !ok || current != w.Owner || r.ModelId != modelID || r.ProviderId != "whisper-stt" || r.ProviderTier.String() != "PROVIDER_TIER_LOCAL" || r.LatencyMs <= 0 ||
				policy["managed_whisper_generation"] != w.Owner.Generation || policy["managed_whisper_selected_model_sha256"] != w.Owner.ModelSHA256 ||
				policy["managed_whisper_runtime_sha256"] != w.Owner.RuntimeSHA256 || policy["managed_whisper_sequence"] != strconv.Itoa(i+1) {
				return nil, fmt.Errorf("unexpected worker, model or sequence for %s", c.Key)
			}
			// No host inventory is available inside this namespace. The
			// owner verified the process argv against resource.json's CPU
			// launch and joined its PID to this response through the edge.
			policy["managed_whisper_mode"] = "cpu"
			policy["evidence_condition"] = "cpu"
			policy["evidence_capture"] = "isolated_cpu"
			raw, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(r)
			if err != nil {
				return nil, err
			}
			var obj map[string]any
			if err = json.Unmarshal(raw, &obj); err != nil {
				return nil, err
			}
			obj["audio_sha256"], obj["observed_at"] = c.AudioSHA256, time.Now().UTC().Format(time.RFC3339Nano)
			obj["completed"] = true
			path := filepath.Join(stage, c.Key+".stt.json")
			hash, err := writeCapture(path, obj)
			if err != nil {
				return nil, err
			}
			frozen.Cases[i].RawSHA256 = hash
			captures = append(captures, ops.CPUMeasurement{
				Key: c.Key, AudioSHA256: c.AudioSHA256, RawSHA256: hash, Sequence: i + 1, Latency: r.LatencyMs, Handler: float64(elapsed) / float64(time.Millisecond),
			})
		}
		receipt := ops.CPUReceipt{Schema: ops.CPUReceiptSchema, Model: modelID, Condition: "cpu", Platform: runtime.GOOS + "/" + runtime.GOARCH,
			ModelSHA256: w.Owner.ModelSHA256, RuntimeSHA256: w.Owner.RuntimeSHA256, Generation: w.Owner.Generation, Startup: float64(w.Startup) / float64(time.Millisecond),
			CohortSHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Cases: captures}
		if _, err = writeCapture(filepath.Join(stage, "cases.json"), map[string]any{"scope": "capture_replay", "cases": frozen.Cases}); err != nil {
			return nil, err
		}
		if _, err = writeCapture(filepath.Join(stage, "receipt.json"), receipt); err != nil {
			return nil, err
		}
		if _, err = os.Lstat(out); !os.IsNotExist(err) {
			return nil, errors.New("capture output path changed while running")
		}
		if err = os.Rename(stage, out); err != nil {
			return nil, err
		}
		return receipt, nil
	})
}

func writeCapture(path string, object any) (string, error) {
	b, err := json.MarshalIndent(object, "", "  ")
	if err != nil {
		return "", err
	}
	b = append(b, '\n')
	if err = os.WriteFile(path, b, 0600); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(b)), nil
}

// An owner record missing at dispatch must never open an attached endpoint.
type privateOnly struct{}

func (privateOnly) Do(*http.Request) (*http.Response, error) {
	return nil, errors.New("isolated worker identity unavailable")
}
