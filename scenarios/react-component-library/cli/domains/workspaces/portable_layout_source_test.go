package workspaces

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	workspaceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace/workspace_v1connect"
)

const rangeLayoutFixture = `{"spec":{"id":"range-root","type":"page","props":{"gap":12},"children":[{"id":"range-grid","type":"grid","props":{"cols":2,"gap":16},"children":[{"id":"composer","type":"slot","props":{"hint":"Composer"}},{"id":"job-status","type":"slot","props":{}},{"id":"feedback","type":"slot","props":{}},{"id":"proposal","type":"slot","props":{}}]}]}}`

func TestGenerateWorkspaceRegionSourceCarriesAuthoredAlignmentAndSurfaceTone(t *testing.T) {
	raw := `{"id":"root","type":"stack","props":{"align":"center","justify":"between"},"children":[{"id":"panel","type":"surface","props":{"bg":"accent","pad":20},"children":[{"id":"content","type":"slot","props":{}}]}]}`
	source, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-source", 9), "schedule-range", "Region", `{"accent":"#7c3aed"}`)
	require.NoError(t, err)
	for _, expected := range []string{
		`"alignItems":"center"`,
		`"justifyContent":"space-between"`,
		`"background":"var(--rcl-region-schedule-range-node-panel-background, var(--color-primary, #7c3aed))"`,
		`"color":"var(--rcl-region-schedule-range-node-panel-color, var(--color-primary-foreground, #ffffff))"`,
		`"padding":"var(--rcl-region-schedule-range-node-panel-padding, 20px)"`,
	} {
		require.Contains(t, string(source), expected)
	}
}

func TestRegionExportUsesSharedTokensAndSafeThemeFallbacks(t *testing.T) {
	raw := `{"id":"root","type":"surface","props":{"gap":12,"pad":16,"radius":8,"bg":"surfaceAlt"},"children":[{"id":"content","type":"slot","props":{}}]}`
	for _, theme := range []string{"", `{}`, `null`, `not-json`, `{"tokens":{"surfaceAlt":"url(https://bad.test)","ink":"red;display:none"}}`} {
		source, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-source", 9), "schedule-range", "Region", theme)
		require.NoError(t, err)
		generated := string(source)
		require.Contains(t, generated, `"gap":"var(--rcl-region-schedule-range-node-root-gap, var(--space-xs, 12px))"`)
		require.Contains(t, generated, `"padding":"var(--rcl-region-schedule-range-node-root-padding, var(--space-sm, 16px))"`)
		require.Contains(t, generated, `"borderRadius":"var(--rcl-region-schedule-range-node-root-radius, var(--radius-panel, 8px))"`)
		require.Contains(t, generated, `var(--color-surface-muted, #f1f5f9)`)
		require.NotContains(t, generated, "url(")
	}
	source, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-source", 9), "schedule-range", "Region", `{"surfaceAlt":"#fef3c7"}`)
	require.NoError(t, err)
	require.Contains(t, string(source), `var(--color-surface-muted, #fef3c7)`)
}

func testRegionOrigin(workspaceID string, revision int32) regionSourceOrigin {
	return regionSourceOrigin{WorkspaceID: workspaceID, PageID: "page-plan", DisplayID: "display-phone", StateID: "state-default", Revision: revision}
}

