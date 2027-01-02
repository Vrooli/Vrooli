package activityedge

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/vrooli/cli-core/cliutil"
)

const (
	WhisperInferenceOwnerEnv   = "WHISPER_ACTIVITY_EDGE_INFERENCE_OWNER"
	WhisperInferenceOwnerFile  = "whisper-inference-owner.json"
	WhisperExpectedOwnerHeader = "X-Vrooli-Whisper-Expected-Owner"
	WhisperGenerationHeader    = "X-Vrooli-Whisper-Generation"
	WhisperModelDigestHeader   = "X-Vrooli-Whisper-Selected-Model-Sha256"
	WhisperRuntimeDigestHeader = "X-Vrooli-Whisper-Runtime-Sha256"
	WhisperSequenceHeader      = "X-Vrooli-Whisper-Sequence"
	maxWhisperFencedResponse   = 32 << 20
)

var errWhisperWorkerChanged = errors.New("managed Whisper worker changed before inference delivery")

// WhisperInferenceOwner is the private lifecycle-to-edge record. Its model
// digest identifies the selected launch file, not a measurement of resident
// weights. Bridge and worker bindings are observed by the lifecycle owner.
type WhisperInferenceOwner struct {
	Generation    string                 `json:"generation"`
	ModelSHA256   string                 `json:"selected_model_sha256"`
	ModelArtifact string                 `json:"selected_model_artifact,omitempty"`
	RuntimeSHA256 string                 `json:"runtime_sha256"`
	Owner         cliutil.ProcessBinding `json:"owner"`
	Bridge        cliutil.ProcessBinding `json:"bridge"`
	Worker        cliutil.ProcessBinding `json:"worker"`
	Edge          cliutil.ProcessBinding `json:"edge,omitempty"`
	Port          int                    `json:"port"`
	Pending       bool                   `json:"pending,omitempty"`
}

func ReadWhisperInferenceOwner(path string) (WhisperInferenceOwner, error) {
	record, _, err := readWhisperInferenceOwner(path)
	return record, err
}

func readWhisperInferenceOwner(path string) (WhisperInferenceOwner, bool, error) {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return WhisperInferenceOwner{}, false, nil
	}
	if err != nil {
		return WhisperInferenceOwner{}, false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 4096 {
		return WhisperInferenceOwner{}, true, errors.New("invalid private Whisper inference owner record")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return WhisperInferenceOwner{}, true, err
	}
	var record WhisperInferenceOwner
	if err := json.Unmarshal(data, &record); err != nil {
		return WhisperInferenceOwner{}, true, err
	}
	if record != (WhisperInferenceOwner{}) && (!digestString(record.Generation) || (!record.Pending &&
		(!digestString(record.ModelSHA256) || !digestString(record.RuntimeSHA256) ||
			record.Owner.PID <= 1 || record.Bridge.PID <= 1 || record.Worker.PID <= 1 || record.Port < 1 || record.Port > 65535))) {
		return WhisperInferenceOwner{}, true, errors.New("incomplete private Whisper inference identity")
	}
	return record, true, nil
}

func digestString(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil
}

func WriteWhisperInferenceOwner(path string, record WhisperInferenceOwner) error {
	return writeWhisperRecord(path, record)
}

func writeWhisperRecord(path string, record any) error {
	data, err := json.Marshal(record)
	if err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".whisper-inference-owner-*")
	if err != nil {
		return err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporary.Name(), path)
}

type whisperInferenceFence struct {
	path string
	base *http.Transport

	mu         sync.Mutex
	ownerKnown bool
	bound      WhisperInferenceOwner
	pool       *http.Transport
	sequence   whisperSequence
}

// The position is reserved before dispatch, including probes and abandoned
// requests. Only an uncontested first request or one dispatched after a
// verified success can establish a phase. Keep the counter across edge-only
// restarts so the same worker cannot appear cold twice.
type whisperSequence struct {
	Generation string
	Requests   uint64
	Warm       bool
}

func (f *whisperInferenceFence) reserveSequence(owner WhisperInferenceOwner) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bound != owner {
		return 0
	}
	path := f.path + ".sequence"
	s := &f.sequence
	if s.Generation != owner.Generation {
		var saved whisperSequence
		data, err := os.ReadFile(path)
		if err != nil && !os.IsNotExist(err) || err == nil && json.Unmarshal(data, &saved) != nil {
			return 0
		}
		if saved.Generation != owner.Generation {
			saved = whisperSequence{Generation: owner.Generation}
		}
		*s = saved
	}
	s.Requests++
	if writeWhisperRecord(path, *s) != nil || !s.Warm && s.Requests > 1 {
		return 0
	}
	return s.Requests
}

