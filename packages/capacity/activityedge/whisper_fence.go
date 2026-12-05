package activityedge

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/vrooli/cli-core/cliutil"
)

const (
	WhisperInferenceOwnerEnv   = "WHISPER_ACTIVITY_EDGE_INFERENCE_OWNER"
	WhisperInferenceOwnerFile  = "whisper-inference-owner.json"
	WhisperGenerationHeader    = "X-Vrooli-Whisper-Generation"
	WhisperModelDigestHeader   = "X-Vrooli-Whisper-Selected-Model-Sha256"
	WhisperRuntimeDigestHeader = "X-Vrooli-Whisper-Runtime-Sha256"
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

// VerifyListener checks that the exact observed worker still owns the unique
// private loopback listen socket. Procfs is scoped to the worker's namespace.
func (o WhisperInferenceOwner) VerifyListener() error {
	for _, expected := range []cliutil.ProcessBinding{o.Owner, o.Bridge, o.Worker} {
		current, err := cliutil.ObserveProcessBinding(expected.PID)
		if err != nil || current != expected {
			return errWhisperWorkerChanged
		}
	}
	base := filepath.Join("/proc", strconv.Itoa(o.Worker.PID))
	table, err := os.ReadFile(filepath.Join(base, "net/tcp"))
	if err != nil {
		return err
	}
	listener := ""
	address := fmt.Sprintf("0100007F:%04X", o.Port)
	for _, line := range strings.Split(string(table), "\n") {
		fields := strings.Fields(line)
		if len(fields) <= 9 || fields[3] != "0A" || fields[1] != address {
			continue
		}
		if listener != "" {
			return errWhisperWorkerChanged
		}
		listener = "socket:[" + fields[9] + "]"
	}
	files, err := os.ReadDir(filepath.Join(base, "fd"))
	if err != nil {
		return err
	}
	for _, file := range files {
		target, _ := os.Readlink(filepath.Join(base, "fd", file.Name()))
		if listener != "" && target == listener {
			return nil
		}
	}
	return errWhisperWorkerChanged
}

type whisperInferenceFence struct {
	path string
	base *http.Transport

	mu         sync.Mutex
	ownerKnown bool
	bound      WhisperInferenceOwner
	pool       *http.Transport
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

func clearWhisperIdentity(h http.Header) {
	h.Del(WhisperGenerationHeader)
	h.Del(WhisperModelDigestHeader)
	h.Del(WhisperRuntimeDigestHeader)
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
	transport := f.base
	if owner.Generation != "" {
		if err := owner.VerifyListener(); err != nil {
			return nil, errWhisperWorkerChanged
		}
		transport = f.transportFor(owner)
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
	}
	return response, nil
}