func TestGenerateWorkspaceRegionSourceLowersLayoutAndKeepsBehaviorInSlots(t *testing.T) {
	source, err := generateWorkspaceRegionSource(rangeLayoutFixture, testRegionOrigin("ws-source", 9), "schedule-range", "ScheduleRangeLayout")
	require.NoError(t, err)
	generated := string(source)
	for _, expected := range []string{
		"Generated from RCL workspace \"ws-source\" page \"page-plan\" display \"display-phone\" state \"state-default\" revision 9",
		"export const ScheduleRangeLayoutSource = { schema: 'rcl.workspace-region-source/v1', workspaceId: \"ws-source\", pageId: \"page-plan\", displayId: \"display-phone\", stateId: \"state-default\", revision: 9, regionId: \"schedule-range\" } as const;",
		"export type ScheduleRangeLayoutSlots",
		`"composer"?: ReactNode;`,
		`"job-status"?: ReactNode;`,
		`"feedback"?: ReactNode;`,
		`"proposal"?: ReactNode;`,
		"data-rcl-region=\"schedule-range\"",
		"data-rcl-region-version=\"1\"",
		"gridTemplateColumns",
		`slots["composer"]`,
		`slots["proposal"]`,
	} {
		require.Contains(t, generated, expected)
	}
	require.NotContains(t, generated, "onClick")
	require.NotContains(t, generated, "<button")
}

