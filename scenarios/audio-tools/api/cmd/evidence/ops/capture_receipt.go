package ops

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"audio-tools/internal/evidence"
)

const CPUReceiptSchema = "audio-tools.cpu-capture/v1"

type CPUMeasurement struct {
	Key         string  `json:"case_key"`
	AudioSHA256 string  `json:"audio_sha256"`
	RawSHA256   string  `json:"raw_stt_sha256"`
	Sequence    int     `json:"sequence"`
	Latency     float64 `json:"latency_ms"`
	Handler     float64 `json:"handler_ms"`
}
type CPUReceipt struct {
	Schema        string           `json:"schema"`
	Model         string           `json:"model_id"`
	Condition     string           `json:"condition"`
	Platform      string           `json:"platform"`
	ModelSHA256   string           `json:"model_sha256"`
	RuntimeSHA256 string           `json:"runtime_sha256"`
	Generation    string           `json:"generation"`
	Startup       float64          `json:"startup_ms"`
	CohortSHA256  string           `json:"cohort_sha256"`
	Cases         []CPUMeasurement `json:"cases"`
}

// One fresh isolated capture is indivisible. Verify the entire original input
// against the comparison cohort, then every ordinal and output against this
// receipt, even if the result enumerates cases in another order.
type captureSet struct {
	pins        map[string]string
	frozen      []FrozenCase
	inferences  map[string]bool
	receipt     *CPUReceipt
	receiptPath string
}

func (s *captureSet) verifyWorker(path, hash string, policy map[string]string, c FrozenCase, latency float64, q *evidence.Qualification) error {
	origin := policy["evidence_capture"]
	if origin == "" && s.receipt == nil {
		return nil
	}
	if origin != "isolated_cpu" || q.Mode != "cpu" || q.Condition != "cpu" {
		return errors.New("unknown or mixed capture source")
	}
	receiptPath := filepath.Join(filepath.Dir(path), "receipt.json")
	if s.receipt == nil {
		b, err := os.ReadFile(receiptPath)
		var r CPUReceipt
		if len(s.inferences) != 1 || err != nil || fmt.Sprintf("%x", sha256.Sum256(b)) != s.pins[receiptPath] || json.Unmarshal(b, &r) != nil ||
			r.Schema != CPUReceiptSchema || r.Model != q.BaseModel || r.ModelSHA256 != q.ModelSHA256 || r.RuntimeSHA256 != q.RuntimeSHA256 ||
			r.Startup <= 0 || r.Condition != q.Condition || r.Platform != q.Platform || len(r.Cases) != len(s.frozen) {
			return errors.New("unverified isolated worker receipt")
		}
		var frozen struct {
			Scope string
			Cases []FrozenCase
		}
		var input []byte
		for file, digest := range s.pins {
			if digest == r.CohortSHA256 {
				input, err = os.ReadFile(file)
				break
			}
		}
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(input)) != r.CohortSHA256 || json.Unmarshal(input, &frozen) != nil || frozen.Scope != "software_regression" || !slices.Equal(frozen.Cases, s.frozen) {
			return errors.New("isolated worker input does not match frozen controls")
		}
		s.receipt = &r
		s.receiptPath = receiptPath
	}
	seq, err := strconv.Atoi(policy["managed_whisper_sequence"])
	if err != nil || seq <= 0 || seq > len(s.frozen) || receiptPath != s.receiptPath || policy["managed_whisper_generation"] != s.receipt.Generation || s.frozen[seq-1] != c {
		return errors.New("isolated worker generation or case order changed")
	}
	sample := s.receipt.Cases[seq-1]
	if sample.Key != c.Key || sample.Sequence != seq || sample.AudioSHA256 != c.AudioSHA256 || sample.RawSHA256 != hash || sample.Latency != latency || sample.Handler < latency {
		return errors.New("isolated output differs from measured case")
	}
	return nil
}
