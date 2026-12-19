package portfolioread

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Portfolio owner-work contract values Planner accepts.
const (
	OwnerWorkContract = "portfolio.owner-work"
	OwnerWorkVersion  = 1
	// ContentDeskSourceID is Content Desk's source id in owner work.
	ContentDeskSourceID = "content-desk"
	// ApprovedOwnerPrivacyClass is the only owner metadata Marketing approves
	// for use outside Content Desk.
	ApprovedOwnerPrivacyClass = "internal_project_metadata"
)

// contentDeskSemanticTypes are the Content Desk work kinds Planner can hold
// time for.
var contentDeskSemanticTypes = []string{"prepare", "review", "approve", "prepare-assets"}

// ContentDeskWork is one open Content Desk owner-work item that Planner may
// take in: complete, fresh, approved metadata with a stable owner route.
type ContentDeskWork struct {
	// SourceItemID is Content Desk's stable work id.
	SourceItemID     string
	Revision         int64
	SourceRevisionID string
	SemanticType     string
	// WantedByDate is a civil date in TimeZone, or empty.
	WantedByDate string
	TimeZone     string
	ObservedAt   time.Time
	// OwnerRoute is Content Desk's route for the work, relative to its app.
	OwnerRoute        string
	CompletionMeaning string
	// EffortMinutes is Portfolio's known effort, when published.
	EffortMinutes   *int
	Line, Milestone string
}

type ownerWorkDocument struct {
	Contract     string             `json:"contract"`
	Version      int                `json:"version"`
	Availability string             `json:"availability"`
	Completeness string             `json:"completeness"`
	SourceStates []ownerSourceState `json:"sourceStates"`
	Items        []ownerWorkItem    `json:"items"`
}

type ownerSourceState struct {
	SourceID     string `json:"sourceId"`
	Availability string `json:"availability"`
	Completeness string `json:"completeness"`
	Freshness    string `json:"freshness"`
}

type ownerWorkItem struct {
	SourceID           string  `json:"sourceId"`
	SourceItemID       string  `json:"sourceItemId"`
	Revision           float64 `json:"revision"`
	SourceRevisionID   string  `json:"sourceRevisionId"`
	SourceFreshness    string  `json:"sourceFreshness"`
	SourceCompleteness string  `json:"sourceCompleteness"`
	OwnerLifecycle     string  `json:"ownerLifecycle"`
	WorkIntent         struct {
		SemanticType string `json:"semanticType"`
		Status       string `json:"status"`
	} `json:"workIntent"`
	EventTime struct {
		Value     *string `json:"value"`
		Meaning   string  `json:"meaning"`
		Precision string  `json:"precision"`
		TimeZone  *string `json:"timeZone"`
	} `json:"eventTime"`
	OwnerRoute      *string `json:"ownerRoute"`
	OwnerRouteState string  `json:"ownerRouteState"`
	OwnerMetadata   *struct {
		CompletionMeaning *string `json:"completionMeaning"`
		ObservedAt        *string `json:"observedAt"`
		PrivacyClass      string  `json:"privacyClass"`
	} `json:"ownerMetadata"`
	Effort *struct {
		State   string `json:"state"`
		Minutes int    `json:"minutes"`
	} `json:"effort"`
	PortfolioRef *struct{ Line, Milestone string } `json:"portfolioRef"`
}

// ContentDeskOwnerWork lists the owner-work items Planner may take in from
// Content Desk. Planner reads only complete, fresh owner work whose Content
// Desk source is itself complete and fresh, and only open items with approved
// metadata, a supported kind and an explicit timezone; a wanted-by date must
// be a civil date. Planner derives the owner route from the stable work id
// (and resolves Content Desk's address itself), so a published route is
// optional, but one that names another item disqualifies it.
func ContentDeskOwnerWork(feed *ScheduleEnvelope) []ContentDeskWork {
	var out []ContentDeskWork
	seen := map[string]bool{}
	for _, item := range contentDeskItems(feed) {
		work, ok := contentDeskWork(item)
		if ok && !seen[work.SourceItemID] {
			seen[work.SourceItemID] = true
			out = append(out, work)
		}
	}
	return out
}

// ContentDeskWithdrawal is Content Desk work its owner withdrew (Portfolio
// relays Content Desk's tombstone as status "withdrawn" at a new revision).
type ContentDeskWithdrawal struct {
	SourceItemID     string
	Revision         int64
	SourceRevisionID string
}