func TestGenerateWorkspaceRegionSourceRejectsUnsupportedBehaviorAndUnsafeSourceStyles(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want string
	}{
		{name: "image", raw: `{"id":"root","type":"page","props":{},"children":[{"id":"photo","type":"image","props":{"src":"./media/example.png"}},{"id":"content","type":"slot","props":{}}]}`, want: "unsupported source type \"image\""},
		{name: "unsafe source style", raw: `{"id":"root","type":"page","props":{"sourceStyle":"{\"background\":\"url(https://bad.test)\"}"},"children":[{"id":"content","type":"slot","props":{}}]}`, want: "not a safe CSS value"},
		{name: "unsupported source color", raw: `{"id":"root","type":"page","props":{"sourceStyle":"{\"color\":\"rebeccapurple\"}"},"children":[{"id":"content","type":"slot","props":{}}]}`, want: "unsupported color value"},
		{name: "unsupported input type", raw: `{"id":"root","type":"page","props":{},"children":[{"id":"field","type":"input","props":{"type":"file"}}]}`, want: `unsupported control type "file"`},
		{name: "untrusted select value", raw: `{"id":"root","type":"page","props":{},"children":[{"id":"field","type":"input","props":{"type":"select","optionsJson":"[{\"value\":\"javascript:alert(1)\",\"label\":\"Unsafe\"}]"}}]}`, want: "invalid or duplicate receiver-local option"},
		{name: "invalid dimension", raw: `{"id":"root","type":"page","props":{"gap":"large"},"children":[{"id":"content","type":"slot","props":{}}]}`, want: `dimension "gap" must be a number`},
		{name: "duplicate slots", raw: `{"id":"root","type":"page","props":{},"children":[{"id":"feedback","type":"slot","props":{}},{"id":"feedback","type":"slot","props":{}}]}`, want: "repeats or collides with behavior slot id"},
		{name: "invalid alignment", raw: `{"id":"root","type":"stack","props":{"align":"sideways"},"children":[{"id":"content","type":"slot","props":{}}]}`, want: "alignment \"sideways\" is unsupported"},
		{name: "no behavior slots", raw: `{"id":"root","type":"page","props":{},"children":[{"id":"copy","type":"text","props":{"text":"Hello"}}]}`, want: "at least one named behavior slot"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := generateWorkspaceRegionSource(testCase.raw, testRegionOrigin("ws-source", 9), "schedule-range", "Region")
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestGenerateWorkspaceRegionSourcePlacesControlsInReceiverSlots(t *testing.T) {
	raw := `{"id":"root","type":"page","props":{},"children":[{"id":"submit-button","type":"button","props":{"text":"Continue"}},{"id":"email-field","type":"input","props":{"type":"email","ariaLabel":"Work email","placeholder":"name@example.test","required":true,"name":"private-account","value":"private@example.test"}},{"id":"message-field","type":"input","props":{"type":"textarea","ariaLabel":"Message","placeholder":"Write a note","rows":6,"value":"private note"}},{"id":"country-field","type":"input","props":{"type":"select","ariaLabel":"Country","placeholder":"Choose a country","optionsJson":"[{\"value\":\"option-1\",\"label\":\"United States\",\"disabled\":false},{\"value\":\"option-2\",\"label\":\"Canada\",\"disabled\":true}]"}},{"id":"updates-field","type":"input","props":{"type":"checkbox","ariaLabel":"Accept updates"}},{"id":"plan-field","type":"input","props":{"type":"radio","ariaLabel":"Basic","radioGroup":"html-import-radio-1","radioValue":"radio-option-0-0","required":true}}]}`
	source, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-source", 9), "signup", "Signup")
	require.NoError(t, err)
	generated := string(source)
	for _, expected := range []string{
		fmt.Sprintf("%s?: ReactNode;", tsString(regionBehaviorSlotID("submit-button"))),
		fmt.Sprintf("%s?: ReactNode;", tsString(regionBehaviorSlotID("email-field"))),
		fmt.Sprintf("%s?: ReactNode;", tsString(regionBehaviorSlotID("message-field"))),
		"control-submit-button-",
		"control-email-field-",
		`<button type="button" disabled>{"Continue"}</button>`,
		`<input type="email" aria-label="Work email" placeholder="name@example.test" required disabled />`,
		`<textarea aria-label="Message" placeholder="Write a note" rows={6} disabled />`,
		`<select aria-label="Country" defaultValue="" disabled><option value="" disabled>{"Choose a country"}</option>`,
		`<input type="checkbox" disabled />`,
		`<input type="radio" disabled required`,
	} {
		require.Contains(t, generated, expected)
	}
	for _, privateValue := range []string{"private-account", "private@example.test", "private note"} {
		require.NotContains(t, generated, privateValue)
	}
	require.NotContains(t, generated, "onClick")
}

func TestGenerateWorkspaceRegionSourceCarriesSafeImportedControlCSS(t *testing.T) {
	raw := `{"id":"root","type":"page","props":{},"children":[{"id":"email","type":"input","props":{"type":"email","ariaLabel":"Email","css":"{\"font-size\":\"16px\",\"background-color\":\"#f8fafc\",\"border-radius\":\"8px\"}"}}]}`
	source, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-source", 9), "signup", "Signup")
	require.NoError(t, err)
	generated := string(source)
	require.Contains(t, generated, `"fontSize":"16px"`)
	require.Contains(t, generated, `"backgroundColor":"#f8fafc"`)
	require.Contains(t, generated, `"borderRadius":"8px"`)
}

func TestGeneratedControlSlotSurvivesTwoSourceUpdatesAndReceiverEdit(t *testing.T) {
	makeSource := func(revision int32, placeholder string) []byte {
		raw := fmt.Sprintf(`{"id":"root","type":"page","props":{},"children":[{"id":"email","type":"input","props":{"type":"email","ariaLabel":"Work email","placeholder":%s}}]}`, tsString(placeholder))
		source, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-roundtrip", revision), "signup", "Signup")
		require.NoError(t, err)
		return source
	}
	base := makeSource(1, "Email")
	receiver := strings.Replace(string(base), `data-rcl-region="signup"`, `data-rcl-region="signup" aria-label="Receiver-owned sign-up" data-scenario="keep"`, 1)
	require.NotEqual(t, string(base), receiver, "the receiver edit should modify generated source")
	revision2 := makeSource(2, "Work email")
	first, err := previewRegionSourceMerge(base, []byte(receiver), revision2)
	require.NoError(t, err)
	require.Equal(t, "clean", first.Status, "the first update should merge cleanly: %#v", first.Conflicts)
	require.Contains(t, first.MergedSource, `aria-label="Receiver-owned sign-up" data-scenario="keep"`)
	require.Contains(t, first.MergedSource, `placeholder="Work email"`)

	revision3 := makeSource(3, "name@example.test")
	second, err := previewRegionSourceMerge(revision2, []byte(first.MergedSource), revision3)
	require.NoError(t, err)
	require.Equal(t, "clean", second.Status, "the second update should merge cleanly: %#v", second.Conflicts)
	require.Contains(t, second.MergedSource, `aria-label="Receiver-owned sign-up" data-scenario="keep"`)
	require.Contains(t, second.MergedSource, `placeholder="name@example.test"`)
	require.Contains(t, second.MergedSource, `data-rcl-slot="`+regionBehaviorSlotID("email")+`"`)
}

func TestGenerateWorkspaceRegionSourceRejectsInvalidIdentityAndRequiresReviewedOutputHash(t *testing.T) {
	_, err := generateWorkspaceRegionSource(rangeLayoutFixture, testRegionOrigin("ws-source", 9), "Schedule Range", "Region")
	require.ErrorContains(t, err, "lowercase letters, digits and hyphens")
	_, err = generateWorkspaceRegionSource(rangeLayoutFixture, testRegionOrigin("ws-source", 9), "schedule-range", "not valid")
	require.ErrorContains(t, err, "not a valid TypeScript identifier")

	path := filepath.Join(t.TempDir(), "Region.tsx")
	require.NoError(t, os.WriteFile(path, []byte("export function ReceiverOwned() {}\n"), 0o600))
	err = writeGeneratedRegionSource(path, []byte("export default function Generated() {}\n"), "")
	require.ErrorContains(t, err, "review it and pass --replace-sha256")
	err = writeGeneratedRegionSource(path, []byte("export default function Generated() {}\n"), strings.Repeat("0", 64))
	require.ErrorContains(t, err, "changed since the reviewed replacement hash")
	contents, readErr := os.ReadFile(path)
	require.NoError(t, readErr)
	require.Equal(t, "export function ReceiverOwned() {}\n", string(contents))
}

func TestExportRegionSourceWritesOnlyARecognizedGeneratedFile(t *testing.T) {
	workspace := &workspacev1.Workspace{
		Id: "ws-layout", Name: "Schedule range", Revision: 9, Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_AUTHORED, ThemeJson: `{"tokens":{"surface":"#fff"}}`,
		Pages: []*workspacev1.WorkspacePage{{
			Id:       "page-plan",
			Displays: []*workspacev1.WorkspaceDisplay{{Id: "phone", States: []*workspacev1.WorkspaceState{{Id: "state-default", ArgsJson: rangeLayoutFixture}}}},
		}},
	}
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(
		workspaceconnect.WorkspaceServiceGetWorkspaceProcedure,
		func(_ context.Context, _ *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
			return &workspacev1.GetWorkspaceResponse{Workspace: workspace}, nil
		},
	))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "export-region-source")
	output := filepath.Join(t.TempDir(), "ScheduleRangeLayout.tsx")
	out, err := cliapptest.RunCommand(t, command, core, "ws-layout", "--page=page-plan", "--state=state-default", "--region-id=schedule-range", "--component=ScheduleRangeLayout", "--output="+output)
	require.NoError(t, err)
	require.Contains(t, out, "Exported RCL workspace ws-layout revision 9")
	first, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Contains(t, string(first), "data-rcl-region=\"schedule-range\"")
	require.Equal(t, 4, strings.Count(string(first), "?: ReactNode;"))
	receiptPath := output + ".receipt.json"
	receiptBytes, err := os.ReadFile(receiptPath)
	require.NoError(t, err)
	var receipt regionExportReceipt
	require.NoError(t, json.Unmarshal(receiptBytes, &receipt))
	require.Equal(t, regionExportReceiptSchema, receipt.Schema)
	require.Equal(t, "ws-layout", receipt.Workspace.ID)
	require.Equal(t, int32(9), receipt.Workspace.Revision)
	require.Equal(t, "page-plan", receipt.Selection.PageID)
	require.Equal(t, "phone", receipt.Selection.DisplayID)
	require.Equal(t, "state-default", receipt.Selection.StateID)
	require.Equal(t, "schedule-range", receipt.Region.ID)
	require.Equal(t, digestHex(first), receipt.Source.SHA256)
	require.Equal(t, len(first), receipt.Source.ByteLength)
	require.Equal(t, digestHex([]byte(workspace.GetThemeJson())), receipt.Theme.SHA256)
	require.NotEmpty(t, receipt.SnapshotSHA)
	snapshotPath := output + ".workspace.json"
	snapshot, err := os.ReadFile(snapshotPath)
	require.NoError(t, err)
	require.Equal(t, digestHex(snapshot), receipt.SnapshotSHA)
	require.Equal(t, digestHex(snapshot), receipt.Snapshot.SHA256)
	require.Equal(t, len(snapshot), receipt.Snapshot.ByteLength)

	second, err := generateWorkspaceRegionSource(rangeLayoutFixture, testRegionOrigin("ws-layout", 10), "schedule-range", "ScheduleRangeLayout")
	require.NoError(t, err)
	require.ErrorContains(t, writeGeneratedRegionSource(output, second, strings.Repeat("0", 64)), "changed since the reviewed replacement hash")
	require.NoError(t, writeGeneratedRegionSource(output, second, digestHex(first)), "replacement requires the exact reviewed output hash")
	updated, err := os.ReadFile(output)
	require.NoError(t, err)
	require.Contains(t, string(updated), "revision 10")
}

