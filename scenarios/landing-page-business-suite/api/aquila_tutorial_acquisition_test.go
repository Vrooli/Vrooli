package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/types/known/structpb"
	"google.golang.org/protobuf/types/known/timestamppb"
	digesthttp "landing-page-business-suite-api/handlers/digest"
	metricshttp "landing-page-business-suite-api/handlers/metrics"
	metrics "landing-page-business-suite-api/internal/metrics"
)

func TestAquilaCampaignAcquisitionJoinsRenderedViewsToDeliberateCodeSelections(t *testing.T) {
	db, service := setupMetricsTestDB(t)
	ctx := t.Context()
	const route, source, medium, campaign = "/apps/aquila", "vrooli-blog", "owned", "aquila-launch-2026-09-17"
	const fingerprint = "aquila-test-weights"
	revision := strings.Repeat("a", 64)
	otherRevision := strings.Repeat("b", 64)
	unknownRevision := strings.Repeat("c", 64)
	for _, visitor := range []string{"reader", "cta-only", "other-revision", "internal", "bot", "wrong-tag", "older-reader", "video-viewer"} {
		if _, err := service.RecordPresentationExposure(ctx, visitor, "control", revision, route, "en", "private-digest", fingerprint); err != nil {
			t.Fatal(err)
		}
	}

	mux := http.NewServeMux()
	metricsPath, tracker := lpbsconnect.NewMetricsServiceHandler(metricshttp.NewConnectHandler(metricshttp.ConnectDependencies{Tracker: service}))
	digestPath, digestHandler := lpbsconnect.NewBusinessDigestServiceHandler(digesthttp.New(service))
	mux.Handle(metricsPath, tracker)
	mux.Handle(digestPath, digestHandler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := lpbsconnect.NewMetricsServiceClient(server.Client(), server.URL)
	digest := lpbsconnect.NewBusinessDigestServiceClient(server.Client(), server.URL)

	send := func(event *lpbsv1.TrackEventRequest, data map[string]any) {
		t.Helper()
		var err error
		event.EventData, err = structpb.NewStruct(data)
		if err != nil {
			t.Fatal(err)
		}
		req := connect.NewRequest(event)
		req.Header().Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Chrome/130.0")
		if event.GetVisitorId() == "internal" {
			req.Header().Set("X-LPBS-Internal", "1")
		}
		if event.GetVisitorId() == "bot" {
			req.Header().Set("User-Agent", "Googlebot")
		}
		if response, err := client.TrackEvent(ctx, req); err != nil || !response.Msg.GetSuccess() {
			t.Fatalf("ingest event %s: %v", event.GetEventId(), err)
		}
	}
	view := func(id, visitor, session, rev string) {
		t.Helper()
		event := &lpbsv1.TrackEventRequest{EventId: id, EventType: "page_view", VariantSlug: "control", VisitorId: visitor, SessionId: session, UtmSource: source, UtmMedium: medium, UtmCampaign: campaign, LandingPath: route}
		switch visitor {
		case "wrong-tag":
			event.UtmSource = "other-source"
		case "video-viewer":
			event.UtmSource = "vrooli-video"
		}
		send(event, map[string]any{"presentation_ready": true, "route": route, "revision": rev, "weight_fingerprint": fingerprint})
	}
	action := func(id, visitor, session, rev, element, artifact string, eventRoute string) {
		t.Helper()
		event := &lpbsv1.TrackEventRequest{EventId: id, EventType: "click", VariantSlug: "control", VisitorId: visitor, SessionId: session, UtmSource: source, UtmMedium: medium, UtmCampaign: campaign, LandingPath: route}
		if id == "video-code" || id == "misattributed-blog-preview" {
			event.UtmSource = "vrooli-video"
		}
		send(event, map[string]any{"element_type": element, "artifact_id": artifact, "route": eventRoute, "revision": rev})
	}

	for _, reader := range []struct{ visitor, session, rev string }{
		{"reader", "first-session", revision}, {"reader", "repeat-session", revision}, {"cta-only", "cta-session", revision}, {"other-revision", "other-session", otherRevision},
		{"internal", "internal-session", revision}, {"bot", "bot-session", revision}, {"wrong-tag", "wrong-tag-session", revision}, {"unverified", "unverified-session", revision},
		{"older-reader", "older-session", revision}, {"video-viewer", "video-session", revision},
	} {
		view(reader.session+"-view", reader.visitor, reader.session, reader.rev)
	}
	action("reader-first", "reader", "first-session", revision, "artifact_preview", "code", route)
	action("reader-first", "reader", "first-session", revision, "artifact_preview", "code", route)
	action("reader-repeat", "reader", "repeat-session", revision, "artifact_preview", "code", route)
	action("video-code", "video-viewer", "video-session", revision, "artifact_preview", "code", route)
	action("video-code", "video-viewer", "video-session", revision, "artifact_preview", "code", route)
	action("misattributed-blog-preview", "cta-only", "cta-session", revision, "artifact_preview", "code", route)
	action("generic-cta", "cta-only", "cta-session", revision, "cta", "code", route)
	action("other-artifact", "cta-only", "cta-session", revision, "artifact_preview", "plan", route)
	action("wrong-route", "cta-only", "cta-session", revision, "artifact_preview", "code", "/")
	action("wrong-session", "cta-only", "other-visit", revision, "artifact_preview", "code", route)
	action("out-of-order", "cta-only", "cta-session", revision, "artifact_preview", "code", route)
	action("wrong-revision", "other-revision", "other-session", revision, "artifact_preview", "code", route)
	action("orphan-preview", "orphan", "orphan-session", unknownRevision, "artifact_preview", "code", route)
	action("older-preview", "older-reader", "older-session", revision, "artifact_preview", "code", route)
	for _, excluded := range []string{"internal", "bot", "wrong-tag", "unverified"} {
		action(excluded+"-action", excluded, excluded+"-session", revision, "artifact_preview", "code", route)
	}
	if _, err := db.Exec(`
		UPDATE metrics_events SET created_at = (SELECT created_at FROM metrics_events WHERE event_id = 'cta-session-view') - interval '1 second' WHERE event_id = 'out-of-order';
		UPDATE metrics_events SET created_at = (SELECT created_at FROM metrics_events WHERE event_id = 'first-session-view') WHERE event_id = 'reader-first';
		UPDATE metrics_events SET created_at = created_at - interval '10 days' WHERE session_id = 'older-session';
		UPDATE experiment_exposures SET first_seen_at = first_seen_at - interval '10 days' WHERE visitor_id = 'older-reader';
		UPDATE metrics_events SET created_at = (SELECT created_at FROM metrics_events WHERE event_id = 'repeat-session-view') WHERE event_id = 'reader-repeat';
	`); err != nil {
		t.Fatal(err)
	}

	for _, days := range []int32{7, 30} {
		response, err := digest.GetBusinessDigest(ctx, connect.NewRequest(&lpbsv1.GetBusinessDigestRequest{WindowDays: days}))
		if err != nil {
			t.Fatal(err)
		}
		key := func(placement, revision string) string {
			return "artifact-preview:" + placement + ":" + medium + ":" + campaign + ":" + route + ":" + revision + ":code"
		}
		want := map[string][2]int64{key(source, revision): {2, 1}, key(source, otherRevision): {1, 0}, key("vrooli-video", revision): {1, 1}}
		if days == 30 {
			want[key(source, revision)] = [2]int64{3, 2}
		}
		for _, count := range response.Msg.GetCommerceFunnels() {
			if !strings.HasPrefix(count.GetKey(), "artifact-preview:") {
				continue
			}
			counts, exists := want[count.GetKey()]
			steps := count.GetSteps()
			if !exists || len(steps) != 2 || steps[0].GetValue() != counts[0] || steps[1].GetValue() != counts[1] || steps[1].GetDenominator() != counts[0] || steps[1].GetDenominatorKey() != "rendered_visitors" {
				t.Fatalf("unexpected tutorial result: %v", count)
			}
			delete(want, count.GetKey())
			t.Logf("%d days: %s = %d eligible rendered visitors, %d deliberate unique code previews", days, count.GetKey(), counts[0], counts[1])
		}
		if len(want) != 0 || response.Msg.GetCtaClicks() != 1 {
			t.Fatalf("missing tutorial revisions %v or unexpected CTA count %d", want, response.Msg.GetCtaClicks())
		}
		t.Logf("%d days: no row without an eligible rendered denominator and only 1 generic CTA", days)
	}
	t.Log("chronology: the earlier preview was excluded and previews at the exact view timestamp were retained")
	release := time.Now().UTC().Truncate(time.Second).AddDate(0, 0, -16)
	request := func(start time.Time) *connect.Request[lpbsv1.GetBusinessDigestRequest] {
		return connect.NewRequest(&lpbsv1.GetBusinessDigestRequest{WindowDays: 7, AquilaReleaseAt: timestamppb.New(start)})
	}
	response, err := digest.GetBusinessDigest(ctx, request(release))
	if err != nil {
		t.Fatal(err)
	}
	acquisition := response.Msg.GetAquilaAcquisition()
	window, placements := acquisition.GetWindow(), acquisition.GetPlacements()
	if !window.GetStart().AsTime().Equal(release) || !window.GetEnd().AsTime().Equal(release.AddDate(0, 0, 7)) || window.GetDays() != 7 {
		t.Fatalf("wrong publication window: %v", window)
	}
	if len(placements) != 1 || placements[0].GetKey() != "artifact-preview:"+source+":"+medium+":"+campaign+":"+route+":"+revision+":code" {
		t.Fatalf("expected only the older blog visit: %v", placements)
	}
	steps := placements[0].GetSteps()
	if len(steps) != 2 || steps[0].GetValue() != 1 || steps[1].GetValue() != 1 {
		t.Fatalf("expected one rendered visit and one deliberate preview: %v", steps)
	}
	if _, err := digest.GetBusinessDigest(ctx, request(time.Now())); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("expected incomplete publication window to be rejected: %v", err)
	}
}

func TestAquilaPreviewEventIDDoesNotCollideWithAnOrdinaryCTA(t *testing.T) {
	now := time.Unix(100, 0)
	click := metrics.Event{SessionID: "session", EventType: "click", VariantSlug: "control", EventData: map[string]any{"element_type": "cta"}}
	ctaID := metrics.GenerateEventIDAt(click, now)
	click.EventData = map[string]any{"element_type": "artifact_preview", "route": "/apps/aquila", "revision": "revision", "artifact_id": "code"}
	codeID := metrics.GenerateEventIDAt(click, now)
	click.EventData["artifact_id"] = "plan"
	planID := metrics.GenerateEventIDAt(click, now)
	if ctaID == codeID || planID == codeID {
		t.Fatal("a same-second CTA or other artifact would overwrite the code preview")
	}
	click.EventData["artifact_id"] = "code"
	click.VisitorID = "new-visitor"
	if metrics.GenerateEventIDAt(click, now) == codeID {
		t.Fatal("an identity change within the same session would overwrite the code preview")
	}
}
