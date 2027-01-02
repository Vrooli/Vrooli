package livecapture

import (
	"fmt"
	"slices"
	"time"

	basactions "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/actions"
	basbase "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/base"
	bastimeline "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/timeline"
	basworkflows "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/workflows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/actions"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/enums"
	"google.golang.org/protobuf/proto"
)

type timelineWorkflowStep struct {
	entry     *bastimeline.TimelineEntry
	index     int
	page      string
	framePath []string
	url       string
	at        time.Time
	kind      basactions.ActionType
	selector  string
}

// Compile directly from typed entries. The saved nodes own their action
// payloads and may be edited without changing the recording.
func generateWorkflowFromTimelineEntries(entries []*bastimeline.TimelineEntry, pages []*domain.Page) (*basworkflows.WorkflowDefinitionV2, error) {
	steps := make([]timelineWorkflowStep, 0, len(entries))
	pageByDriver := make(map[string]*domain.Page, len(pages))
	var initial *domain.Page
	for _, page := range pages {
		if page == nil {
			continue
		}
		if page.IsInitial {
			if initial != nil && initial.ID != page.ID {
				return nil, fmt.Errorf("recording has duplicate initial page bindings")
			}
			initial = page
		}
		if page.DriverPageID != "" {
			if pageByDriver[page.DriverPageID] != nil {
				return nil, fmt.Errorf("recording has duplicate bindings for driver page %q", page.DriverPageID)
			}
			pageByDriver[page.DriverPageID] = page
		}
	}
	for index, entry := range entries {
		// A browser transition is evidence of the preceding action. Issuing
		// another navigation would repeat that effect and could lose form
		// state. Keep the original indices for click adjacency and diagnostics.
		if entry == nil || entry.GetContext().GetSource() == basbase.RecordingSource_RECORDING_SOURCE_OBSERVATION {
			continue
		}
		kind := entry.GetAction().GetType()
		path := slices.Clone(entry.GetTelemetry().GetFramePath())
		if entry.GetTelemetry().GetFrameId() != "" && len(path) == 0 {
			return nil, fmt.Errorf("recorded entry %d: frame replay requires a captured frame selector path", index+1)
		}
		if len(path) > 32 {
			return nil, fmt.Errorf("recorded entry %d: frame selector path exceeds 32 levels", index+1)
		}
		for _, selector := range path {
			if selector == "" {
				return nil, fmt.Errorf("recorded entry %d: frame selector path contains an empty selector", index+1)
			}
		}
		page := pageByDriver[entry.GetTelemetry().GetDriverPageId()]
		if entry.GetTelemetry().GetDriverPageId() != "" && page == nil && len(pageByDriver) > 0 {
			return nil, fmt.Errorf("recorded entry %d: driver page %q has no logical page binding", index+1, entry.GetTelemetry().GetDriverPageId())
		}
		if page == nil && len(pageByDriver) > 1 {
			return nil, fmt.Errorf("recorded entry %d: multi-page recording is missing its logical page identity", index+1)
		}
		if page == nil && index == 0 && kind == basactions.ActionType_ACTION_TYPE_NAVIGATE {
			page = initial
		}
		pageKey := "initial"
		if page != nil {
			pageKey = page.ID.String()
		} else if entry.GetTelemetry().GetDriverPageId() != "" {
			pageKey = "unbound:" + entry.GetTelemetry().GetDriverPageId()
		}
		at := time.Time{}
		if entry.GetTimestamp() != nil {
			at = entry.GetTimestamp().AsTime()
		}
		primary, secondary, err := actions.RecordingTargets(entry.GetAction())
		if err != nil {
			return nil, fmt.Errorf("recorded entry %d: %w", index+1, err)
		}
		if primary != nil && *primary == "" || secondary != nil && *secondary == "" {
			return nil, fmt.Errorf("recorded entry %d needs a public selector. Choose a stable target or remove the step", index+1)
		}
		var selector string
		if primary != nil {
			selector = *primary
		}
		step := timelineWorkflowStep{entry: entry, index: index, page: pageKey, framePath: path, url: entry.GetTelemetry().GetUrl(), at: at, kind: kind, selector: selector}
		if err := validateTimelineStepPage(step, page, index, at); err != nil {
			return nil, err
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("no timeline entries to convert")
	}
	flow := &basworkflows.WorkflowDefinitionV2{}
	appendNode := func(action *basactions.ActionDefinition) {
		i := len(flow.Nodes)
		node := &basworkflows.WorkflowNodeV2{Id: fmt.Sprintf("node_%d", i+1), Action: action, Position: &basbase.NodePosition{X: 250, Y: float64(100 + i*120)}}
		if i > 0 {
			flow.Edges = append(flow.Edges, &basworkflows.WorkflowEdgeV2{Id: fmt.Sprintf("edge_%d", i), Source: flow.Nodes[i-1].Id, Target: node.Id})
		}
		flow.Nodes = append(flow.Nodes, node)
	}
	pageState := newTimelinePageState(pages, steps)
	var previous *timelineWorkflowStep
	var previousFrame []string
	for index := 0; index < len(steps); index++ {
		step := &steps[index]
		if previous != nil {
			if err := pageState.transition(index, *previous, *step, appendNode); err != nil {
				return nil, err
			}
			if previous.page != step.page {
				previousFrame = nil
			}
		}
		AppendFramePathTransition(appendNode, previousFrame, step.framePath)
		if previous != nil {
			if wait := transitionWait(previous.kind, step.kind, step.selector, previous.url != step.url, previous.at, step.at); wait != nil {
				appendNode(wait)
			}
		}
		action, err := timelineWorkflowAction(step.entry, step.index)
		if err != nil {
			return nil, fmt.Errorf("recorded entry %d (%s): %w", step.index+1, enums.ActionTypeToString(step.kind), err)
		}
		// Preserve the first action's metadata, and time the next transition
		// from the final observation. The recorded history stays untouched.
		if action.GetClick().GetClickCount() == 1 {
			for index+1 < len(steps) && continuesBrowserClick(step, &steps[index+1]) {
				index++
				step = &steps[index]
				action.GetClick().ClickCount = proto.Int32(step.entry.GetAction().GetClick().GetClickCount())
			}
		}
		if input := action.GetInput(); input != nil && input.Value == inputReference(step.index) {
			actions.MarkRecordedInputs(flow)
		}
		appendNode(action)
		previous, previousFrame = step, step.framePath
	}
	return flow, nil
}

func continuesBrowserClick(a, b *timelineWorkflowStep) bool {
	if b.kind != basactions.ActionType_ACTION_TYPE_CLICK || b.index != a.index+1 || a.page != b.page ||
		a.url == "" || a.url != b.url || !slices.Equal(a.framePath, b.framePath) {
		return false
	}
	before, after := a.entry, b.entry
	if !before.GetTimestamp().IsValid() || !after.GetTimestamp().IsValid() ||
		(before.GetSequenceNum() != 0 || after.GetSequenceNum() != 0) && after.GetSequenceNum() != before.GetSequenceNum()+1 {
		return false
	}
	ctx, next := before.GetContext(), after.GetContext()
	if ctx.GetSource() != basbase.RecordingSource_RECORDING_SOURCE_AUTO || next.GetSource() != ctx.GetSource() ||
		ctx.GetSessionId() == "" || ctx.GetSessionId() != next.GetSessionId() || ctx.GetNeedsConfirmation() || next.GetNeedsConfirmation() {
		return false
	}
	x, y := before.GetTelemetry(), after.GetTelemetry()
	return x.GetDriverPageId() != "" && x.GetDriverPageId() == y.GetDriverPageId() && x.GetFrameId() == y.GetFrameId() &&
		actions.NextClickOrdinal(before.GetAction().GetClick(), after.GetAction().GetClick(), a.at, b.at)
}

func timelineWorkflowAction(entry *bastimeline.TimelineEntry, index int) (*basactions.ActionDefinition, error) {
	action := proto.CloneOf(entry.GetAction())
	if input := action.GetInput(); input != nil && (entry.GetContext().GetNeedsConfirmation() || input.Value == "" && entry.GetContext().GetSource() == basbase.RecordingSource_RECORDING_SOURCE_AUTO) {
		input.Value = inputReference(index)
		input.ClearFirst = proto.Bool(true)
	}
	if nav := action.GetNavigate(); nav != nil && (entry.GetContext().GetNeedsConfirmation() || !safeRecordingURL(nav.Url)) {
		return nil, fmt.Errorf("choose a public replacement URL without credentials, tokens, query or fragment")
	}
	actions.SetRecordedGestureTrace(action.GetGesture())
	if action.Metadata == nil {
		action.Metadata = &basactions.ActionMetadata{}
	}
	if action.Metadata.Label == nil {
		label := enums.ActionTypeToString(action.Type)
		action.Metadata.Label = &label
	}
	return action, nil
}

func validateTimelineStepPage(step timelineWorkflowStep, page *domain.Page, index int, at time.Time) error {
	if page == nil {
		return nil
	}
	if !page.CreatedAt.IsZero() && !at.IsZero() && at.Before(page.CreatedAt) {
		return fmt.Errorf("recorded entry %d: target page %q did not exist yet", index+1, page.ID)
	}
	if page.Status == domain.PageStatusClosed && (page.ClosedAt == nil || at.IsZero() || !at.Before(*page.ClosedAt)) {
		return fmt.Errorf("recorded entry %d: target page %q is not replayable", index+1, page.ID)
	}
	return nil
}

type timelinePageState struct {
	pages  map[string]*domain.Page
	open   []string
	active string
	closed []*domain.Page
}

func newTimelinePageState(pages []*domain.Page, steps []timelineWorkflowStep) *timelinePageState {
	s := &timelinePageState{pages: make(map[string]*domain.Page)}
	for _, p := range pages {
		if p != nil {
			s.pages[p.ID.String()] = p
			if p.Status == domain.PageStatusClosed && p.ClosedAt != nil {
				s.closed = append(s.closed, p)
			}
		}
	}
	slices.SortFunc(s.closed, func(a, b *domain.Page) int { return a.ClosedAt.Compare(*b.ClosedAt) })
	if len(steps) > 0 {
		s.active = steps[0].page
		s.open = []string{s.active}
	}
	return s
}

func (s *timelinePageState) transition(index int, previous, next timelineWorkflowStep, appendNode func(*basactions.ActionDefinition)) error {
	if err := s.applyClosures(index, previous.at, next.at, appendNode); err != nil {
		return err
	}
	if next.page == s.active {
		return nil
	}
	if tab := pageIndex(s.open, next.page); tab >= 0 {
		appendNode(tabSwitchAction(basactions.TabSwitchAction_TAB_SWITCH_ACTION_SWITCH, int32(tab), ""))
		s.active = next.page
		return nil
	}
	p := s.pages[next.page]
	if p == nil {
		return fmt.Errorf("recorded entry %d: target page %q is not replayable", index+1, next.page)
	}
	if p.OpenerID != nil {
		createdByPrevious := index > 0 && previous.page == p.OpenerID.String() && (previous.kind == basactions.ActionType_ACTION_TYPE_CLICK || previous.kind == basactions.ActionType_ACTION_TYPE_KEYBOARD) && !p.CreatedAt.IsZero() && !previous.at.IsZero() && !next.at.IsZero() && p.CreatedAt.After(previous.at) && p.CreatedAt.Before(next.at)
		if !createdByPrevious {
			return fmt.Errorf("recorded entry %d: popup page %q has ambiguous opener timing", index+1, next.page)
		}
		s.open = append(s.open, next.page)
		appendNode(tabSwitchAction(basactions.TabSwitchAction_TAB_SWITCH_ACTION_SWITCH, int32(len(s.open)-1), ""))
		s.active = next.page
		return nil
	}
	url := next.url
	if url == "" {
		url = p.URL
	}
	if !safeRecordingURL(url) {
		return fmt.Errorf("recorded entry %d: choose a public URL for the new tab", next.index+1)
	}
	s.open = append(s.open, next.page)
	appendNode(tabSwitchAction(basactions.TabSwitchAction_TAB_SWITCH_ACTION_OPEN, 0, url))
	s.active = next.page
	return nil
}

func (s *timelinePageState) applyClosures(index int, previousAt, currentAt time.Time, appendNode func(*basactions.ActionDefinition)) error {
	if index <= 0 {
		return nil
	}
	if previousAt.IsZero() || currentAt.IsZero() {
		for _, p := range s.closed {
			if pageIndex(s.open, p.ID.String()) >= 0 {
				return fmt.Errorf("recorded close for page %q is ambiguous relative to entry %d", p.ID, index+1)
			}
		}
		return nil
	}
	var prior time.Time
	for _, p := range s.closed {
		id := p.ID.String()
		closed := *p.ClosedAt
		if closed.After(currentAt) {
			continue
		}
		tab := pageIndex(s.open, id)
		if tab < 0 {
			continue
		}
		if closed.Equal(prior) {
			return fmt.Errorf("recorded tab closes share an ambiguous timestamp before entry %d", index+1)
		}
		prior = closed
		if !closed.After(previousAt) || !closed.Before(currentAt) {
			return fmt.Errorf("recorded close for page %q is ambiguous relative to entry %d", id, index+1)
		}
		if len(s.open) == 1 {
			return fmt.Errorf("recorded close would remove the last replay tab before entry %d", index+1)
		}
		appendNode(tabSwitchAction(basactions.TabSwitchAction_TAB_SWITCH_ACTION_CLOSE, int32(tab), ""))
		s.open = append(s.open[:tab], s.open[tab+1:]...)
		if s.active == id {
			if tab >= len(s.open) {
				tab = len(s.open) - 1
			}
			s.active = s.open[tab]
		}
	}
	return nil
}
