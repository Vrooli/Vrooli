package metricshttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/gorilla/mux"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	lpbsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/landing_page_business_suite_v1connect"
	"google.golang.org/protobuf/types/known/timestamppb"
	"landing-page-business-suite-api/internal/analytics"
	metrics "landing-page-business-suite-api/internal/metrics"
)

type ConnectDependencies struct {
	Tracker      EventTracker
	Reader       AnalyticsReader
	Traffic      TrafficReader
	Revenue      RevenueReader
	TestCommerce bool
}

type RevenueReader interface {
	GetAdminRevenue() (*metrics.AdminRevenue, error)
}

type RevenueSummaryReader interface {
	GetRevenueSummary() (*metrics.RevenueSummary, error)
}

// seam: interface
// EventTracker records an idempotent analytics event. The production service
// is wired once by the API composition root; tests use a narrow fake.
type EventTracker interface {
	TrackEvent(metrics.Event) error
}

// seam: interface
// AnalyticsReader supplies reporting projections without exposing persistence
// details to the generated transport.
type AnalyticsReader interface {
	GetAnalyticsSummary(time.Time, time.Time) (*metrics.AnalyticsSummary, error)
	GetVariantStats(time.Time, time.Time, string) ([]metrics.VariantStats, error)
}

type TrafficReader interface {
	GetTrafficBreakdown(string, time.Time, time.Time, int, bool) (*metrics.TrafficBreakdown, error)
	GetTrafficSeries(string, time.Time, time.Time, string) (*metrics.TrafficSeries, error)
}

type ConnectHandler struct{ deps ConnectDependencies }

func NewConnectHandler(deps ConnectDependencies) *ConnectHandler { return &ConnectHandler{deps: deps} }

func (h *ConnectHandler) TrackEvent(_ context.Context, request *connect.Request[lpbsv1.TrackEventRequest]) (*connect.Response[lpbsv1.TrackEventResponse], error) {
	input := request.Msg
	slug := strings.TrimSpace(input.GetVariantSlug())
	if slug == "" {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("variant_slug is required"))
	}
	var data map[string]interface{}
	if input.GetEventData() != nil {
		data = input.GetEventData().AsMap()
	}
	referrerHost := ""
	if parsed, err := url.Parse(input.GetReferrer()); err == nil && parsed.Hostname() != "" {
		referrerHost = parsed.Hostname()
	}
	dimensions := analytics.Enrich(&http.Request{Header: request.Header(), RemoteAddr: request.Peer().Addr}, input.GetReferrer())
	if dimensions.ReferrerHost == "" {
		dimensions.ReferrerHost = referrerHost
	}
	trafficClass := analytics.ClassifyTraffic(request.Header().Get("User-Agent"), request.Header().Get("Cookie"), request.Header().Get("X-LPBS-Internal"))
	if _, acquisition := data["commerce_site"]; acquisition {
		if !h.deps.TestCommerce {
			return nil, connect.NewError(connect.CodePermissionDenied, errors.New("test commerce acquisition is unavailable"))
		}
		if err := validateTestCommerceAcquisition(request.Peer().Addr, trafficClass, input, data); err != nil {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
	}
	if err := h.deps.Tracker.TrackEvent(metrics.Event{EventType: input.GetEventType(), VariantSlug: slug, EventData: data, SessionID: input.GetSessionId(), VisitorID: input.GetVisitorId(), EventID: input.GetEventId(), ReferrerHost: dimensions.ReferrerHost, ReferrerKind: dimensions.ReferrerKind, DeviceClass: dimensions.DeviceClass, CountryCode: dimensions.CountryCode, UTMSource: input.GetUtmSource(), UTMMedium: input.GetUtmMedium(), UTMCampaign: input.GetUtmCampaign(), UTMContent: input.GetUtmContent(), LandingPath: input.GetLandingPath(), TrafficClass: trafficClass}); err != nil {
		var validation *metrics.ValidationError
		if errors.As(err, &validation) {
			return nil, connect.NewError(connect.CodeInvalidArgument, err)
		}
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("track event: %w", err))
	}
	return connect.NewResponse(&lpbsv1.TrackEventResponse{Success: true, Message: "Event tracked successfully"}), nil
}

