package livecapture

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	basdomain "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/domain"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/compiler"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func captureClick(page, url, ts string) *bastimeline.TimelineEntry {
	e := &bastimeline.TimelineEntry{Id: uuid.NewString(), Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: "#same"}}}, Telemetry: &basdomain.ActionTelemetry{DriverPageId: &page, Url: url}}
	if ts != "" {
		stamp, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			panic(err)
		}
		e.Timestamp = timestamppb.New(stamp)
	}
	return e
}

func TestGenerateWorkflowFromTimelineEntriesPreservesTabOrder(t *testing.T) {
	mainID, popupID := uuid.New(), uuid.New()
	createdAt := time.Date(2026, 9, 24, 12, 0, 2, 0, time.UTC)
	selector := "#go"
	pages := []*domain.Page{
		{ID: mainID, DriverPageID: "main", URL: "https://fixture.invalid", IsInitial: true, Status: domain.PageStatusActive},
		{ID: popupID, DriverPageID: "popup", URL: "https://fixture.invalid/popup", OpenerID: &mainID, CreatedAt: createdAt, Status: domain.PageStatusActive},
	}
	entry := func(id, pageID string, second int) *bastimeline.TimelineEntry {
		return &bastimeline.TimelineEntry{Id: id, SequenceNum: int32(second), Timestamp: timestamppb.New(time.Date(2026, 9, 24, 12, 0, second, 0, time.UTC)), Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_CLICK, Params: &basactions.ActionDefinition_Click{Click: &basactions.ClickParams{Selector: selector}}}, Telemetry: &basdomain.ActionTelemetry{Url: "https://fixture.invalid", DriverPageId: &pageID}}
	}
	flow, err := generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{entry("one", "main", 1), entry("two", "popup", 3), entry("three", "main", 4)}, pages)
	require.NoError(t, err)
	require.Len(t, flow.Nodes, 7)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_TAB_SWITCH, flow.Nodes[1].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_TAB_SWITCH, flow.Nodes[4].Action.Type)
	require.Equal(t, selector, flow.Nodes[6].Action.GetClick().GetSelector())
}

func TestGenerateWorkflowWithPagesReplaysPopupTabAlternation(t *testing.T) {
	initialPageID := uuid.New()
	popupPageID := uuid.New()
	createdAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:02Z")
	require.NoError(t, err)
	initialPage := &domain.Page{
		ID: initialPageID, DriverPageID: "main", URL: "https://fixture.invalid",
		IsInitial: true, Status: domain.PageStatusActive,
	}
	popupPage := &domain.Page{
		ID: popupPageID, DriverPageID: "popup", URL: "https://fixture.invalid",
		OpenerID: &initialPageID, CreatedAt: createdAt, Status: domain.PageStatusActive,
	}

	recorded := []*bastimeline.TimelineEntry{
		captureClick("main", "https://fixture.invalid", "2026-09-24T12:00:01Z"),
		captureClick("popup", "https://fixture.invalid", "2026-09-24T12:00:03Z"),
		captureClick("main", "https://fixture.invalid", "2026-09-24T12:00:04Z"),
	}

	workflow, err := generateWorkflowFromTimelineEntries(recorded, []*domain.Page{initialPage, popupPage})
	require.NoError(t, err)
	require.Len(t, workflow.Nodes, 7)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[0].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_TAB_SWITCH, workflow.Nodes[1].Action.Type)
	require.Equal(t, basactions.TabSwitchAction_TAB_SWITCH_ACTION_SWITCH, workflow.Nodes[1].Action.GetTabSwitch().Action)
	require.EqualValues(t, 1, workflow.Nodes[1].Action.GetTabSwitch().GetIndex())
	require.Equal(t, basactions.ActionType_ACTION_TYPE_WAIT, workflow.Nodes[2].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[3].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_TAB_SWITCH, workflow.Nodes[4].Action.Type)
	require.Equal(t, basactions.TabSwitchAction_TAB_SWITCH_ACTION_SWITCH, workflow.Nodes[4].Action.GetTabSwitch().Action)
	require.EqualValues(t, 0, workflow.Nodes[4].Action.GetTabSwitch().GetIndex())
	require.Equal(t, basactions.ActionType_ACTION_TYPE_WAIT, workflow.Nodes[5].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[6].Action.Type)
	plan, err := compiler.Compile(context.Background(), &basapi.WorkflowSummary{
		Id: uuid.NewString(), FlowDefinition: workflow,
	}, compiler.Options{ExecutionID: uuid.New()})
	require.NoError(t, err)
	require.Len(t, plan.Instructions, len(workflow.Nodes))
	require.Equal(t, basactions.ActionType_ACTION_TYPE_TAB_SWITCH, plan.Instructions[1].Action.Type)
	require.EqualValues(t, 1, plan.Instructions[1].Action.GetTabSwitch().GetIndex())
}