func TestRegionExportReceiptIsDeterministicAndBindsSourceAndSnapshot(t *testing.T) {
	workspace := &workspacev1.Workspace{Id: "ws", Name: "Workspace", Revision: 4, Provenance: workspacev1.WorkspaceProvenance_WORKSPACE_PROVENANCE_IMPORTED, ThemeJson: `{"accent":"violet"}`, Pages: []*workspacev1.WorkspacePage{{Id: "page", SpecJson: rangeLayoutFixture, Displays: []*workspacev1.WorkspaceDisplay{{Id: "desktop", Width: 1280, States: []*workspacev1.WorkspaceState{{Id: "ready", ArgsJson: rangeLayoutFixture}}}}}}}
	page := workspace.GetPages()[0]
	page.SourceIdentity = &workspacev1.WorkspacePageSourceIdentity{
		SchemaVersion:          "rcl.workspace-page-source/v1",
		Kind:                   workspacev1.WorkspacePageSourceKind_WORKSPACE_PAGE_SOURCE_KIND_EXTERNAL_URL,
		SourceUri:              "https://example.test/landing",
		SourceRevision:         "commit-abc123",
		SourceDigestSha256:     strings.Repeat("a", 64),
		MappedPageDigestSha256: strings.Repeat("c", 64),
		CaptureId:              "123e4567-e89b-12d3-a456-426614174000",
		CaptureManifestSha256:  strings.Repeat("b", 64),
		CapturedAt:             "2026-12-08T12:00:00Z",
		SourceBuildId:          "build-7",
	}
	state := page.GetDisplays()[0].GetStates()[0]
	source := []byte("export const Region = true;\n")
	snapshot, err := marshalWorkspaceSnapshot(workspace)
	require.NoError(t, err)
	first, err := newRegionExportReceipt(workspace, page, state, "desktop", "region", "./Region.tsx", "./workspace.json", source, snapshot)
	require.NoError(t, err)
	second, err := newRegionExportReceipt(workspace, page, state, "desktop", "region", "./Region.tsx", "./workspace.json", source, snapshot)
	require.NoError(t, err)
	firstJSON, err := json.Marshal(first)
	require.NoError(t, err)
	secondJSON, err := json.Marshal(second)
	require.NoError(t, err)
	require.Equal(t, firstJSON, secondJSON)
	require.Equal(t, digestHex(source), first.Source.SHA256)
	require.Equal(t, len(source), first.Source.ByteLength)
	require.Equal(t, &regionExportSourceIdentity{
		SchemaVersion:          "rcl.workspace-page-source/v1",
		Kind:                   "external_url",
		SourceURI:              "https://example.test/landing",
		SourceRevision:         "commit-abc123",
		SourceDigestSHA256:     strings.Repeat("a", 64),
		MappedPageDigestSHA256: strings.Repeat("c", 64),
		CaptureID:              "123e4567-e89b-12d3-a456-426614174000",
		CaptureManifestSHA256:  strings.Repeat("b", 64),
		CapturedAt:             "2026-12-08T12:00:00Z",
		SourceBuildID:          "build-7",
	}, first.SourceIdentity)
	changed := append([]byte(nil), source...)
	changed[0] = 'E'
	changedReceipt, err := newRegionExportReceipt(workspace, page, state, "desktop", "region", "./Region.tsx", "./workspace.json", changed, snapshot)
	require.NoError(t, err)
	require.NotEqual(t, first.Source.SHA256, changedReceipt.Source.SHA256)
	workspace.ThemeJson += " "
	themeSnapshot, err := marshalWorkspaceSnapshot(workspace)
	require.NoError(t, err)
	themeChanged, err := newRegionExportReceipt(workspace, page, state, "desktop", "region", "./Region.tsx", "./workspace.json", source, themeSnapshot)
	require.NoError(t, err)
	require.NotEqual(t, first.SnapshotSHA, themeChanged.SnapshotSHA)
	require.NotEqual(t, first.Theme.SHA256, themeChanged.Theme.SHA256)
}