func validateTestCommerceAcquisition(peer, trafficClass string, event *lpbsv1.TrackEventRequest, data map[string]interface{}) error {
	host, _, err := net.SplitHostPort(peer)
	if err != nil {
		host = peer
	}
	visit, visitErr := uuid.Parse(event.GetSessionId())
	site, _ := data["commerce_site"].(string)
	offer, _ := data["commerce_offer"].(string)
	version, _ := data["commerce_version"].(string)
	versionNumber, versionErr := strconv.Atoi(version)
	if !net.ParseIP(host).IsLoopback() || trafficClass != "internal" || event.GetVariantSlug() != "test-commerce" ||
		visitErr != nil || visit.String() != event.GetSessionId() || !commerceAcquisitionSlug(site) || !commerceAcquisitionSlug(offer) ||
		versionErr != nil || versionNumber < 1 || strconv.Itoa(versionNumber) != version ||
		event.GetLandingPath() != "/services/"+offer ||
		event.GetEventId() != "commerce:"+event.GetEventType()+":"+visit.String() {
		return errors.New("test commerce acquisition requires a scoped loopback event with canonical site, offer, route and visit")
	}
	if event.GetEventType() != "page_view" && (event.GetEventType() != "click" || data["element_type"] != "cta") {
		return errors.New("test commerce acquisition supports offer views and checkout CTA clicks")
	}
	return nil
}

func commerceAcquisitionSlug(value string) bool {
	return len(value) > 0 && len(value) <= 100 && value[0] != '-' && value[len(value)-1] != '-' &&
		strings.IndexFunc(value, func(r rune) bool { return r != '-' && (r < 'a' || r > 'z') && (r < '0' || r > '9') }) < 0
}

func (h *ConnectHandler) GetAnalyticsSummary(_ context.Context, request *connect.Request[lpbsv1.GetAnalyticsSummaryRequest]) (*connect.Response[lpbsv1.AnalyticsSummary], error) {
	start, end, err := analyticsDates(request.Msg.GetStartDate(), request.Msg.GetEndDate(), request.Msg.GetWindowDays())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, err)
	}
	summary, err := h.deps.Reader.GetAnalyticsSummary(start, end)
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("get analytics summary: %w", err))
	}
	return connect.NewResponse(summaryProto(summary)), nil
}

// analyticsDates preserves explicit date ranges and the historical seven-day
// default, while honoring the window_days field used by dashboard clients.
func analyticsDates(start, end string, windowDays int32) (time.Time, time.Time, error) {
	if start != "" || end != "" {
		from, to := dates(start, end)
		return from, to, nil
	}
	if windowDays == 0 {
		windowDays = 7
	}
	if windowDays != 7 && windowDays != 30 && windowDays != 90 {
		return time.Time{}, time.Time{}, fmt.Errorf("window_days must be 7, 30, or 90")
	}
	to := time.Now()
	return to.AddDate(0, 0, -int(windowDays)), to, nil
}

func (h *ConnectHandler) GetVariantStats(_ context.Context, request *connect.Request[lpbsv1.GetVariantStatsRequest]) (*connect.Response[lpbsv1.GetVariantStatsResponse], error) {
	start, end := dates(request.Msg.GetStartDate(), request.Msg.GetEndDate())
	stats, err := h.deps.Reader.GetVariantStats(start, end, request.Msg.GetVariant())
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("get variant stats: %w", err))
	}
	result := make([]*lpbsv1.VariantStats, 0, len(stats))
	for _, stat := range stats {
		result = append(result, statProto(stat))
	}
	return connect.NewResponse(&lpbsv1.GetVariantStatsResponse{StartDate: start.Format("2006-01-02"), EndDate: end.Format("2006-01-02"), Stats: result}), nil
}

func (h *ConnectHandler) GetTrafficBreakdown(_ context.Context, request *connect.Request[lpbsv1.GetTrafficBreakdownRequest]) (*connect.Response[lpbsv1.GetTrafficBreakdownResponse], error) {
	start, end := dates(request.Msg.GetStartDate(), request.Msg.GetEndDate())
	if h.deps.Traffic == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("traffic reader is unavailable"))
	}
	result, err := h.deps.Traffic.GetTrafficBreakdown(strings.ToLower(request.Msg.GetDimension().String()), start, end, int(request.Msg.GetLimit()), request.Msg.GetFirstVisitsOnly())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("get traffic breakdown: %w", err))
	}
	rows := make([]*lpbsv1.TrafficBreakdownRow, 0, len(result.Rows))
	for _, row := range result.Rows {
		rows = append(rows, &lpbsv1.TrafficBreakdownRow{Key: row.Key, Label: row.Label, Visitors: row.Sessions, Conversions: row.Conversions, RevenueMinor: row.RevenueMinor, Share: row.Share, FirstPaidSuiteAccounts: row.FirstPaidSuiteAccounts})
	}
	return connect.NewResponse(&lpbsv1.GetTrafficBreakdownResponse{FirstVisitsOnly: result.FirstVisitsOnly, Rows: rows, TotalVisitors: result.TotalSessions, OtherVisitors: result.OtherVisitors, Exhaustive: result.Exhaustive, Currency: result.Currency, ObservedAt: timestamppb.New(result.ObservedAt)}), nil
}

