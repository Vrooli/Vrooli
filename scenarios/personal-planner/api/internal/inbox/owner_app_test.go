package inbox

import (
	"testing"
	"time"

	"personal-planner/internal/portfolioread"
	"personal-planner/internal/sourceintake"
)

// Every row that names an owner route also names the app that owns it, so the
// handler can resolve where it opens; Planner's own work has neither.
func TestInboxRowsNameTheAppThatOwnsTheirRoute(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	portfolio := portfolioItem(portfolioread.ActionableEvent{ID: "e1", Title: "Approve", Action: "Approve", At: now,
		OwnerRoute: "/content?draftId=d1", OwnerApp: sourceintake.ContentDeskSource}, now)
	if portfolio.SourceID != SourcePortfolio || portfolio.OwnerApp != sourceintake.ContentDeskSource || portfolio.OwnerRoute != "/content?draftId=d1" {
		t.Fatalf("portfolio row = %+v", portfolio)
	}
	request := sourceItem(sourceintake.Entry{ID: "i1", State: "pending", Intent: sourceintake.Intent{
		Source: sourceintake.Reference{AppID: sourceintake.AgentManagerSource}, OwnerRoute: "/runs/r1"}}, "2026-12-18")
	if request.OwnerApp != sourceintake.AgentManagerSource || request.OwnerRoute != "/runs/r1" {
		t.Fatalf("source request = %+v", request)
	}
}
