package uiruntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
)

type fakeVisionRunClient struct {
	request  *inferencev1.RunRequest
	response *inferencev1.RunResponse
	err      error
	calls    int
}

func (f *fakeVisionRunClient) Run(_ context.Context, req *connect.Request[inferencev1.RunRequest]) (*connect.Response[inferencev1.RunResponse], error) {
	f.calls++
	f.request = req.Msg
	if f.err != nil {
		return nil, f.err
	}
	return connect.NewResponse(f.response), nil
}

func TestVisionRunCircuitSkipsRemainingPagesAfterProviderFailure(t *testing.T) {
	client := &fakeVisionRunClient{err: errors.New("offline")}
	judge := newGatewayVisionJudge(func(context.Context) (visionRunClient, error) { return client, nil })
	ctx := withVisionRunCircuit(context.Background())
	first := judge.Check(ctx, []byte{1}, 100, 100, "http://sample/first", "phone", "", "")
	second := judge.Check(ctx, []byte{1}, 100, 100, "http://sample/second", "phone", "", "")
	if len(first) != 1 || !strings.Contains(first[0].Message, "remaining page requests were skipped") {
		t.Fatalf("first failure should explain run-level skip: %+v", first)
	}
	if len(second) != 0 || client.calls != 1 {
		t.Fatalf("open circuit should skip follow-up requests; findings=%+v calls=%d", second, client.calls)
	}
	// A later invocation has a fresh circuit and can retry after capacity changes.
	judge.Check(withVisionRunCircuit(context.Background()), []byte{1}, 100, 100, "http://sample/next-run", "phone", "", "")
	if client.calls != 2 {
		t.Fatalf("new invocation should retry provider; calls=%d", client.calls)
	}
}