func (h *ConnectHandler) GetTrafficSeries(_ context.Context, request *connect.Request[lpbsv1.GetTrafficSeriesRequest]) (*connect.Response[lpbsv1.GetTrafficSeriesResponse], error) {
	start, end := dates(request.Msg.GetStartDate(), request.Msg.GetEndDate())
	if h.deps.Traffic == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("traffic reader is unavailable"))
	}
	result, err := h.deps.Traffic.GetTrafficSeries(request.Msg.GetMetric(), start, end, request.Msg.GetBucket())
	if err != nil {
		return nil, connect.NewError(connect.CodeInvalidArgument, fmt.Errorf("get traffic series: %w", err))
	}
	points := make([]*lpbsv1.TrafficSeriesPoint, 0, len(result.Points))
	for _, point := range result.Points {
		points = append(points, &lpbsv1.TrafficSeriesPoint{BucketStart: point.BucketStart.Format(time.RFC3339), Value: point.Value})
	}
	return connect.NewResponse(&lpbsv1.GetTrafficSeriesResponse{Points: points, Unit: result.Unit, ObservedAt: timestamppb.New(result.ObservedAt)}), nil
}

func (h *ConnectHandler) GetRevenue(_ context.Context, _ *connect.Request[lpbsv1.GetAdminRevenueRequest]) (*connect.Response[lpbsv1.AdminRevenue], error) {
	if h.deps.Revenue == nil {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("revenue reader is unavailable"))
	}
	revenue, err := h.deps.Revenue.GetAdminRevenue()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("get admin revenue: %w", err))
	}
	result := &lpbsv1.AdminRevenue{Mrr: revenue.MRR, MrrUnit: revenue.MRRUnit, Today: revenue.Today, TodayUnit: revenue.TodayUnit, Currency: revenue.Currency, SampleSize: revenue.SampleSize}
	if revenue.ObservedAt != nil {
		result.ObservedAt = timestamppb.New(*revenue.ObservedAt)
	}
	return connect.NewResponse(result), nil
}

func (h *ConnectHandler) GetRevenueSummary(_ context.Context, _ *connect.Request[lpbsv1.GetRevenueSummaryRequest]) (*connect.Response[lpbsv1.RevenueSummary], error) {
	reader, ok := h.deps.Revenue.(RevenueSummaryReader)
	if !ok {
		return nil, connect.NewError(connect.CodeFailedPrecondition, fmt.Errorf("revenue summary reader is unavailable"))
	}
	summary, err := reader.GetRevenueSummary()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, fmt.Errorf("get revenue summary: %w", err))
	}
	result := &lpbsv1.RevenueSummary{
		ContractVersion: summary.ContractVersion, UnclassifiedSubscriptions: summary.UnclassifiedSubscriptions,
		UnclassifiedCheckoutsWindow: summary.UnclassifiedCheckoutsWindow, UnverifiedLiveCheckoutsWindow: summary.UnverifiedLiveCheckoutsWindow,
		Currency: summary.Currency, MrrMinor: summary.MRRMinor, RevenueTodayMinor: summary.RevenueTodayMinor,
		RevenueWindowMinor: summary.RevenueWindowMinor, ActiveSubscriptions: summary.ActiveSubscriptions,
		SubscriptionsChurnedWindow: summary.SubscriptionsChurnedWindow, ChurnRatePercent: summary.ChurnRatePercent,
		CreditBalanceTotal: summary.CreditBalanceTotal, CreditBurnedWindow: summary.CreditBurnedWindow,
		UsageRecordsWindow: summary.UsageRecordsWindow, SampleSize: summary.SampleSize,
		TrialsWithoutPaymentMethod: summary.TrialsWithoutPaymentMethod,
		MrrUnit:                    summary.MRRUnit, RevenueTodayUnit: summary.RevenueTodayUnit,
		RevenueWindowUnit: summary.RevenueWindowUnit, CreditUnit: summary.CreditUnit,
		CurrencyExcludedCount: summary.CurrencyExcludedCount, CostMicros: summary.CostMicros, CostUnit: summary.CostUnit,
	}
	for _, line := range summary.RevenueByLine {
		result.RevenueByLine = append(result.RevenueByLine, &lpbsv1.RevenueLine{Key: line.Key, Label: line.Label, AmountMinor: line.AmountMinor, Transactions: line.Transactions})
	}
	if summary.ObservedAt != nil {
		result.ObservedAt = timestamppb.New(*summary.ObservedAt)
	}
	return connect.NewResponse(result), nil
}

func dates(start, end string) (time.Time, time.Time) {
	now := time.Now()
	from := now.AddDate(0, 0, -7)
	if parsed, err := time.Parse("2006-01-02", start); err == nil {
		from = parsed
	}
	if parsed, err := time.Parse("2006-01-02", end); err == nil {
		// Date-only requests include the complete end date. Without this,
		// `end_date=YYYY-MM-DD` silently excludes every event after midnight.
		now = parsed.AddDate(0, 0, 1).Add(-time.Microsecond)
	}
	return from, now
}

