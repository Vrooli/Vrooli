package ai_service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil"

	"connectrpc.com/connect"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai"
	aiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/ai/aiconnect"
	autocontracts "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	aihandlers "github.com/vrooli/vrooli/scenarios/device-control/api/browser/handlers/ai"
)

// newServiceForTest builds a service wired with the supplied mock automation
// runner. The runner is shared across screenshot/DOM/element analysis handlers
// so each RPC can choose its own canned outcome list.
func newServiceForTest(t *testing.T, runner aihandlers.AutomationRunner, promptClients ...testRolePromptClient) (aiconnect.AIServiceClient, *spyLinkPreview) {
	t.Helper()
	log := logrus.New()
	log.SetOutput(io.Discard)

	screenshot := aihandlers.NewScreenshotHandler(log, aihandlers.WithScreenshotRunner(runner))
	dom := aihandlers.NewDOMHandler(log, aihandlers.WithDOMRunner(runner))
	promptClient := testRolePromptClient{response: `{"suggestions":[]}`}
	if len(promptClients) > 0 {
		promptClient = promptClients[0]
	}
	elem := aihandlers.NewElementAnalysisHandler(log,
		aihandlers.WithElementRunner(runner),
		aihandlers.WithAIModelClient(promptClient),
	)
	mockAnalyzer := &fakeAnalyzer{suggestions: []aihandlers.ElementInfo{{Text: "Search", TagName: "BUTTON", Confidence: 0.9}}}
	aiAn := aihandlers.NewAIAnalysisHandler(log, dom,
		aihandlers.WithElementAnalyzer(mockAnalyzer),
		aihandlers.WithAIAnalysisTimeout(time.Second),
	)

	spy := &spyLinkPreview{}
	mount := Module(Deps{
		Screenshot:      screenshot,
		DOM:             dom,
		ElementAnalysis: elem,
		AIAnalysis:      aiAn,
		LinkPreview:     spy.Fetch,
		Logger:          log,
	})

	mux := http.NewServeMux()
	mux.Handle(mount.Path, mount.Handler)
	srv := testutil.StartHTTPServer(t, mux)
	t.Cleanup(srv.Close)
	return aiconnect.NewAIServiceClient(srv.Client(), srv.URL), spy
}

type spyLinkPreview struct {
	calls []string
	data  *LinkPreviewData
	found bool
	err   error
}

type testRolePromptClient struct {
	response string
	err      error
}

func (c testRolePromptClient) ExecutePromptWithRole(context.Context, string, string) (string, error) {
	return c.response, c.err
}

func (s *spyLinkPreview) Fetch(_ context.Context, u string) (*LinkPreviewData, bool, error) {
	s.calls = append(s.calls, u)
	return s.data, s.found, s.err
}

type fakeAnalyzer struct {
	suggestions []aihandlers.ElementInfo
	err         error
}

func (f *fakeAnalyzer) Analyze(_ context.Context, _, _ string) ([]aihandlers.ElementInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	return f.suggestions, nil
}

// serviceAutomationRunner is the small test double this package needs. Keeping
// it local avoids exposing the AI handler package's full test fake across the
// production package boundary.
type serviceAutomationRunner struct {
	Outcomes []autocontracts.StepOutcome
	Events   []autocontracts.EventEnvelope
	Err      error
	RunCalls []serviceAutomationRunCall
}

type serviceAutomationRunCall struct {
	ViewportWidth  int
	ViewportHeight int
}

func newServiceAutomationRunner() *serviceAutomationRunner {
	return &serviceAutomationRunner{Outcomes: []autocontracts.StepOutcome{{
		Success: true, StepIndex: 0, NodeID: "mock-step", StepType: "navigate",
	}}}
}

func (m *serviceAutomationRunner) Run(_ context.Context, viewportWidth, viewportHeight int, _ []autocontracts.CompiledInstruction) ([]autocontracts.StepOutcome, []autocontracts.EventEnvelope, error) {
	m.RunCalls = append(m.RunCalls, serviceAutomationRunCall{ViewportWidth: viewportWidth, ViewportHeight: viewportHeight})
	if m.Err != nil {
		return nil, nil, m.Err
	}
	return m.Outcomes, m.Events, nil
}

// =============================================================================
// TakePreviewScreenshot
// =============================================================================