func (f *whisperInferenceFence) verifiedSequence(owner WhisperInferenceOwner, reserved uint64) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := &f.sequence
	if f.bound != owner || s.Generation != owner.Generation {
		return 0
	}
	if !s.Warm {
		s.Warm = true
		if writeWhisperRecord(f.path+".sequence", *s) != nil {
			return 0
		}
	}
	if reserved == 1 && s.Requests != 1 {
		return 0
	}
	return reserved
}

func (f *whisperInferenceFence) currentOwner() (WhisperInferenceOwner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	owner, present, err := readWhisperInferenceOwner(f.path)
	if err != nil || (!present && f.ownerKnown) {
		return WhisperInferenceOwner{}, errWhisperWorkerChanged
	}
	f.ownerKnown = f.ownerKnown || present
	return owner, nil
}

func (f *whisperInferenceFence) transportFor(owner WhisperInferenceOwner) *http.Transport {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.pool != nil && f.bound == owner {
		return f.pool
	}
	if f.pool != nil {
		f.pool.CloseIdleConnections()
	}
	f.bound = owner
	f.pool = f.base.Clone()
	f.pool.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := f.base.DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		if err := authorizeUnixPeer(conn, owner.Bridge.PID, owner.Bridge.UID); err != nil {
			_ = conn.Close()
			return nil, errWhisperWorkerChanged
		}
		return conn, nil
	}
	return f.pool
}

// A request constraint, never an identity assertion. Bind the full owner
// including its process bindings, without passing metadata on to the worker.
func (o WhisperInferenceOwner) dispatchToken() string {
	data, _ := json.Marshal(o)
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func clearWhisperIdentity(h http.Header) {
	h.Del(WhisperExpectedOwnerHeader)
	h.Del(WhisperGenerationHeader)
	h.Del(WhisperModelDigestHeader)
	h.Del(WhisperRuntimeDigestHeader)
	h.Del(WhisperSequenceHeader)
}

func (f *whisperInferenceFence) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Clone(r.Context())
	clearWhisperIdentity(request.Header)
	if r.Method != http.MethodPost || (r.URL.Path != "/asr" && r.URL.Path != "/inference") {
		response, err := f.base.RoundTrip(request)
		if response != nil {
			clearWhisperIdentity(response.Header)
			clearWhisperIdentity(response.Trailer)
		}
		return response, err
	}
	var owner WhisperInferenceOwner
	var err error
	if f.path != "" {
		owner, err = f.currentOwner()
		if err != nil || owner.Pending {
			return nil, errWhisperWorkerChanged
		}
	}
	if len(r.Header.Values(WhisperExpectedOwnerHeader)) != 0 &&
		(owner.Generation == "" || !exactHeader(r.Header, WhisperExpectedOwnerHeader, owner.dispatchToken())) {
		return nil, errWhisperWorkerChanged
	}
	transport := f.base
	var sequence uint64
	if owner.Generation != "" {
		if err := owner.VerifyListener(); err != nil {
			return nil, errWhisperWorkerChanged
		}
		transport = f.transportFor(owner)
		sequence = f.reserveSequence(owner)
	}
	response, err := transport.RoundTrip(request)
	if err != nil {
		return response, err
	}
	clearWhisperIdentity(response.Header)
	if f.path == "" {
		return response, nil // direct routes preserve their response behavior
	}
	// A positive managed response becomes visible only after its full body
	// and its post-response owner check. Pooled connections stay scoped to
	// the bridge that was observed for their generation.
	if owner.Generation != "" {
		body, err := io.ReadAll(io.LimitReader(response.Body, maxWhisperFencedResponse+1))
		_ = response.Body.Close()
		if err != nil || len(body) > maxWhisperFencedResponse {
			return nil, errors.New("managed Whisper response exceeded the verified read contract")
		}
		response.Body = io.NopCloser(bytes.NewReader(body))
		clearWhisperIdentity(response.Trailer)
	}
	current, err := f.currentOwner()
	if err != nil || current != owner || (owner.Generation != "" && owner.VerifyListener() != nil) {
		_ = response.Body.Close()
		return nil, errWhisperWorkerChanged
	}
	if owner.Generation != "" && response.StatusCode == http.StatusOK {
		response.Header.Set(WhisperGenerationHeader, owner.Generation)
		response.Header.Set(WhisperModelDigestHeader, owner.ModelSHA256)
		response.Header.Set(WhisperRuntimeDigestHeader, owner.RuntimeSHA256)
		if sequence = f.verifiedSequence(owner, sequence); sequence != 0 {
			response.Header.Set(WhisperSequenceHeader, strconv.FormatUint(sequence, 10))
		}
	}
	return response, nil
}