func TestExportRegionSourcePreflightsUnsafeReceiptBeforeWritingSource(t *testing.T) {
	workspace := &workspacev1.Workspace{Id: "ws-layout", Name: "Schedule range", Revision: 9, Pages: []*workspacev1.WorkspacePage{{Id: "page-plan", Displays: []*workspacev1.WorkspaceDisplay{{Id: "phone", States: []*workspacev1.WorkspaceState{{Id: "state-default", ArgsJson: rangeLayoutFixture}}}}}}}
	mux := http.NewServeMux()
	mux.Handle(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, connect.NewUnaryHandlerSimple(workspaceconnect.WorkspaceServiceGetWorkspaceProcedure, func(_ context.Context, _ *workspacev1.GetWorkspaceRequest) (*workspacev1.GetWorkspaceResponse, error) {
		return &workspacev1.GetWorkspaceResponse{Workspace: workspace}, nil
	}))
	core := cliapptest.NewTestApp(t, mux)
	group, err := Register(core, cliapptest.ReadManifest(t))
	require.NoError(t, err)
	command := cliapptest.FindCommand(t, []cliapp.SubcommandGroup{group}, GroupName, "export-region-source")
	dir := t.TempDir()
	output := filepath.Join(dir, "Region.tsx")
	receipt := filepath.Join(dir, "receipt.json")
	require.NoError(t, os.WriteFile(receipt, []byte("review required"), 0o600))
	_, err = cliapptest.RunCommand(t, command, core, "ws-layout", "--page=page-plan", "--state=state-default", "--region-id=region", "--output="+output, "--receipt="+receipt)
	require.ErrorContains(t, err, "review it and pass --replace-sha256")
	_, statErr := os.Lstat(output)
	require.ErrorIs(t, statErr, os.ErrNotExist)
}