func TestService_TakePreviewScreenshot_Happy(t *testing.T) {
	runner := newServiceAutomationRunner()
	runner.Outcomes = []autocontracts.StepOutcome{
		{Success: true, NodeID: "preview.navigate"},
		{
			Success:    true,
			NodeID:     "preview.screenshot",
			Screenshot: &autocontracts.Screenshot{Data: []byte{0x89, 0x50, 0x4E}},
			FinalURL:   "https://example.com/",
		},
	}
	client, _ := newServiceForTest(t, runner)

	resp, err := client.TakePreviewScreenshot(context.Background(), connect.NewRequest(&aiv1.TakePreviewScreenshotRequest{
		Url: "https://example.com",
	}))
	require.NoError(t, err)
	assert.Equal(t, []byte{0x89, 0x50, 0x4E}, resp.Msg.GetScreenshotPng())
	assert.Equal(t, "image/png", resp.Msg.GetContentType())
}

func TestService_TakePreviewScreenshot_Viewport390x844(t *testing.T) {
	runner := newServiceAutomationRunner()
	runner.Outcomes = []autocontracts.StepOutcome{
		{Success: true, NodeID: "preview.navigate"},
		{Success: true, NodeID: "preview.screenshot", Screenshot: &autocontracts.Screenshot{Data: []byte{1}}, FinalURL: "https://example.com/"},
	}
	client, _ := newServiceForTest(t, runner)
	resp, err := client.TakePreviewScreenshot(context.Background(), connect.NewRequest(&aiv1.TakePreviewScreenshotRequest{
		Url:      "https://example.com",
		Viewport: &aiv1.Viewport{Width: 390, Height: 844},
	}))
	require.NoError(t, err)
	assert.Equal(t, int32(390), resp.Msg.GetViewportWidth())
	assert.Equal(t, int32(844), resp.Msg.GetViewportHeight())
	require.Len(t, runner.RunCalls, 1)
	assert.Equal(t, 390, runner.RunCalls[0].ViewportWidth)
}