// ContentDeskWithdrawals lists withdrawn Content Desk work in complete, fresh
// owner work, so Planner can withdraw the requests it already took in.
func ContentDeskWithdrawals(feed *ScheduleEnvelope) []ContentDeskWithdrawal {
	var out []ContentDeskWithdrawal
	seen := map[string]bool{}
	for _, item := range contentDeskItems(feed) {
		revision := int64(item.Revision)
		if item.SourceID != ContentDeskSourceID || item.SourceFreshness != "fresh" || item.SourceCompleteness != "complete" ||
			item.OwnerLifecycle != "withdrawn" || item.WorkIntent.Status != "withdrawn" || item.SourceItemID == "" ||
			float64(revision) != item.Revision || revision < 1 || item.SourceRevisionID == "" || seen[item.SourceItemID] {
			continue
		}
		seen[item.SourceItemID] = true
		out = append(out, ContentDeskWithdrawal{SourceItemID: item.SourceItemID, Revision: revision, SourceRevisionID: item.SourceRevisionID})
	}
	return out
}

// contentDeskItems are the owner-work items of a complete, available
// projection whose Content Desk source is available, complete and fresh.
func contentDeskItems(feed *ScheduleEnvelope) []ownerWorkItem {
	if feed == nil || len(feed.OwnerWork) == 0 {
		return nil
	}
	var doc ownerWorkDocument
	if json.Unmarshal(feed.OwnerWork, &doc) != nil || doc.Contract != OwnerWorkContract || doc.Version != OwnerWorkVersion ||
		doc.Availability != "available" || doc.Completeness != "complete" {
		return nil
	}
	source := slices.IndexFunc(doc.SourceStates, func(state ownerSourceState) bool { return state.SourceID == ContentDeskSourceID })
	if source < 0 {
		return nil
	}
	if state := doc.SourceStates[source]; state.Availability != "available" || state.Completeness != "complete" || state.Freshness != "fresh" {
		return nil
	}
	return doc.Items
}

func contentDeskWork(item ownerWorkItem) (ContentDeskWork, bool) {
	meta := item.OwnerMetadata
	revision := int64(item.Revision)
	if item.SourceID != ContentDeskSourceID || item.SourceFreshness != "fresh" || item.SourceCompleteness != "complete" ||
		item.OwnerLifecycle != "open" || item.WorkIntent.Status != "open" ||
		!slices.Contains(contentDeskSemanticTypes, item.WorkIntent.SemanticType) ||
		meta == nil || meta.PrivacyClass != ApprovedOwnerPrivacyClass ||
		item.SourceItemID == "" || url.QueryEscape(item.SourceItemID) != item.SourceItemID ||
		float64(revision) != item.Revision || revision < 1 || item.SourceRevisionID == "" ||
		!contentDeskRoute(item) || meta.ObservedAt == nil || meta.CompletionMeaning == nil ||
		strings.TrimSpace(*meta.CompletionMeaning) == "" || item.EventTime.TimeZone == nil || *item.EventTime.TimeZone == "" {
		return ContentDeskWork{}, false
	}
	observed, err := time.Parse(time.RFC3339Nano, *meta.ObservedAt)
	if err != nil {
		return ContentDeskWork{}, false
	}
	work := ContentDeskWork{
		SourceItemID: item.SourceItemID, Revision: revision, SourceRevisionID: item.SourceRevisionID,
		SemanticType: item.WorkIntent.SemanticType, TimeZone: *item.EventTime.TimeZone, ObservedAt: observed,
		OwnerRoute: "/content?workIntentId=" + item.SourceItemID, CompletionMeaning: strings.TrimSpace(*meta.CompletionMeaning),
	}
	if value := item.EventTime.Value; value != nil {
		if item.EventTime.Meaning != "wanted-by" || item.EventTime.Precision != "date" {
			return ContentDeskWork{}, false
		}
		work.WantedByDate = *value
	}
	if effort := item.Effort; effort != nil && effort.State == "known" && effort.Minutes > 0 {
		minutes := effort.Minutes
		work.EffortMinutes = &minutes
	}
	if ref := item.PortfolioRef; ref != nil {
		work.Line, work.Milestone = ref.Line, ref.Milestone
	}
	return work, true
}

// contentDeskRoute accepts an item with no usable published route, or with
// Content Desk's own local work route for this exact item: http on a
// loopback host with a port, no credentials or fragment, path /content and
// the single query workIntentId=<item>.
func contentDeskRoute(item ownerWorkItem) bool {
	if item.OwnerRoute == nil || *item.OwnerRoute == "" || item.OwnerRouteState == "unavailable" {
		return true
	}
	route, err := url.Parse(*item.OwnerRoute)
	if err != nil || route.Scheme != "http" || (route.Hostname() != "127.0.0.1" && route.Hostname() != "localhost") ||
		route.Port() == "" || route.User != nil || route.Fragment != "" || route.Path != "/content" {
		return false
	}
	query := route.Query()
	return len(query) == 1 && len(query["workIntentId"]) == 1 && query.Get("workIntentId") == item.SourceItemID
}
