package agentaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/jpeg"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/browsertargets"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/drivertest"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

type workspaceHistoryGateway struct{}

func (workspaceHistoryGateway) Verify(_ context.Context, token string) (identity.Principal, error) {
	role := browsertargets.GatewayRole
	return identity.Principal{Kind: identity.ActorService, Verified: true,
		Audience: role.Audience, Subject: role.Principal(token), Scopes: []string{role.Scope}}, nil
}

func TestAgentManagerBrowserTargetRequiresInvocationStart(t *testing.T) {
	targetID := uuid.New()
	start := time.Now().UTC().Add(-time.Minute)
	deadline := start.Add(2 * time.Minute)
	offsetStart := start.In(time.FixedZone("UTC+1", 3600))
	for _, tc := range []struct {
		name       string
		invocation *time.Time
		valid      bool
	}{
		{name: "omitted"},
		{name: "at expiry", invocation: &deadline},
		{name: "valid instant with offset", invocation: &offsetStart, valid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := map[string]any{
				"target_id": targetID, "run_id": uuid.New(), "owner_key": strings.Repeat("a", 64),
				"grant_receipt": "fixture-grant", "profile_id": "profile", "view": true,
				"allowed_origins": []string{"https://example.test"}, "max_actions": 1, "max_bytes": 1024,
				"expires_at": deadline,
			}
			if tc.invocation != nil {
				reply["invocation_started_at"] = *tc.invocation
			}
			authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_ = json.NewEncoder(w).Encode(reply)
			}))
			t.Cleanup(authority.Close)
			client := &AgentManagerRunContext{BaseURL: authority.URL}
			ctx := WithBrowserAgentCredentials(t.Context(), "fixture-token", "fixture-grant")
			policy, err := client.resolveBrowserTarget(ctx, targetID)
			if !tc.valid {
				require.ErrorIs(t, err, sessionpermission.ErrDenied)
				return
			}
			require.NoError(t, err)
			require.Equal(t, start, policy.InvocationStartedAt)
		})
	}
}

func TestNativeBrowserAssignmentStatusAuthenticatesPriorAssignmentWithoutInputCredentials(t *testing.T) {
	binding := browsertargets.RunBinding{Owner: strings.Repeat("a", 64), TargetID: uuid.New(), RunID: uuid.New(),
		GrantReceipt: "synthetic-receipt", ExpiresAt: time.Now().UTC().Add(time.Minute), NativeOrigin: "https://example.test"}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		active bool
		err    error
	}{
		{name: "active", status: http.StatusOK, body: `{"active":true}`, active: true},
		{name: "inactive", status: http.StatusOK, body: `{"active":false}`},
		{name: "invalid receipt", status: http.StatusForbidden},
		{name: "malformed decision", status: http.StatusOK, body: `{}`, err: ErrAuthorizerRequired},
		{name: "unavailable", status: http.StatusServiceUnavailable, err: ErrAuthorizerRequired},
	} {
		t.Run(tc.name, func(t *testing.T) {
			authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, http.MethodPost, r.Method)
				assert.Equal(t, "/api/v1/browser/targets/native-status", r.URL.Path)
				assert.Empty(t, r.Header.Get(workspaceTargetCredentialHeader))
				assert.Empty(t, r.Header.Get("X-Agent-Identity-Token"))
				assert.Empty(t, r.Header.Get(browserGrantHeader))
				var input map[string]any
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&input))
				assert.Equal(t, map[string]any{"target_id": binding.TargetID.String(), "run_id": binding.RunID.String(),
					"owner_key": binding.Owner, "grant_receipt": binding.GrantReceipt, "expires_at": binding.ExpiresAt.Format(time.RFC3339Nano)}, input)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(authority.Close)
			client := &AgentManagerRunContext{BaseURL: authority.URL}
			active, err := client.nativeBrowserAssignmentActive(t.Context(), binding)
			require.ErrorIs(t, err, tc.err)
			require.Equal(t, tc.active, active)
		})
	}
}