func TestService_TakePreviewScreenshot_RejectsEmptyURL(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())

	_, err := client.TakePreviewScreenshot(context.Background(), connect.NewRequest(&aiv1.TakePreviewScreenshotRequest{Url: ""}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// =============================================================================
// GetLinkPreview
// =============================================================================

func TestService_GetLinkPreview_Happy(t *testing.T) {
	client, spy := newServiceForTest(t, newServiceAutomationRunner())
	spy.data = &LinkPreviewData{Title: "Example", SiteName: "example.com"}
	spy.found = true

	resp, err := client.GetLinkPreview(context.Background(), connect.NewRequest(&aiv1.GetLinkPreviewRequest{
		Url: "https://example.com",
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.GetFound())
	assert.Equal(t, "Example", resp.Msg.GetTitle())
	assert.Equal(t, []string{"https://example.com"}, spy.calls)
}

func TestService_GetLinkPreview_RejectsInvalidScheme(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())

	_, err := client.GetLinkPreview(context.Background(), connect.NewRequest(&aiv1.GetLinkPreviewRequest{
		Url: "ftp://example.com",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// =============================================================================
// AnalyzeElements
// =============================================================================

func TestService_AnalyzeElements_RejectsEmptyURL(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())
	_, err := client.AnalyzeElements(context.Background(), connect.NewRequest(&aiv1.AnalyzeElementsRequest{Url: ""}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestService_AnalyzeElements_HappyPath(t *testing.T) {
	runner := analysisRunner()
	client, _ := newServiceForTest(t, runner)

	resp, err := client.AnalyzeElements(context.Background(), connect.NewRequest(&aiv1.AnalyzeElementsRequest{
		Url: "https://example.com",
	}))
	require.NoError(t, err)
	assert.True(t, resp.Msg.GetSuccess())
	require.Len(t, resp.Msg.GetElements(), 1)
	assert.Equal(t, "Login", resp.Msg.GetElements()[0].GetText())
	assert.Equal(t, "Login", resp.Msg.GetPageContext().GetTitle())
}

func TestService_AnalyzeElements_PreservesGatewayRefusal(t *testing.T) {
	runner := analysisRunner()
	rootOperationID := "aabbccddeeff00112233445566778899"
	gatewayError := connect.NewError(connect.CodeResourceExhausted, errors.New("credits unavailable"))
	gatewayError.Meta().Set("X-Vrooli-Root-Operation-ID", rootOperationID)
	client, _ := newServiceForTest(t, runner, testRolePromptClient{err: gatewayError})
	request := connect.NewRequest(&aiv1.AnalyzeElementsRequest{Url: "https://example.com"})
	request.Header().Set("Idempotency-Key", rootOperationID)
	_, err := client.AnalyzeElements(context.Background(), request)
	require.Error(t, err)
	require.Equal(t, connect.CodeResourceExhausted, connect.CodeOf(err))
	connectError, ok := err.(*connect.Error)
	require.True(t, ok)
	require.Equal(t, rootOperationID, connectError.Meta().Get("X-Vrooli-Root-Operation-ID"))
}

func analysisRunner() *serviceAutomationRunner {
	runner := newServiceAutomationRunner()
	runner.Outcomes = []autocontracts.StepOutcome{
		{Success: true, NodeID: "analysis.navigate"},
		{Success: true, NodeID: "analysis.wait"},
		{Success: true, NodeID: "analysis.evaluate", ExtractedData: map[string]any{"result": map[string]any{
			"elements": []any{map[string]any{
				"text": "Login", "tagName": "BUTTON", "type": "button",
				"selectors":   []any{map[string]any{"selector": "#login", "type": "id", "robustness": 0.9}},
				"boundingBox": map[string]any{"x": 1.0, "y": 2.0, "width": 100.0, "height": 40.0},
				"confidence":  0.85, "category": "authentication", "attributes": map[string]any{},
			}},
			"pageContext": map[string]any{"title": "Login", "url": "https://example.com"},
		}}},
		{Success: true, NodeID: "analysis.screenshot", Screenshot: &autocontracts.Screenshot{Data: []byte{0x01, 0x02}, MediaType: "image/png"}},
	}
	return runner
}

// =============================================================================
// GetElementAtCoordinate
// =============================================================================

func TestService_GetElementAtCoordinate_RejectsNegative(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())
	_, err := client.GetElementAtCoordinate(context.Background(), connect.NewRequest(&aiv1.GetElementAtCoordinateRequest{
		Url: "https://example.com",
		X:   -1, Y: 0,
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

func TestService_GetElementAtCoordinate_RejectsEmptyURL(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())
	_, err := client.GetElementAtCoordinate(context.Background(), connect.NewRequest(&aiv1.GetElementAtCoordinateRequest{Url: ""}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// =============================================================================
// AIAnalyzeElements
// =============================================================================

func TestService_AIAnalyzeElements_Happy(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())
	resp, err := client.AIAnalyzeElements(context.Background(), connect.NewRequest(&aiv1.AIAnalyzeElementsRequest{
		Url:    "https://example.com",
		Intent: "find the search button",
	}))
	require.NoError(t, err)
	require.Len(t, resp.Msg.GetSuggestions(), 1)
	assert.Equal(t, "Search", resp.Msg.GetSuggestions()[0].GetText())
}

func TestService_AIAnalyzeElements_RejectsEmptyIntent(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())
	_, err := client.AIAnalyzeElements(context.Background(), connect.NewRequest(&aiv1.AIAnalyzeElementsRequest{
		Url: "https://example.com", Intent: "",
	}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// =============================================================================
// GetDOMTree
// =============================================================================

func TestService_GetDOMTree_Happy(t *testing.T) {
	runner := newServiceAutomationRunner()
	runner.Outcomes = []autocontracts.StepOutcome{
		{Success: true, NodeID: "dom.navigate"},
		{Success: true, NodeID: "dom.wait"},
		{
			Success: true,
			NodeID:  "dom.extract",
			ExtractedData: map[string]any{
				"result": map[string]any{"tagName": "BODY", "id": "root"},
			},
		},
	}
	client, _ := newServiceForTest(t, runner)

	resp, err := client.GetDOMTree(context.Background(), connect.NewRequest(&aiv1.GetDOMTreeRequest{
		Url: "https://example.com",
	}))
	require.NoError(t, err)
	require.NotNil(t, resp.Msg.GetTree())
	fields := resp.Msg.GetTree().AsMap()
	assert.Equal(t, "BODY", fields["tagName"])
}

func TestService_GetDOMTree_RejectsEmptyURL(t *testing.T) {
	client, _ := newServiceForTest(t, newServiceAutomationRunner())
	_, err := client.GetDOMTree(context.Background(), connect.NewRequest(&aiv1.GetDOMTreeRequest{Url: ""}))
	require.Error(t, err)
	assert.Equal(t, connect.CodeInvalidArgument, connect.CodeOf(err))
}

// Compile-time guard that the unused errors var doesn't escape.
var _ = errors.New
