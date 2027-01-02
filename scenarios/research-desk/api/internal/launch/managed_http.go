package launch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const ManagedDispatchPath = "/api/v1/research/managed-dispatch"
const ManagedApprovalPath = ManagedDispatchPath + "/approval"

type managedExchange struct {
	ManagedRequest
	CallbackID uuid.UUID `json:"callback_id"`
}

// ManagedHTTP carries only the Desk service credential. The originating
// operator's proof stays with the active Desk launch.
type ManagedHTTP struct {
	BaseURL       func(context.Context) (string, error)
	Authorization func(context.Context) (string, error)
	VerifyHandoff func(ctx context.Context, commission, topic, ws, packetSHA256 string) error

	mu     sync.Mutex
	active map[uuid.UUID]func(context.Context, ManagedRequest) (ManagedApproval, error)
}

var managedHTTPClient = &http.Client{
	Timeout:       controlTime,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (m *ManagedHTTP) checkHandoff(handoff string) error {
	if handoff != "" && (handoff != handoffContractID || m.VerifyHandoff == nil) {
		return fmt.Errorf("Research Desk cannot verify the required research handoff")
	}
	return nil
}

func (m *ManagedHTTP) ReadyFor(ctx context.Context, runner, handoff string) error {
	if err := m.checkHandoff(handoff); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var result struct {
		Ready           bool   `json:"ready"`
		HandoffContract string `json:"handoff_contract,omitempty"`
	}
	if err := m.request(ctx, http.MethodGet, runner, handoff, nil, &result); err != nil {
		return err
	}
	if result.HandoffContract != handoff {
		return fmt.Errorf("Agent Manager did not confirm the required handoff contract. Check the deployed worker admission and handoff verifier")
	}
	if !result.Ready {
		return fmt.Errorf("Agent Manager did not report managed dispatch ready")
	}
	return nil
}

func (m *ManagedHTTP) Run(ctx context.Context, req ManagedRequest, check func(context.Context, ManagedRequest) (ManagedApproval, error)) (ManagedReceipt, error) {
	if err := m.checkHandoff(req.HandoffContract); err != nil {
		return ManagedReceipt{}, err
	}
	id := uuid.New()
	m.mu.Lock()
	if m.active == nil {
		m.active = make(map[uuid.UUID]func(context.Context, ManagedRequest) (ManagedApproval, error))
	}
	m.active[id] = check
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.active, id)
		m.mu.Unlock()
	}()
	var result ManagedReceipt
	err := m.request(ctx, http.MethodPost, "", "", &managedExchange{ManagedRequest: req, CallbackID: id}, &result)
	return result, err
}

func (m *ManagedHTTP) request(ctx context.Context, method, runner, handoff string, input *managedExchange, output any) error {
	base, err := m.BaseURL(ctx)
	if err != nil {
		return err
	}
	authorization, err := m.Authorization(ctx)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(authorization, "Bearer ") || len(strings.TrimSpace(strings.TrimPrefix(authorization, "Bearer "))) == 0 {
		return fmt.Errorf("Agent Manager dispatch requires the Research Desk service credential")
	}
	var body io.Reader
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+ManagedDispatchPath, body)
	if err != nil {
		return err
	}
	if runner != "" || handoff != "" {
		q := req.URL.Query()
		if runner != "" {
			q.Set("manager_runner", runner)
		}
		if handoff != "" {
			q.Set("handoff_contract", handoff)
		}
		req.URL.RawQuery = q.Encode()
	}
	req.Header.Set("Authorization", authorization)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := managedHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if method == http.MethodGet && resp.StatusCode == http.StatusServiceUnavailable {
		// Older Agent Manager versions send only ready=false. Never relay raw peer errors.
		var failure struct {
			Reason  string   `json:"reason"`
			Reasons []string `json:"reasons"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 1024)).Decode(&failure) == nil {
			known := map[string]string{
				"native_loopback_unsupported":   "Native Codex cannot enforce the manager profile's localhost-only network setting. Keep the restriction and choose a compatible route",
				"native_controller_unavailable": "Check Web Console discovery and native Codex goal support",
				"codex_role_unavailable":        "Check the commission manager profile's eligible interactive Codex models",
				"native_controls_unavailable":   "Check whether native Codex can enforce the resolved network, sandbox and tool controls",
				"native_sessions_unavailable":   "Check Agent Manager access to Web Console session listing",
				"handoff_unavailable":           "Check the Agent Manager research handoff verifier and worker admission support",
				"goal_loop_disabled":            "OpenCode requires the Agent Manager engine goal loop (goalLoop.enabled is false)",
				"profile_unavailable":           "Check the Research Desk commission manager profile and its orchestration scope",
				"reservation_unavailable":       "Check Agent Manager dispatch reservation storage",
				"callback_unavailable":          "Check Research Desk discovery and the agent-manager-research-desk service credential",
				"dispatcher_unavailable":        "Check Agent Manager dispatcher wiring and research home",
				"runtime_unavailable":           "Check Agent Manager runner availability and the selected profile configuration",
			}
			var hints []string
			for _, reason := range append([]string{failure.Reason}, failure.Reasons...) {
				if hint := known[reason]; hint != "" && !slices.Contains(hints, hint) {
					hints = append(hints, hint)
				}
			}
			if len(hints) > 0 {
				return fmt.Errorf("Agent Manager dispatch returned HTTP 503: %s", strings.Join(hints, ". "))
			}
		}
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Agent Manager dispatch returned HTTP %d", resp.StatusCode)
	}
	if output != nil {
		return decodeManagedJSON(http.MaxBytesReader(nil, resp.Body, 16384), output)
	}
	return nil
}

// Approval serves one authenticated reverse check against an active launch.
// A callback ID correlates a request and carries no authority.
func (m *ManagedHTTP) Approval(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isManagedPeer(r.Context(), time.Now()) {
		http.Error(w, "managed dispatch approval requires Agent Manager", http.StatusForbidden)
		return
	}
	var exchange managedExchange
	if err := decodeManagedJSON(http.MaxBytesReader(w, r.Body, 4096), &exchange); err != nil {
		http.Error(w, "invalid managed dispatch callback", http.StatusBadRequest)
		return
	}
	m.mu.Lock()
	check := m.active[exchange.CallbackID]
	m.mu.Unlock()
	if check == nil {
		http.Error(w, "no matching active managed dispatch", http.StatusForbidden)
		return
	}
	approval, err := check(r.Context(), exchange.ManagedRequest)
	if err != nil {
		http.Error(w, "current managed dispatch approval refused", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(approval)
}

func decodeManagedJSON(reader io.Reader, out any) error {
	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return fmt.Errorf("expected one managed dispatch object")
	}
	return nil
}