func TestGenerateWorkflowWithPagesClosesPopupBetweenRecordedActions(t *testing.T) {
	mainID := uuid.New()
	popupID := uuid.New()
	createdAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:02Z")
	require.NoError(t, err)
	closedAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:04Z")
	require.NoError(t, err)
	mainPage := &domain.Page{
		ID: mainID, DriverPageID: "main", URL: "https://fixture.invalid",
		IsInitial: true, Status: domain.PageStatusActive,
	}
	popupPage := &domain.Page{
		ID: popupID, DriverPageID: "popup", URL: "https://fixture.invalid/popup",
		OpenerID: &mainID, CreatedAt: createdAt, ClosedAt: &closedAt, Status: domain.PageStatusClosed,
	}

	recorded := []*bastimeline.TimelineEntry{
		captureClick("main", mainPage.URL, "2026-09-24T12:00:01Z"),
		captureClick("popup", popupPage.URL, "2026-09-24T12:00:03Z"),
		captureClick("main", mainPage.URL, "2026-09-24T12:00:05Z"),
	}
	workflow, err := generateWorkflowFromTimelineEntries(recorded, []*domain.Page{mainPage, popupPage})
	require.NoError(t, err)
	require.Len(t, workflow.Nodes, 7)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_TAB_SWITCH, workflow.Nodes[4].Action.Type)
	require.Equal(t, basactions.TabSwitchAction_TAB_SWITCH_ACTION_CLOSE, workflow.Nodes[4].Action.GetTabSwitch().Action)
	require.EqualValues(t, 1, workflow.Nodes[4].Action.GetTabSwitch().GetIndex())
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[6].Action.Type)
	plan, err := compiler.Compile(context.Background(), &basapi.WorkflowSummary{
		Id: uuid.NewString(), FlowDefinition: workflow,
	}, compiler.Options{ExecutionID: uuid.New()})
	require.NoError(t, err)
	require.Len(t, plan.Instructions, len(workflow.Nodes))
	require.Equal(t, basactions.TabSwitchAction_TAB_SWITCH_ACTION_CLOSE, plan.Instructions[4].Action.GetTabSwitch().Action)

	recorded = append(recorded, captureClick("popup", popupPage.URL, "2026-09-24T12:00:06Z"))
	_, err = generateWorkflowFromTimelineEntries(recorded, []*domain.Page{mainPage, popupPage})
	require.ErrorContains(t, err, "is not replayable")
}

func TestGenerateWorkflowWithPagesRejectsUnreplayableCloseOrdering(t *testing.T) {
	cases := []struct {
		name          string
		secondCreated string
		secondAction  string
		wantError     string
	}{
		{name: "close shares action time", secondCreated: "2026-09-24T12:00:02Z", secondAction: "2026-09-24T12:00:04Z", wantError: "is ambiguous"},
		{name: "action timestamp missing", secondCreated: "2026-09-24T12:00:02Z", secondAction: "", wantError: "is ambiguous"},
		{name: "close would remove last replay tab", secondCreated: "2026-09-24T12:00:05Z", secondAction: "2026-09-24T12:00:05Z", wantError: "last replay tab"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mainID, secondID := uuid.New(), uuid.New()
			closedAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:04Z")
			require.NoError(t, err)
			createdAt, err := time.Parse(time.RFC3339Nano, tc.secondCreated)
			require.NoError(t, err)
			mainPage := &domain.Page{ID: mainID, DriverPageID: "main", IsInitial: true, Status: domain.PageStatusClosed, ClosedAt: &closedAt}
			secondPage := &domain.Page{ID: secondID, DriverPageID: "second", URL: "https://second.invalid", Status: domain.PageStatusActive, CreatedAt: createdAt}
			_, err = generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{
				captureClick("main", "https://main.invalid", "2026-09-24T12:00:01Z"),
				captureClick("second", secondPage.URL, tc.secondAction),
			}, []*domain.Page{mainPage, secondPage})
			require.ErrorContains(t, err, tc.wantError)
		})
	}
}

func TestGenerateWorkflowWithPagesRejectsSimultaneousOpenPageCloses(t *testing.T) {
	mainID, popupID, thirdID := uuid.New(), uuid.New(), uuid.New()
	createdAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:02Z")
	require.NoError(t, err)
	thirdCreatedAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:03.500Z")
	require.NoError(t, err)
	closedAt, err := time.Parse(time.RFC3339Nano, "2026-09-24T12:00:04Z")
	require.NoError(t, err)
	mainPage := &domain.Page{ID: mainID, DriverPageID: "main", IsInitial: true, Status: domain.PageStatusClosed, ClosedAt: &closedAt}
	popupPage := &domain.Page{ID: popupID, DriverPageID: "popup", OpenerID: &mainID, CreatedAt: createdAt, Status: domain.PageStatusClosed, ClosedAt: &closedAt}
	thirdPage := &domain.Page{ID: thirdID, DriverPageID: "third", URL: "https://third.invalid", CreatedAt: thirdCreatedAt, Status: domain.PageStatusActive}
	_, err = generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{
		captureClick("main", "", "2026-09-24T12:00:01Z"),
		captureClick("popup", "", "2026-09-24T12:00:03Z"),
		captureClick("third", "", "2026-09-24T12:00:05Z"),
	}, []*domain.Page{mainPage, popupPage, thirdPage})
	require.ErrorContains(t, err, "share an ambiguous timestamp")
}

