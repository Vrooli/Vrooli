package main

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/api-core/devrouting"
)

func TestBoardPreviewUsesOnlyAuthoredSamples(t *testing.T) {
	reg := &Registry{SchemaVersion: "1", Rooms: []Room{{ID: "first"}, {ID: "all", Category: "panorama"}}, Dashboards: map[string][]MetricEntry{
		"first": {{ID: "count", Sample: &Sample{Value: 3}, Value: "private-reading", Trust: TrustValid, Origin: "private-upstream"}},
	}}
	build := boardPreviewRoutes(reg)
	reg.Rooms[0].Title = "private-title"
	handler := build(devrouting.Workspace{})
	request := func(method, path string, code int) []byte {
		t.Helper()
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, httptest.NewRequest(method, "/api/v1/"+path, nil))
		if out.Code != code || strings.Contains(out.Body.String(), "private-") {
			t.Fatalf("unexpected preview response to %s %s (status %d)", method, path, out.Code)
		}
		return out.Body.Bytes()
	}
	request("GET", "board", 200)
	request("GET", "catalogs", 200)
	request("GET", "board-settings", 200)
	request("PUT", "board-settings", 405)
	request("GET", "rooms/missing", 404)
	request("DELETE", "catalogs/rooms/first", 404)
	for _, mode := range []string{"hide", "show"} {
		var panorama RoomReadings
		if err := json.Unmarshal(request("GET", "rooms/all?samples="+mode, 200), &panorama); err != nil {
			t.Fatal(err)
		}
		if len(panorama.Constellations) != 1 || len(panorama.Constellations[0].Readings) != 1 {
			t.Fatal("panorama did not include the other room")
		}
		entry := panorama.Constellations[0].Readings[0]
		if entry.Trust != TrustUnavailable || entry.Value != nil || (entry.Sample == nil) != (mode == "hide") {
			t.Fatalf("unexpected sample provenance in %s view: %+v", mode, entry)
		}
	}
}
