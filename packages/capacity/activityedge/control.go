package activityedge

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

const whisperPrivateInferenceHeader = "X-Vrooli-Whisper-Private-Inference"
const residentAdmissionHeader = "X-Vrooli-Resident-Admission"

// ErrResidentStatusUnsupported marks a verified older edge without the
// read-only endpoint. Other control errors must still fail a preview.
var ErrResidentStatusUnsupported = errors.New("resident status unavailable on this edge")

func serveControlSocket(path string, h *Handlers, managedWhisperASR http.Handler) (*http.Server, net.Listener, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, nil, err
	}
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, nil, fmt.Errorf("control path exists and is not a socket")
		}
		return nil, nil, fmt.Errorf("control socket already exists")
	} else if !os.IsNotExist(err) {
		return nil, nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		_ = os.Remove(path)
		return nil, nil, err
	}
	mux := http.NewServeMux()
	if managedWhisperASR != nil {
		mux.Handle("POST /asr", managedWhisperASR)
	}
	if h.resident != nil {
		mux.HandleFunc("GET /resident", h.residentStatus)
		if h.resident.resolve == nil {
			mux.HandleFunc("POST /resident", h.bindResident)
		}
	}
	mux.HandleFunc("/ready", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "GET required", http.StatusMethodNotAllowed)
			return
		}
		h.trackerMu.Lock()
		ready := h.tracker != nil
		h.trackerMu.Unlock()
		if !ready {
			http.Error(w, "tracker unavailable", http.StatusServiceUnavailable)
			return
		}
		if managedWhisperASR != nil {
			w.Header().Set(whisperPrivateInferenceHeader, "1")
		}
		if h.resident != nil && h.resident.resolve == nil {
			w.Header().Set(residentAdmissionHeader, h.resource())
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/drain", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		if err := h.Drain(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusRequestTimeout)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/resume", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		h.Resume()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/reconcile", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST required", http.StatusMethodNotAllowed)
			return
		}
		if g := h.resident; g != nil && g.resolve != nil {
			// The owner may be waking a request already tracked here. Never
			// wait for that request or shrink its grant during reconciliation.
			if err := g.reconcile(r.Context(), h.tracker); err != nil {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
		}
		if h.StartupReconcile == nil {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// Reconcile only when no public request is in flight. A request may be
		// waiting for this very lifecycle start to wake its backend; waiting for
		// it to finish here would deadlock. If busy, that request will apply the
		// current policy when it reaches the backend.
		h.trackerMu.Lock()
		tr := h.tracker
		h.trackerMu.Unlock()
		if tr == nil {
			http.Error(w, "tracker unavailable", http.StatusServiceUnavailable)
			return
		}
		drained, err := tr.drainIfIdle(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusRequestTimeout)
			return
		}
		if !drained {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		h.startupMu.Lock()
		upstream := h.startupUpstream
		h.startupMu.Unlock()
		if err := h.StartupReconcile(r.Context(), upstream); err != nil {
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if h.UnloadIdleModel != nil {
		mux.HandleFunc("/unload-idle", func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPost {
				http.Error(w, "POST required", http.StatusMethodNotAllowed)
				return
			}
			defer r.Body.Close()
			var request modelUnloadRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&request); err != nil || !validUnloadModel(request.Model) ||
				decoder.Decode(new(json.RawMessage)) != io.EOF {
				http.Error(w, "one exact model name is required", http.StatusBadRequest)
				return
			}
			h.startupMu.Lock()
			upstream := h.startupUpstream
			h.startupMu.Unlock()
			if upstream.Client == nil {
				http.Error(w, "private upstream is unavailable", http.StatusServiceUnavailable)
				return
			}
			result, err := h.UnloadIdleModel(r.Context(), upstream, request.Model)
			if err != nil {
				http.Error(w, err.Error(), http.StatusConflict)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(result)
		})
	}
	return &http.Server{Handler: mux}, listener, nil
}

// ControlSocketRequest sends one lifecycle command over the private local
// activity-edge control socket. It is exported for the resource owner and
// intentionally accepts only fixed lifecycle actions.
func ControlSocketRequest(ctx context.Context, path, action string) error {
	if action != "drain" && action != "resume" && action != "reconcile" {
		return fmt.Errorf("unsupported activity-edge control action %q", action)
	}
	return postControlSocket(ctx, path, action, nil, nil, nil)
}

type modelUnloadRequest struct {
	Model string `json:"model"`
}

type ModelUnloadResult struct {
	Model    string `json:"model"`
	Unloaded bool   `json:"unloaded"`
	Resident bool   `json:"resident"`
}

func validUnloadModel(model string) bool {
	return len(model) > 0 && len(model) <= 255 && !strings.ContainsAny(model, " \t\r\n")
}

// ControlSocketUnloadIdle asks the owner edge to release one resident model.
func ControlSocketUnloadIdle(ctx context.Context, path, model string) (ModelUnloadResult, error) {
	var result ModelUnloadResult
	if !validUnloadModel(model) {
		return result, fmt.Errorf("one exact model name is required")
	}
	body, err := json.Marshal(modelUnloadRequest{Model: model})
	if err != nil {
		return result, err
	}
	err = postControlSocket(ctx, path, "unload-idle", body, &result, nil)
	return result, err
}

func postControlSocket(ctx context.Context, path, action string, payload []byte, result any, peer *cliutil.ProcessBinding) error {
	_, err := controlSocket(ctx, path, http.MethodPost, action, payload, result, peer)
	return err
}

func controlSocket(ctx context.Context, path, method, action string, payload []byte, result any, peer *cliutil.ProcessBinding) (http.Header, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if err != nil {
		return nil, fmt.Errorf("connect activity-edge control socket: %w", err)
	}
	defer conn.Close()
	if peer != nil {
		if err := authorizeUnixPeer(conn, peer.PID, peer.UID); err != nil {
			return nil, err
		}
		if actual, err := cliutil.ObserveProcessBinding(peer.PID); err != nil || actual != *peer {
			return nil, fmt.Errorf("activity-edge control peer changed generation")
		}
	}
	stopCancel := applyControlContext(ctx, conn)
	defer stopCancel()
	request, err := http.NewRequestWithContext(ctx, method, "http://activity-edge/"+action, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	if err := request.Write(conn); err != nil {
		return nil, fmt.Errorf("write activity-edge control request: %w", err)
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), request)
	if err != nil {
		return nil, fmt.Errorf("read activity-edge control response: %w", err)
	}
	defer response.Body.Close()
	if result != nil && response.StatusCode == http.StatusOK {
		return response.Header, json.NewDecoder(io.LimitReader(response.Body, 4096)).Decode(result)
	}
	if result == nil && response.StatusCode == http.StatusNoContent {
		return response.Header, nil
	}
	if method == http.MethodGet && action == "resident" &&
		(response.StatusCode == http.StatusNotFound || response.StatusCode == http.StatusMethodNotAllowed) {
		return nil, ErrResidentStatusUnsupported
	}
	detail, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	return nil, fmt.Errorf("activity-edge %s returned %s: %s", action, response.Status, strings.TrimSpace(string(detail)))
}

func ControlSocketReady(ctx context.Context, path string) error {
	_, err := controlSocketReadiness(ctx, path, nil)
	return err
}

// ControlSocketSupportsResidentAdmission checks controller-managed placement
// support. An independently guarded edge cannot attest to controller behavior
// during a capacity downgrade.
func ControlSocketSupportsResidentAdmission(ctx context.Context, path, resource string, peer cliutil.ProcessBinding) (bool, error) {
	header, err := controlSocketReadiness(ctx, path, &peer)
	return resource != "" && header.Get(residentAdmissionHeader) == resource, err
}

// ControlSocketSupportsWhisperInference checks the exact companion before the
// resource owner enrolls it for managed ASR. Older retained edges can report
// readiness without the private inference route.
func ControlSocketSupportsWhisperInference(ctx context.Context, path string, peer cliutil.ProcessBinding) (bool, error) {
	header, err := controlSocketReadiness(ctx, path, &peer)
	return header.Get(whisperPrivateInferenceHeader) == "1", err
}

func controlSocketReadiness(ctx context.Context, path string, peer *cliutil.ProcessBinding) (http.Header, error) {
	return controlSocket(ctx, path, http.MethodGet, "ready", nil, nil, peer)
}

func applyControlContext(ctx context.Context, conn net.Conn) func() bool {
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	return context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
}