// The CLI and Chromium are real. An isolated Agent Manager authority fixture
// supplies active run policy and injects terminal and invalid grant decisions.
func TestWorkspaceAgentUsesOrdinaryBrowserCLI(t *testing.T) { // [REQ:DVC-P0-020]
	cli := os.Getenv("DEVICE_CONTROL_WORKSPACE_AGENT_TEST_CLI")
	if cli == "" {
		t.Skip("requires a Device Control CLI build")
	}
	client := drivertest.Isolated(t)
	manager := session.NewManagerWithClient(client)
	root := t.TempDir()
	// Use a private broker socket and never inspect or replace the host's real
	// native workspace authority during this isolated Chromium test.
	brokerDir, err := os.MkdirTemp("/tmp", "dc-aquila-")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.RemoveAll(brokerDir) })
	socketDir := filepath.Join(brokerDir, "vrooli-agent-manager-"+strconv.Itoa(os.Getuid()))
	require.NoError(t, os.Mkdir(socketDir, 0o700))
	fixtureVariant := "device-control-fixture-" + uuid.NewString()
	t.Setenv("VROOLI_VARIANT", fixtureVariant)
	listener, err := net.Listen("unix", filepath.Join(socketDir, "identity.sock"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = listener.Close() })
	nativeListener, err := net.Listen("unix", cliutil.WorkspaceTargetCredentialSocket())
	require.NoError(t, err)
	t.Cleanup(func() { _ = nativeListener.Close() })
	const nativeToken = "aquila-native-target:v1:synthetic-browser-token"
	const nativeGrant = "aquila-native-target-grant:v1:synthetic-browser-grant"
	var nativeAssignment atomic.Pointer[uuid.UUID]
	credentialBroker := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/credential" {
			// The ordinary health preflight receives only the existing inherited
			// identity, if any. Native authority is resolved separately below.
			w.WriteHeader(http.StatusNoContent)
			return
		}
		assignment := nativeAssignment.Load()
		if r.Method == http.MethodGet && r.URL.Path == "/native-target-credential" && r.URL.Query().Get("kind") == "browser" &&
			assignment != nil && r.URL.Query().Get("target") == assignment.String() {
			_ = json.NewEncoder(w).Encode(map[string]string{"token": nativeToken, "grant_receipt": nativeGrant})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"native_target_not_enrolled"}`)
	})}
	go func() { _ = credentialBroker.Serve(listener) }()
	go func() { _ = credentialBroker.Serve(nativeListener) }()
	t.Cleanup(func() { _ = credentialBroker.Close() })

	profileConfig := profiles.FileRepositoryConfig{Authority: testutil.ProfileCredentialAuthority}
	runtime := browsertargets.NewWithProfileRepositoryConfig(root, manager, logrus.New(), profileConfig)
	done := make(chan struct{})
	maintenance, cancel := context.WithCancel(t.Context())
	go func() {
		defer close(done)
		runtime.Run(maintenance)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
		runtime.Flush(context.WithoutCancel(t.Context()))
	})

	var offOriginHits atomic.Int64
	offOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		offOriginHits.Add(1)
		_, _ = io.WriteString(w, "foreign document")
	}))
	defer offOrigin.Close()
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, offOrigin.URL, http.StatusFound)
		case "/iframe":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = fmt.Fprintf(w, `<title>Human page</title><iframe src="%s"></iframe>`, offOrigin.URL)
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<!doctype html><title>Workspace fixture</title><button id="continue"
				onclick="localStorage.setItem('progress','yes'); document.title='Agent continued'">Continue</button>
                <label>Message<textarea id="draft" oninput="document.title=this.value==='Draft only'?'Draft verified':'Unexpected input'"></textarea></label>
                <div role="textbox" contenteditable="true" aria-label="Reply" oninput="document.title=this.textContent==='Draft only'?'Reply verified':'Unexpected input'"><p><br></p></div>
				<script>if (localStorage.getItem('progress')) document.title='Agent continued';</script>
				<div data-redact="true" style="position:fixed;left:300px;top:10px;width:140px;height:80px;background:#ff0000">Synthetic secret</div>`)
		}
	}))
	defer fixture.Close()
	owner := strings.Repeat("a", 64)
	firstRun, secondRun, nativeRun := uuid.New(), uuid.New(), uuid.New()
	started := time.Now().UTC().Add(-2 * time.Second)
	nextInvocation := started.Add(time.Second)
	deadline := started.Add(2 * time.Minute)
	binding := func(target, run uuid.UUID, grant string) browsertargets.RunBinding {
		return browsertargets.RunBinding{
			Owner: owner, TargetID: target, RunID: run, GrantReceipt: grant,
			InvocationStartedAt: started, ExpiresAt: deadline,
		}
	}
	var superseded atomic.Bool
	var terminal atomic.Bool
	var nativeRevoked atomic.Bool
	var decisions atomic.Int64
	authority := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decisions.Add(1)
		if r.URL.Path != "/api/v1/browser/targets/authorize" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var request struct {
			TargetID uuid.UUID `json:"target_id"`
		}
		if json.NewDecoder(r.Body).Decode(&request) != nil || request.TargetID == uuid.Nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var run uuid.UUID
		var grant string
		invocation := started
		switch r.Header.Get("X-Agent-Identity-Token") {
		case "fixture-first-token":
			run, grant = firstRun, "fixture-first-grant"
			if superseded.Load() {
				invocation = nextInvocation
			}
			if terminal.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		case "fixture-second-token":
			run, grant = secondRun, "fixture-second-grant"
		}
		isNative := r.Header.Get(workspaceTargetCredentialHeader) != ""
		if isNative {
			assignment := nativeAssignment.Load()
			if assignment == nil || request.TargetID != *assignment || nativeRevoked.Load() ||
				r.Header.Get(workspaceTargetCredentialHeader) != nativeToken || r.Header.Get("X-Agent-Identity-Token") != "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			run, grant = nativeRun, nativeGrant
		}
		if run == uuid.Nil || r.Header.Get(browserGrantHeader) != grant {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"target_id": request.TargetID, "run_id": run, "owner_key": owner, "grant_receipt": grant,
			"profile_id": "fixture-grant-profile", "allowed_origins": []string{fixture.URL}, "view": true,
			"max_actions": 23, "max_bytes": 4 << 20, "invocation_started_at": invocation, "expires_at": deadline, "native": isNative,
		})
	}))
	defer authority.Close()

	callerID := "run:" + firstRun.String()
	const legacyOrigin = "https://ordinary-browser.invalid"
	legacyProfile := sessionpermission.Profile{
		ID: "fixture-grant-profile", ProfileMode: "fresh", View: true, Control: true,
		Effect: sessionpermission.EffectAct, Approval: sessionpermission.ApprovalNone,
		URLAllow: []string{legacyOrigin + "/*"}, MaxDuration: 2 * time.Minute, MaxActions: 23, MaxBytes: 4 << 20,
	}
	legacyPolicy, err := sessionpermission.New(legacyProfile, nil)
	require.NoError(t, err)
	broker, err := NewBroker(manager, bridgeProfileResolver{profile: legacyProfile, authorizer: legacyPolicy}, &bridgeOpenRecorder{}, bridgeCaller(callerID))
	require.NoError(t, err)
	broker.SetTrustedOpenContextResolver(fixedOpenContext(TrustedBrowserOpenContext{
		CallerID: callerID, RunID: firstRun.String(), GrantReceipt: "fixture-first-grant", IdentityToken: "fixture-first-token",
		PermissionRef: legacyProfile.ID,
	}))
	broker.SetCapabilityReporter(staticCapabilityReporter{{
		Backend: sessionpermission.BackendManaged, Qualified: true, EvidenceID: "fixture-managed",
		Capabilities: requiredCapabilities(legacyProfile, string(sessionpermission.BackendManaged)),
	}})
	runAuthority := &AgentManagerRunContext{BaseURL: authority.URL}
	broker.SetManagedTargets(runtime, runAuthority)
	router := chi.NewRouter()
	for _, path := range []string{"/health", "/api/v1/health"} {
		router.Get(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"status":"healthy"}`)
		})
	}
	router.Route("/api/v1/browser", func(routes chi.Router) {
		(&HTTPHandler{Broker: broker}).RegisterRoutes(routes)
		browsertargets.Register(routes, runtime, workspaceHistoryGateway{})
	})
	api := httptest.NewServer(router)
	defer api.Close()

	call := func(token, grant string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), cli, append([]string{"browser"}, args...)...)
		cmd.Env = []string{"HOME=" + root, "PATH=" + os.Getenv("PATH"), "DEVICE_CONTROL_API_BASE_URL=" + api.URL, "VROOLI_CLI_CONFIG_DIR=" + root,
			"VROOLI_AGENT_IDENTITY_TOKEN=" + token, "VROOLI_BROWSER_GRANT_RECEIPT=" + grant,
			"TMPDIR=" + brokerDir, "VROOLI_VARIANT=" + fixtureVariant}
		return cmd.CombinedOutput()
	}
	first := func(args ...string) ([]byte, error) {
		return call("fixture-first-token", "fixture-first-grant", args...)
	}
	second := func(args ...string) ([]byte, error) {
		return call("fixture-second-token", "fixture-second-grant", args...)
	}
	parseSession := func(output []byte, err error) string {
		t.Helper()
		require.NoError(t, err, "%s", output)
		var response SessionInfo
		require.NoError(t, json.Unmarshal(output, &response), "%s", output)
		require.True(t, strings.HasPrefix(response.SessionID, workspaceHandlePrefix))
		return response.SessionID
	}
	writeTask := func(file string, body map[string]string) string {
		t.Helper()
		path := filepath.Join(root, file)
		data, err := json.Marshal(body)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(path, data, 0o600))
		return path
	}
	observe := func(call func(...string) ([]byte, error), sessionID, title string) {
		t.Helper()
		output, err := call("observe", "--session", sessionID)
		require.NoError(t, err, "%s", output)
		var observed Observation
		require.NoError(t, json.Unmarshal(output, &observed), "%s", output)
		require.Equal(t, title, observed.Title)
		require.Equal(t, sessionID, observed.SessionID)
		require.Greater(t, len(observed.Screenshot.Data), 100)
	}

	requireAction := func(output []byte, err error) {
		t.Helper()
		require.NoError(t, err, "%s", output)
		var action ActionResult
		require.NoError(t, json.Unmarshal(output, &action))
		require.True(t, action.Outcome.Success, "%s", output)
	}

	ctx := t.Context()
	target, err := runtime.OpenDefault(ctx, owner)
	require.NoError(t, err)
	historyPath := "/api/v1/browser/targets/" + target.ID.String() + "/history"
	readHistory := func(path, gateway, owner string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, historyPath+path, nil)
		if gateway != "" {
			request.Header.Set("Authorization", "Bearer "+gateway)
		}
		request.Header.Set(browsertargets.OwnerHeader, owner)
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		return response
	}
	expectCheckpoint := func(run uuid.UUID, action string) browsertargets.HistoryCheckpoint {
		t.Helper()
		var found browsertargets.HistoryCheckpoint
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			response := readHistory("", "web-console", owner)
			require.Equal(c, http.StatusOK, response.Code, response.Body.String())
			var history struct {
				Checkpoints []browsertargets.HistoryCheckpoint `json:"checkpoints"`
			}
			require.NoError(c, json.Unmarshal(response.Body.Bytes(), &history))
			for _, entry := range history.Checkpoints {
				if entry.AgentRunID == run && entry.Action == action && entry.Availability == "available" {
					found = entry
				}
			}
			require.NotEqual(c, uuid.Nil, found.ID)
		}, 5*time.Second, 50*time.Millisecond)
		return found
	}
	other, err := runtime.Create(ctx, owner, "Other browser", "")
	require.NoError(t, err)
	human, err := runtime.Claim(ctx, owner, target.ID, "")
	require.NoError(t, err)
	_, err = runtime.Navigate(ctx, owner, target.ID, human.LeaseID, fixture.URL+"/iframe")
	require.NoError(t, err)
	require.Eventually(t, func() bool { return offOriginHits.Load() > 0 }, time.Second, 20*time.Millisecond)
	humanForeignHits := offOriginHits.Load()
	firstBinding := binding(target.ID, firstRun, "fixture-first-grant")
	turn, err := runtime.Share(ctx, firstBinding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	_, err = first("attach", "--session", other.ID.String())
	require.Error(t, err, "wrong target")
	_, err = second("attach", "--session", target.ID.String())
	require.Error(t, err, "wrong run")
	_, err = call("fixture-first-token", "wrong-grant", "attach", "--session", target.ID.String())
	require.Error(t, err, "wrong grant")
	handle := parseSession(first("attach", "--session", target.ID.String()))
	_, err = broker.Open(ctx, OpenRequest{StartURL: legacyOrigin})
	require.ErrorContains(t, err, "this run grant already uses another browser session mode")
	_, err = first("observe", "--session", handle)
	require.Error(t, err, "inherited off-origin iframe must not be observable")

	navigate := writeTask("navigate.json", map[string]string{"operation": "navigate", "url": fixture.URL})
	output, err := first("task", "--session", handle, "--request-file", navigate)
	requireAction(output, err)
	observe(first, handle, "Workspace fixture")
	output, err = first("task", "--session", handle, "--request-file", writeTask("read.json", map[string]string{"operation": "read"}))
	require.NoError(t, err, "%s", output)
	require.Contains(t, string(output), "Continue")
	for _, editor := range []struct{ field, title string }{{"Message", "Draft verified"}, {"Reply", "Reply verified"}} {
		for _, operation := range []string{"focus_field", "dictate"} {
			body := map[string]string{"operation": operation, "field": editor.field, "origin": fixture.URL}
			if operation == "dictate" {
				body["value"] = "Draft only"
			}
			data, taskErr := first("task", "--session", handle, "--request-file", writeTask(editor.field+operation+".json", body))
			require.NoError(t, taskErr, "%s", data)
			var receipt fieldReceipt
			require.NoError(t, json.Unmarshal(data, &receipt))
			require.True(t, receipt.Success, "%s", data)
			require.Equal(t, operation, receipt.Operation)
			require.NotContains(t, string(data), "Draft only")
		}
		observe(first, handle, editor.title)
	}
	actFile := filepath.Join(root, "click.json")
	require.NoError(t, os.WriteFile(actFile, []byte(`{"instruction":{"action":{"type":"ACTION_TYPE_CLICK","click":{"selector":"#continue"}}}}`), 0o600))
	output, err = first("act", "--session", handle, "--request-file", actFile)
	requireAction(output, err)
	observe(first, handle, "Agent continued")
	firstCheckpoint := expectCheckpoint(firstRun, "click")
	require.Equal(t, turn.ControlID, firstCheckpoint.ControlID)
	imagePath := "/" + firstCheckpoint.ID.String()
	image := readHistory(imagePath, "web-console", owner)
	require.Equal(t, http.StatusOK, image.Code)
	require.Equal(t, "no-store", image.Header().Get("Cache-Control"))
	require.Equal(t, "image/jpeg", image.Header().Get("Content-Type"))
	decoded, err := jpeg.Decode(bytes.NewReader(image.Body.Bytes()))
	require.NoError(t, err)
	maskedPixels, redPixels := 0, 0
	bounds := decoded.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y += 4 {
		for x := bounds.Min.X; x < bounds.Max.X; x += 4 {
			r, g, b, _ := decoded.At(x, y).RGBA()
			if r >= 0x2200 && r <= 0x2600 && r == g && g == b {
				maskedPixels++
			}
			if r > 0xC000 && g < 0x3000 && b < 0x3000 {
				redPixels++
			}
		}
	}
	require.Greater(t, maskedPixels, 100, "the capture must include the filled mask")
	require.Zero(t, redPixels, "the sensitive fixture region must be masked")
	require.Equal(t, http.StatusUnauthorized, readHistory(imagePath, "", owner).Code)
	require.Equal(t, http.StatusForbidden, readHistory(imagePath, "other-scenario", owner).Code)
	require.Equal(t, http.StatusNotFound, readHistory(imagePath, "web-console", strings.Repeat("b", 64)).Code)
	rawActionFile := filepath.Join(root, "raw.json")
	require.NoError(t, os.WriteFile(rawActionFile, []byte(`{"instruction":{"action":{"type":"ACTION_TYPE_EVALUATE","evaluate":{"script":"document.title='Unexpected'"}}}}`), 0o600))
	_, err = first("act", "--session", handle, "--request-file", rawActionFile)
	require.Error(t, err, "workspace tools reject arbitrary script")
	_, err = first("task", "--session", handle, "--request-file", writeTask("disallowed.json", map[string]string{"operation": "navigate", "url": offOrigin.URL}))
	require.Error(t, err, "same host on another port is a different origin")
	output, err = first("task", "--session", handle, "--request-file", writeTask("redirect.json", map[string]string{"operation": "navigate", "url": fixture.URL + "/redirect"}))
	require.Error(t, err, "a rejected redirect must fail the CLI operation")
	require.Contains(t, string(output), "BROWSER_ACTION_FAILED")
	require.Equal(t, humanForeignHits, offOriginHits.Load(), "denied redirect must not reach foreign origin")
	output, err = first("task", "--session", handle, "--request-file", navigate)
	requireAction(output, err)
	observe(first, handle, "Agent continued")

	human, err = runtime.TakeControl(ctx, owner, target.ID, turn.ControlID)
	require.NoError(t, err)
	_, err = first("observe", "--session", handle)
	require.Error(t, err, "human owns the current turn")
	returned, err := runtime.ReturnToAgent(ctx, firstBinding, human.LeaseID, human.ControlID)
	require.NoError(t, err)
	_, err = first("observe", "--session", handle)
	require.Error(t, err, "old handle cannot cross the control epoch")
	handle = parseSession(first("attach", "--session", target.ID.String()))
	observe(first, handle, "Agent continued")
	superseded.Store(true)
	_, err = first("observe", "--session", handle)
	require.Error(t, err, "new invocation cannot observe through the old handle")
	_, err = first("act", "--session", handle, "--request-file", actFile)
	require.Error(t, err, "new invocation cannot act through the old handle")
	_, err = first("attach", "--session", target.ID.String())
	require.Error(t, err, "new invocation requires a fresh assignment")
	waitForIdle := func(reason string) browsertargets.Target {
		t.Helper()
		var idle browsertargets.Target
		require.Eventually(t, func() bool {
			targets, err := runtime.List(owner)
			if err != nil {
				return false
			}
			for _, candidate := range targets {
				if candidate.ID == returned.ID && candidate.Driver == "idle" {
					idle = candidate
					return true
				}
			}
			return false
		}, 2*time.Second, 25*time.Millisecond, reason)
		return idle
	}
	idle := waitForIdle("a superseded invocation must yield without waiting for the next browser checkpoint")
	newBinding := firstBinding
	newBinding.InvocationStartedAt = nextInvocation
	_, err = runtime.Share(ctx, newBinding, "", idle.ControlID)
	require.NoError(t, err)
	_, err = first("observe", "--session", handle)
	require.Error(t, err, "prior handle cannot cross a fresh invocation assignment")
	handle = parseSession(first("attach", "--session", target.ID.String()))
	observe(first, handle, "Agent continued")
	terminal.Store(true)
	beforeRevokedCall := decisions.Load()
	_, err = first("observe", "--session", handle)
	require.Error(t, err, "terminal run is rejected")
	require.Greater(t, decisions.Load(), beforeRevokedCall)
	idle = waitForIdle("a terminal run must yield without waiting for the next browser checkpoint")

	_, err = runtime.Share(ctx, binding(target.ID, secondRun, "fixture-second-grant"), "", idle.ControlID)
	require.NoError(t, err)
	handle = parseSession(second("attach", "--session", target.ID.String()))
	observe(second, handle, "Agent continued")
	expectCheckpoint(secondRun, "attached")
	output, err = second("act", "--session", handle, "--request-file", actFile)
	requireAction(output, err)
	secondCheckpoint := expectCheckpoint(secondRun, "click")
	require.True(t, secondCheckpoint.CapturedAt.After(firstCheckpoint.CapturedAt))

	// Restart the Device Control owner while Chromium keeps the prior browser lease.
	// The old agent scope cannot keep control or strand the reused browser.
	cancel()
	<-done
	runtime = browsertargets.NewWithProfileRepositoryConfig(root, session.NewManagerWithClient(client), logrus.New(), profileConfig)
	broker.SetManagedTargets(runtime, runAuthority)
	offlineHistory, err := runtime.History(owner, target.ID)
	require.NoError(t, err)
	require.Contains(t, offlineHistory, firstCheckpoint)
	require.Contains(t, offlineHistory, secondCheckpoint)
	offlineImage, err := runtime.HistoryImage(owner, target.ID, firstCheckpoint.ID)
	require.NoError(t, err)
	require.Equal(t, image.Body.Bytes(), offlineImage)
	reopened, err := runtime.OpenDefault(ctx, owner)
	require.NoError(t, err)
	require.Equal(t, target.ID, reopened.ID)
	require.Equal(t, "idle", reopened.Driver)
	_, err = second("observe", "--session", handle)
	require.Error(t, err, "old handle cannot cross owner restart")
	_, err = runtime.Share(ctx, binding(target.ID, secondRun, "fixture-second-grant"), "", reopened.ControlID)
	require.NoError(t, err)
	handle = parseSession(second("attach", "--session", target.ID.String()))
	observe(second, handle, "Agent continued")
	output, err = second("task", "--session", handle, "--request-file", navigate)
	requireAction(output, err)
	output, err = second("close", "--session", handle)
	require.NoError(t, err, "%s", output)
	human, err = runtime.Claim(ctx, owner, target.ID, "")
	require.NoError(t, err)
	require.Equal(t, "human", human.Driver)

	t.Run("native credential follows the exact target and control epoch", func(t *testing.T) {
		native := func(args ...string) ([]byte, error) { return call("", "", args...) }
		nativeAssignment.Store(&target.ID)
		active := binding(target.ID, nativeRun, nativeGrant)
		active.NativeOrigin = fixture.URL
		agent, err := runtime.Share(ctx, active, human.LeaseID, human.ControlID)
		require.NoError(t, err)
		_, err = native("attach", "--session", other.ID.String())
		require.Error(t, err, "wrong target is unavailable")
		direct := func(path, grant string) int {
			t.Helper()
			request := httptest.NewRequest(http.MethodPost, "/api/v1/browser/"+path, strings.NewReader(`{}`))
			request.Header.Set(workspaceTargetCredentialHeader, nativeToken)
			request.Header.Set(browserGrantHeader, grant)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			require.NotContains(t, response.Body.String(), nativeToken)
			require.NotContains(t, response.Body.String(), nativeGrant)
			return response.Code
		}
		require.Equal(t, http.StatusForbidden, direct("workspace-targets/"+other.ID.String()+"/attach", nativeGrant))
		require.Equal(t, http.StatusForbidden, direct("workspace-targets/"+target.ID.String()+"/attach", "wrong-grant"))
		require.Equal(t, http.StatusUnauthorized, direct("sessions/"+target.ID.String()+"/attach", nativeGrant))
		attached, err := native("attach", "--session", target.ID.String())
		handle := parseSession(attached, err)
		require.NotContains(t, string(attached), "observe.accessibility-tree")
		require.NotContains(t, string(attached), nativeToken)
		require.NotContains(t, string(attached), nativeGrant)
		observe(native, handle, "Agent continued")
		output, err := native("act", "--session", handle, "--request-file", actFile)
		requireAction(output, err)
		checkpoint := expectCheckpoint(nativeRun, "click")
		outside := filepath.Join(root, "off-origin.json")
		navAction := fmt.Sprintf(`{"instruction":{"action":{"type":"ACTION_TYPE_NAVIGATE","navigate":{"url":%q}}}}`, offOrigin.URL)
		require.NoError(t, os.WriteFile(outside, []byte(navAction), 0o600))
		_, err = native("act", "--session", handle, "--request-file", outside)
		require.Error(t, err, "native act cannot navigate to a second origin")
		require.Equal(t, humanForeignHits, offOriginHits.Load())
		human, err := runtime.TakeControl(ctx, owner, target.ID, agent.ControlID)
		require.NoError(t, err)
		_, err = native("observe", "--session", handle)
		require.Error(t, err, "human takeover invalidates the old handle")
		_, err = runtime.ReturnToAgent(ctx, active, human.LeaseID, human.ControlID)
		require.NoError(t, err)
		freshHandle := parseSession(native("attach", "--session", target.ID.String()))
		require.NotEqual(t, handle, freshHandle)
		_, err = native("observe", "--session", handle)
		require.Error(t, err, "returned assignment requires the fresh handle")
		nativeRevoked.Store(true)
		_, err = native("observe", "--session", freshHandle)
		require.Error(t, err, "provider rechecks revocation even if the broker issues a stale credential")
		// This runtime has no maintenance loop after the simulated restart.
		// A confirmed revocation must fence and release the actual browser,
		// even if the credential starts validating again later.
		targets, err := runtime.List(owner)
		require.NoError(t, err)
		var released bool
		for _, current := range targets {
			if current.ID == target.ID {
				released = current.Driver == "idle"
			}
		}
		require.True(t, released, "native revocation must release held input immediately")
		nativeRevoked.Store(false)
		_, err = native("close", "--session", freshHandle)
		require.Error(t, err, "a revoked handle cannot regain authority")
		replacement, err := runtime.Claim(ctx, owner, target.ID, "")
		require.NoError(t, err)
		require.Equal(t, "human", replacement.Driver)
		retained, err := runtime.History(owner, target.ID)
		require.NoError(t, err)
		require.Contains(t, retained, checkpoint)
		_, err = native("observe", "--session", freshHandle)
		require.Error(t, err, "released handle is fenced")
	})
}