func statProto(stat metrics.VariantStats) *lpbsv1.VariantStats {
	return &lpbsv1.VariantStats{VariantSlug: stat.VariantSlug, VariantName: stat.VariantName, Views: stat.Views, CtaClicks: stat.CTAClicks, Conversions: stat.Conversions, Downloads: stat.Downloads, Exposures: stat.Exposures, ConversionRate: stat.ConversionRate}
}

func summaryProto(summary *metrics.AnalyticsSummary) *lpbsv1.AnalyticsSummary {
	if summary == nil {
		return &lpbsv1.AnalyticsSummary{}
	}
	stats := make([]*lpbsv1.VariantStats, 0, len(summary.VariantStats))
	for _, stat := range summary.VariantStats {
		stats = append(stats, statProto(stat))
	}
	result := &lpbsv1.AnalyticsSummary{TotalVisitors: summary.TotalVisitors, TotalDownloads: summary.TotalDownloads, VariantStats: stats, ContractVersion: "analytics-summary.v1", Exclusions: &lpbsv1.TrafficExclusions{BotEvents: summary.BotEvents, InternalEvents: summary.InternalEvents}}
	if summary.TopCTA != "" {
		result.TopCta = &summary.TopCTA
		result.TopCtaCtr = &summary.TopCTACTR
	}
	if summary.ObservedAt != nil {
		result.ObservedAt = timestamppb.New(*summary.ObservedAt)
	}
	return result
}

func RegisterConnectRoutes(router *mux.Router, deps ConnectDependencies, requireAdmin func(http.HandlerFunc) http.HandlerFunc) {
	_, service := lpbsconnect.NewMetricsServiceHandler(NewConnectHandler(deps))
	_, revenueService := lpbsconnect.NewAdminRevenueServiceHandler(NewConnectHandler(deps))
	mount := func(path string, middleware func(http.HandlerFunc) http.HandlerFunc) {
		handler := http.HandlerFunc(service.ServeHTTP)
		if middleware != nil {
			handler = middleware(handler)
		}
		router.Handle(path, handler).Methods(http.MethodPost)
	}
	mount(lpbsconnect.MetricsServiceTrackEventProcedure, nil)
	mount(lpbsconnect.MetricsServiceGetAnalyticsSummaryProcedure, requireAdmin)
	mount(lpbsconnect.MetricsServiceGetVariantStatsProcedure, requireAdmin)
	mount(lpbsconnect.MetricsServiceGetTrafficBreakdownProcedure, requireAdmin)
	mount(lpbsconnect.MetricsServiceGetTrafficSeriesProcedure, requireAdmin)
	revenueHandler := http.HandlerFunc(revenueService.ServeHTTP)
	router.Handle(lpbsconnect.AdminRevenueServiceGetRevenueProcedure, requireAdmin(revenueHandler)).Methods(http.MethodPost)
	router.Handle(lpbsconnect.AdminRevenueServiceGetRevenueSummaryProcedure, requireAdmin(revenueHandler)).Methods(http.MethodPost)
	router.HandleFunc("/api/v1/admin/dashboard/traffic-breakdown", requireAdmin(func(w http.ResponseWriter, r *http.Request) {
		if deps.Traffic == nil {
			http.Error(w, "traffic reader is unavailable", http.StatusPreconditionFailed)
			return
		}
		start, end := dates(r.URL.Query().Get("start_date"), r.URL.Query().Get("end_date"))
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		firstOnly := false
		if value := r.URL.Query().Get("first_visits_only"); value != "" {
			parsed, err := strconv.ParseBool(value)
			if err != nil {
				http.Error(w, "invalid first_visits_only", http.StatusBadRequest)
				return
			}
			firstOnly = parsed
		}
		breakdown, err := deps.Traffic.GetTrafficBreakdown(r.URL.Query().Get("dimension"), start, end, limit, firstOnly)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(breakdown)
	})).Methods(http.MethodGet)
	router.HandleFunc("/api/v1/admin/dashboard/revenue", requireAdmin(func(w http.ResponseWriter, _ *http.Request) {
		if deps.Revenue == nil {
			http.Error(w, "revenue reader is unavailable", http.StatusPreconditionFailed)
			return
		}
		revenue, err := deps.Revenue.GetAdminRevenue()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(revenue)
	})).Methods(http.MethodGet)
	router.HandleFunc("/api/v1/admin/dashboard/revenue/summary", requireAdmin(func(w http.ResponseWriter, _ *http.Request) {
		reader, ok := deps.Revenue.(RevenueSummaryReader)
		if !ok {
			http.Error(w, "revenue summary reader is unavailable", http.StatusPreconditionFailed)
			return
		}
		summary, err := reader.GetRevenueSummary()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(summary)
	})).Methods(http.MethodGet)
}