func TestFindWorkspaceStateRequiresDisplayWhenStateIdsRepeat(t *testing.T) {
	page := &workspacev1.WorkspacePage{Displays: []*workspacev1.WorkspaceDisplay{
		{Id: "phone", States: []*workspacev1.WorkspaceState{{Id: "default"}}},
		{Id: "desktop", States: []*workspacev1.WorkspaceState{{Id: "default"}}},
	}}
	_, _, err := findWorkspaceState(page, "", "default")
	require.ErrorContains(t, err, "ambiguous across displays")

	state, displayID, err := findWorkspaceState(page, "phone", "default")
	require.NoError(t, err)
	require.Equal(t, "default", state.GetId())
	require.Equal(t, "phone", displayID)
}

func TestGeneratedRegionSourceTypechecksAsEditableReactSource(t *testing.T) {
	raw := `{"id":"root","type":"page","props":{},"children":[{"id":"submit","type":"button","props":{"text":"Continue"}},{"id":"email","type":"input","props":{"type":"email","ariaLabel":"Email","placeholder":"name@example.test","css":"{\"font-size\":\"16px\"}"}},{"id":"message","type":"input","props":{"type":"textarea","ariaLabel":"Message","rows":6}},{"id":"country","type":"input","props":{"type":"select","ariaLabel":"Country","placeholder":"Choose","optionsJson":"[{\"value\":\"option-1\",\"label\":\"US\",\"disabled\":false}]"}},{"id":"updates","type":"input","props":{"type":"checkbox","ariaLabel":"Accept updates"}},{"id":"plan","type":"input","props":{"type":"radio","ariaLabel":"Basic","radioGroup":"html-import-radio-1","radioValue":"radio-option-0-0"}},{"id":"content","type":"slot","props":{}}]}`
	generated, err := generateWorkspaceRegionSource(raw, testRegionOrigin("ws-layout", 9), "schedule-range", "ScheduleRangeLayout")
	require.NoError(t, err)
	uiRoot, err := filepath.Abs("../../../ui")
	require.NoError(t, err)
	compiler := filepath.Join(uiRoot, "node_modules", ".bin", "tsc")
	if _, err := os.Stat(compiler); err != nil {
		t.Fatalf("generated-source typecheck requires the governed RCL UI compiler: %v", err)
	}
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ScheduleRangeLayout.tsx"), generated, 0o600))
	consumer := `import Layout, { type ScheduleRangeLayoutSlots } from "./ScheduleRangeLayout";
const slots: ScheduleRangeLayoutSlots = {
`
	for _, slot := range []struct{ id, jsx string }{
		{"submit", `<button type="button">Continue</button>`},
		{"email", `<input aria-label="Email" onChange={(event) => event.currentTarget.value} />`},
		{"message", `<textarea aria-label="Message" />`},
		{"country", `<select aria-label="Country"><option value="option-1">US</option></select>`},
		{"updates", `<label><input type="checkbox" />Accept updates</label>`},
		{"plan", `<label><input type="radio" name="plan" value="basic" />Basic</label>`},
	} {
		consumer += fmt.Sprintf("  %s: %s,\n", tsString(regionBehaviorSlotID(slot.id)), slot.jsx)
	}
	consumer += `  content: <section>Receiver-owned content</section>,
};
export const rendered = <Layout slots={slots} />;
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "consumer.tsx"), []byte(consumer), 0o600))
	config := map[string]any{"compilerOptions": map[string]any{
		"strict": true, "noEmit": true, "skipLibCheck": true, "jsx": "react-jsx", "target": "ES2020", "moduleResolution": "node",
		"baseUrl": dir, "typeRoots": []string{filepath.Join(uiRoot, "node_modules", "@types")},
		"paths": map[string]any{
			"react":             []string{filepath.Join(uiRoot, "node_modules", "@types", "react", "index.d.ts")},
			"react/jsx-runtime": []string{filepath.Join(uiRoot, "node_modules", "@types", "react", "jsx-runtime.d.ts")},
		},
	}, "include": []string{"*.tsx"}}
	configJSON, err := json.Marshal(config)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tsconfig.json"), configJSON, 0o600))
	output, err := exec.Command(compiler, "--project", filepath.Join(dir, "tsconfig.json")).CombinedOutput()
	require.NoError(t, err, "generated component should compile with receiver-owned callbacks and slots: %s", output)
}
