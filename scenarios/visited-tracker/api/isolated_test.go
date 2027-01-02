package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/vrooli/api-core/devrouting"
)

func TestCampaignPreviewLease(t *testing.T) {
	handler := campaignPreviewRoutes(devrouting.Workspace{})
	read := func(method, path string, code int, result any) {
		t.Helper()
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(method, path, nil))
		if out.Code != code {
			t.Fatalf("%s %s returned %d, want %d", method, path, out.Code, code)
		}
		if result != nil {
			if err := json.Unmarshal(out.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	const path = "/api/v1/campaigns"
	var list struct{ Campaigns []Campaign }
	read("GET", path, 200, &list)
	if len(list.Campaigns) != 1 || list.Campaigns[0].Name != "new-user" {
		t.Fatalf("unexpected catalog %v", list)
	}
	detail := path + "/" + list.Campaigns[0].ID.String()
	var campaign Campaign
	read("GET", detail, 200, &campaign)
	if len(campaign.TrackedFiles) != 1 || len(campaign.Visits) != 1 || campaign.Visits[0].FileID != campaign.TrackedFiles[0].ID || campaign.CoveragePercent != 100 || campaign.VisitedFiles != 1 {
		t.Fatalf("incomplete campaign %v", campaign)
	}
	for _, order := range []string{"least-visited", "most-stale"} {
		var view struct{ Files []TrackedFile }
		read("GET", detail+"/prioritize/"+order, 200, &view)
		if len(view.Files) != 1 || view.Files[0].ID != campaign.TrackedFiles[0].ID {
			t.Fatalf("wrong %s projection", order)
		}
	}
	read(http.MethodDelete, detail, 405, nil)
	read(http.MethodPost, path, 405, nil)
	read(http.MethodPost, "/api/v1/campaigns/find-or-create", 404, nil)
	handler = campaignPreviewRoutes(devrouting.Workspace{})
	read("GET", detail, 404, nil)
}