func TestGenerateWorkflowWithPagesOpensIndependentTabAtFirstUse(t *testing.T) {
	initialPageID := uuid.New()
	secondPageID := uuid.New()

	workflow, err := generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{
		captureClick("main", "https://fixture.invalid", "2026-09-24T12:00:01Z"),
		captureClick("second", "https://second.invalid", "2026-09-24T12:00:02Z"),
	}, []*domain.Page{
		{ID: initialPageID, DriverPageID: "main", IsInitial: true, Status: domain.PageStatusActive},
		{ID: secondPageID, DriverPageID: "second", URL: "https://second.invalid", Status: domain.PageStatusActive},
	})
	require.NoError(t, err)
	require.Len(t, workflow.Nodes, 4)
	open := workflow.Nodes[1].Action.GetTabSwitch()
	require.NotNil(t, open)
	require.Equal(t, basactions.TabSwitchAction_TAB_SWITCH_ACTION_OPEN, open.Action)
	require.Equal(t, "https://second.invalid", open.GetUrl())
}

func TestGenerateWorkflowWithPagesBindsInitialNavigationToInitialPage(t *testing.T) {
	workflow, err := generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{
		{Action: &basactions.ActionDefinition{Type: basactions.ActionType_ACTION_TYPE_NAVIGATE, Params: &basactions.ActionDefinition_Navigate{Navigate: &basactions.NavigateParams{Url: "https://fixture.invalid"}}}},
		captureClick("main", "https://fixture.invalid", ""),
	}, []*domain.Page{{ID: uuid.New(), DriverPageID: "main", URL: "https://fixture.invalid", IsInitial: true, Status: domain.PageStatusActive}})
	require.NoError(t, err)
	require.Len(t, workflow.Nodes, 3)
	require.NotNil(t, workflow.Nodes[0].Action.GetNavigate())
	require.NotNil(t, workflow.Nodes[1].Action.GetWait())
	require.NotNil(t, workflow.Nodes[2].Action.GetClick())
}

func TestGenerateWorkflowWithPagesRejectsAmbiguousPopupTiming(t *testing.T) {
	initialPageID := uuid.New()
	popupPageID := uuid.New()
	oldCreation := time.Date(2026, time.September, 24, 11, 59, 0, 0, time.UTC)
	_, err := generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{
		captureClick("main", "", "2026-09-24T12:00:01Z"),
		captureClick("popup", "", "2026-09-24T12:00:03Z"),
	}, []*domain.Page{
		{ID: initialPageID, DriverPageID: "main", IsInitial: true, Status: domain.PageStatusActive},
		{ID: popupPageID, DriverPageID: "popup", OpenerID: &initialPageID, CreatedAt: oldCreation, Status: domain.PageStatusActive},
	})
	require.ErrorContains(t, err, "ambiguous opener timing")
}

func TestGenerateWorkflowWithPagesRejectsMissingActionIdentity(t *testing.T) {
	initialPageID := uuid.New()
	popupPageID := uuid.New()
	_, err := generateWorkflowFromTimelineEntries([]*bastimeline.TimelineEntry{
		captureClick("", "", ""),
		captureClick("", "", ""),
	}, []*domain.Page{
		{ID: initialPageID, DriverPageID: "main", IsInitial: true, Status: domain.PageStatusActive},
		{ID: popupPageID, DriverPageID: "popup", OpenerID: &initialPageID, Status: domain.PageStatusActive},
	})
	require.ErrorContains(t, err, "missing its logical page identity")
}

func TestGenerateWorkflowSwitchesBetweenMainAndChildFrameForSameSelector(t *testing.T) {
	recorded := []*bastimeline.TimelineEntry{
		captureClick("driver-page", "https://fixture.invalid", ""),
		captureClick("driver-page", "https://fixture.invalid", ""),
		captureClick("driver-page", "https://fixture.invalid", ""),
	}
	recorded[1].Telemetry.FramePath = []string{"#child"}
	child := "child"
	recorded[1].Telemetry.FrameId = &child
	workflow, err := generateWorkflowFromTimelineEntries(recorded, nil)
	require.NoError(t, err)
	require.Len(t, workflow.Nodes, 7)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[0].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_FRAME_SWITCH, workflow.Nodes[1].Action.Type)
	require.Equal(t, basactions.FrameSwitchAction_FRAME_SWITCH_ACTION_ENTER, workflow.Nodes[1].Action.GetFrameSwitch().Action)
	require.Equal(t, "#child", workflow.Nodes[1].Action.GetFrameSwitch().GetSelector())
	require.Equal(t, basactions.ActionType_ACTION_TYPE_WAIT, workflow.Nodes[2].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[3].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_FRAME_SWITCH, workflow.Nodes[4].Action.Type)
	require.Equal(t, basactions.FrameSwitchAction_FRAME_SWITCH_ACTION_PARENT, workflow.Nodes[4].Action.GetFrameSwitch().Action)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_WAIT, workflow.Nodes[5].Action.Type)
	require.Equal(t, basactions.ActionType_ACTION_TYPE_CLICK, workflow.Nodes[6].Action.Type)
}