func TestVisionJudgeUsesLocalImageRouteAndReturnsConfidentFinding(t *testing.T) {
	client := &fakeVisionRunClient{response: &inferencev1.RunResponse{
		ValueJson: `{"findings":[{"category":"visual polish","description":"The page is uneven.","recommendation":"Align the section spacing with the dominant page rhythm.","confidence":0.71,"severity":"warning"},{"category":"touch target","description":"The main action is visibly too small for comfortable tapping.","recommendation":"Increase the primary control's touch area while retaining the surrounding layout.","confidence":0.99,"severity":"error"}]}`,
		Provider:  "ollama", Model: "local-vision-model",
		Validated: true,
	}}
	judge := newGatewayVisionJudge(func(context.Context) (visionRunClient, error) { return client, nil })
	layout := `{"viewport":{"width":390,"height":844},"elements":[{"tag":"h1","role":"heading","fontSize":96,"rect":{"x":12,"y":8,"width":366,"height":112}},{"tag":"h2","role":"heading","fontSize":24,"rect":{"x":12,"y":150,"width":366,"height":30}}]}`
	findings := judge.Check(context.Background(), []byte{1, 2, 3}, 390, 844, "http://sample/private?session=secret", "phone", "http://localhost:1234/screenshots/1.png?token=secret", layout)
	if len(findings) != 2 || findings[0].Code != "vision_ux_touch_target" || findings[1].Code != "vision_ux_visual_polish" {
		t.Fatalf("unexpected findings: %+v", findings)
	}
	if client.request.GetProfile() != sharedv1.Profile_PROFILE_LOCAL_ONLY || client.request.GetRole() != "ux.visual-critique" {
		t.Fatalf("vision must use local-only gateway role; request=%+v", client.request)
	}
	for _, expected := range []string{"ui-health.ux-critic.v2", "clipped, cut off", "obscured by fixed or sticky navigation", "pushes useful content out of view"} {
		if !strings.Contains(client.request.GetInstruction(), expected) {
			t.Errorf("critic instruction must include %q", expected)
		}
	}
	for _, expected := range []string{"h1 96px at (12,8)", "h2 24px at (12,150)", "only to guide closer visual inspection"} {
		if !strings.Contains(client.request.GetInstruction(), expected) {
			t.Errorf("critic instruction must include measured layout fact %q", expected)
		}
	}
	if client.request.GetMaxOutputTokens() != visionCriticMaxOutputTokens {
		t.Fatalf("vision output cap = %d, want %d", client.request.GetMaxOutputTokens(), visionCriticMaxOutputTokens)
	}
	if client.request.GetPrivacyClass() != sharedv1.PrivacyClass_PRIVACY_CLASS_CONFIDENTIAL || client.request.GetPrivacyProvenance() != visionPrivacyProvenance {
		t.Fatalf("wrong privacy contract: %s from %q", client.request.GetPrivacyClass(), client.request.GetPrivacyProvenance())
	}
	if len(client.request.GetAttachments()) != 1 || len(client.request.GetAttachments()[0].GetInlineBytes()) != 3 {
		t.Fatalf("screenshot bytes were not attached: %+v", client.request.GetAttachments())
	}
	if findings[0].Location == "http://sample/" || findings[0].Severity != "warning" || findings[1].Severity != "warning" {
		t.Fatalf("critic findings must carry screenshot evidence and remain advisory even at high confidence: %+v", findings)
	}
	if findings[0].Suggestion == "" || len(findings[0].Evidence) != 1 {
		t.Fatalf("critic result needs an actionable screenshot-backed evidence record: %+v", findings[0])
	}
	var payload map[string]any
	if err := json.Unmarshal(findings[0].Evidence[0].Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["rank"] != float64(1) {
		t.Fatalf("highest-confidence finding must receive first page rank: %#v", payload)
	}
	if payload["route"] != "/private" || payload["viewport"] != "phone (390x844)" || payload["screenshotRef"] != "http://localhost:1234/screenshots/1.png" {
		t.Fatalf("UX evidence must retain viewport/route and strip query secrets: %#v", payload)
	}
	if payload["criticRole"] != visionCriticRole || payload["criticProfile"] != "local-only" || payload["promptVersion"] != visionCriticPromptVersion || payload["minimumConfidence"] != visionMinimumConfidence || payload["provider"] != "ollama" || payload["model"] != "local-vision-model" {
		t.Fatalf("UX evidence must retain evaluator provenance: %#v", payload)
	}
	if _, hasBytes := payload["screenshotBytes"]; hasBytes {
		t.Fatal("screenshot bytes must not be copied into assessment payload")
	}
	var secondPayload map[string]any
	if err := json.Unmarshal(findings[1].Evidence[0].Payload, &secondPayload); err != nil {
		t.Fatal(err)
	}
	if secondPayload["rank"] != float64(2) {
		t.Fatalf("lower-confidence finding must follow the first rank: %#v", secondPayload)
	}
}

func TestLayoutFactsInstructionIncludesOnlyVisibleViewportHeadings(t *testing.T) {
	layout := `{"elements":[{"tag":"h1","fontSize":28,"display":"inline","opacity":1,"visibility":"visible","rect":{"x":-5,"y":8,"width":40,"height":30},"text":"visible heading text must not be copied"},{"tag":"h2","fontSize":96,"visibility":"hidden","rect":{"x":10,"y":20,"width":200,"height":110}},{"tag":"h3","fontSize":96,"opacity":0,"rect":{"x":10,"y":20,"width":200,"height":110}},{"tag":"h4","fontSize":96,"rect":{"x":10,"y":900,"width":200,"height":110}},{"tag":"h5","fontSize":96,"display":"none","rect":{"x":10,"y":20,"width":200,"height":110}}]}`
	facts := layoutFactsInstruction(layout, 390, 844)
	if !strings.Contains(facts, "h1 28px at (-5,8)") {
		t.Fatalf("visible inline heading should be included: %s", facts)
	}
	for _, excluded := range []string{"h2 96px", "h3 96px", "h4 96px", "h5 96px", "visible heading text"} {
		if strings.Contains(facts, excluded) {
			t.Errorf("layout facts must omit hidden/offscreen heading or page text %q: %s", excluded, facts)
		}
	}
}

func TestVisionJudgeKeepsProviderOrderForEqualConfidenceRanks(t *testing.T) {
	client := &fakeVisionRunClient{response: &inferencev1.RunResponse{
		ValueJson: `{"findings":[{"category":"spacing_layout","description":"First finding.","recommendation":"Review the first spacing issue.","confidence":0.8,"severity":"warning"},{"category":"visual_polish","description":"Second finding.","recommendation":"Review the second visual issue.","confidence":0.8,"severity":"warning"}]}`,
		Validated: true,
	}}
	judge := newGatewayVisionJudge(func(context.Context) (visionRunClient, error) { return client, nil })
	findings := judge.Check(context.Background(), []byte{1}, 390, 844, "http://sample/", "phone", "http://localhost/shot.png", "")
	if len(findings) != 2 || findings[0].Code != "vision_ux_spacing_layout" || findings[1].Code != "vision_ux_visual_polish" {
		t.Fatalf("equal-confidence findings must preserve provider order: %+v", findings)
	}
	for i, finding := range findings {
		var payload map[string]any
		if err := json.Unmarshal(finding.Evidence[0].Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload["rank"] != float64(i+1) {
			t.Fatalf("stable tie rank = %v, want %d", payload["rank"], i+1)
		}
	}
}

func TestVisionJudgeAbstainsForLowConfidenceAndDegradesWhenUnavailable(t *testing.T) {
	client := &fakeVisionRunClient{response: &inferencev1.RunResponse{
		ValueJson: `{"findings":[{"category":"spacing","description":"Maybe something is off.","confidence":0.4,"severity":"error"}]}`,
		Validated: true,
	}}
	judge := newGatewayVisionJudge(func(context.Context) (visionRunClient, error) { return client, nil })
	if findings := judge.Check(context.Background(), []byte{1}, 100, 100, "http://sample/", "phone", "", ""); len(findings) != 0 {
		t.Fatalf("low confidence should abstain, got %+v", findings)
	}
	judge = newGatewayVisionJudge(func(context.Context) (visionRunClient, error) { return nil, errors.New("offline") })
	findings := judge.Check(context.Background(), []byte{1}, 100, 100, "http://sample/", "phone", "", "")
	if len(findings) != 1 || findings[0].Code != "vision_ux_judge_skipped" {
		t.Fatalf("unavailable local judge should report a skip, got %+v", findings)
	}
}

func TestVisionJudgeAbstainsForUnsupportedCategoryInsteadOfRelabelingIt(t *testing.T) {
	client := &fakeVisionRunClient{response: &inferencev1.RunResponse{
		ValueJson: `{"findings":[{"category":"accounting","description":"A visible issue.","recommendation":"Review the visible element.","confidence":0.95,"severity":"error"}]}`,
		Validated: true,
	}}
	judge := newGatewayVisionJudge(func(context.Context) (visionRunClient, error) { return client, nil })
	if findings := judge.Check(context.Background(), []byte{1}, 390, 844, "http://sample/", "phone", "http://localhost/shot.png", ""); len(findings) != 0 {
		t.Fatalf("unsupported category must abstain instead of becoming visual polish: %+v", findings)
	}
}

func TestNormalizeUXCategoryUsesCorpusTaxonomy(t *testing.T) {
	for input, want := range map[string]string{
		"Crowded navigation": "navigation_crowding",
		"Button too small":   "touch_target",
		"Low contrast":       "color_contrast",
		"Unsafe status bar":  "safe_area_chrome",
		"Odd visual balance": "visual_polish",
		"unrelated category": "",
	} {
		if got := normalizeUXCategory(input); got != want {
			t.Errorf("normalizeUXCategory(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSafeUXEvidenceReferencesRemoveQueriesAndExternalHosts(t *testing.T) {
	for input, want := range map[string]string{
		"http://localhost:1234/screenshots/1.png?token=secret#preview": "http://localhost:1234/screenshots/1.png",
		"https://customer.example/private.png?auth=secret":             "/private.png",
		"/private/screenshots/1.png?token=secret":                      "/private/screenshots/1.png",
	} {
		if got := safeScreenshotRef(input); got != want {
			t.Errorf("safeScreenshotRef(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestSummarizeGatewayVisionErrorDoesNotExposeRawProviderDetails(t *testing.T) {
	if got := summarizeGatewayVisionError(`inference role "ux.visual-critique" is not declared`); got != "gateway role is not declared" {
		t.Fatalf("role failure summary = %q", got)
	}
	if got := summarizeGatewayVisionError("ollama upstream provider unavailable at http://localhost:11434/token"); got != "local provider is unavailable" {
		t.Fatalf("provider failure summary = %q", got)
	}
}
