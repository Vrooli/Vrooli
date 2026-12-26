package integrations

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const googleCalendarAPI = "https://www.googleapis.com/calendar/v3"

type HTTPDoer interface {
	Do(*http.Request) (*http.Response, error)
}

type GoogleAdapter struct {
	client               HTTPDoer
	baseURL, accessToken string
}

func NewGoogleAdapter(client HTTPDoer, accessToken string) *GoogleAdapter {
	return &GoogleAdapter{client: client, baseURL: googleCalendarAPI, accessToken: strings.TrimSpace(accessToken)}
}

type ProviderCalendar struct {
	ID, Summary, TimeZone string
	// owner, writer, reader or freeBusyReader.
	AccessRole string
	Primary    bool
	// Shown in the provider's own calendar list.
	Selected bool
}

type ImportedEvent struct {
	RemoteID, SeriesID, OriginalStart, Revision string
	LocalDate, Title, Status, EndDate           string
	Location, Link                              string
	StartAt, EndAt                              time.Time
	StartMinutes, DurationMinutes               int
	Busy                                        bool
}

type CalendarBatch struct {
	Events        []ImportedEvent
	NextSyncToken string
	ResetRequired bool
}

type CalendarWindow struct {
	Start, End time.Time
}

var ErrGoogleSyncResetRequired = errors.New("google calendar sync token is no longer valid; full resync required")
var ErrProviderReauth = errors.New("calendar authorization is expired or missing")
var errCalendarUnavailable = errors.New("calendar is no longer accessible")

type googleEventTime struct{ Date, DateTime, TimeZone string }

func (t googleEventTime) instant() (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339Nano, t.DateTime); err == nil {
		return parsed, nil
	}
	zone, err := time.LoadLocation(t.TimeZone)
	if err != nil || t.TimeZone == "" {
		return time.Time{}, errors.New("event timestamp has no usable timezone")
	}
	return time.ParseInLocation("2006-01-02T15:04:05", t.DateTime, zone)
}

type googleEvent struct {
	ID, Status, Summary, Transparency, RecurringEventID, ETag, EventType string
	Location, HTMLLink                                                   string
	Start, End, OriginalStartTime                                        googleEventTime
}

func (a *GoogleAdapter) ListCalendars(ctx context.Context) ([]ProviderCalendar, error) {
	var out []ProviderCalendar
	pageToken := ""
	for pages := 0; pages < 500; pages++ {
		query := url.Values{"maxResults": {"250"}, "showDeleted": {"false"}, "fields": {"nextPageToken,items(id,summary,timeZone,primary,accessRole,selected)"}}
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		var page struct {
			Items         []ProviderCalendar `json:"items"`
			NextPageToken string             `json:"nextPageToken"`
		}
		if err := a.get(ctx, "/users/me/calendarList", query, &page); err != nil {
			return nil, err
		}
		out = append(out, page.Items...)
		if page.NextPageToken == "" {
			return out, nil
		}
		pageToken = page.NextPageToken
	}
	return nil, errors.New("google calendar list exceeded the pagination limit")
}

func (a *GoogleAdapter) ListEvents(ctx context.Context, calendarID, syncToken string, window CalendarWindow) (CalendarBatch, error) {
	if strings.TrimSpace(calendarID) == "" {
		return CalendarBatch{}, fmt.Errorf("calendar id is required")
	}
	pageToken := ""
	result := CalendarBatch{}
	for pages := 0; pages < 500; pages++ {
		query := url.Values{
			"maxResults": {"250"}, "singleEvents": {"true"}, "showDeleted": {"true"},
			"fields": {"nextPageToken,nextSyncToken,items(id,status,summary,location,htmlLink,transparency,recurringEventId,etag,eventType,start,end,originalStartTime)"},
		}
		if syncToken != "" {
			query.Set("syncToken", syncToken)
		} else if !window.Start.IsZero() && !window.End.IsZero() {
			query.Set("timeMin", window.Start.Format(time.RFC3339))
			query.Set("timeMax", window.End.Format(time.RFC3339))
		}
		if pageToken != "" {
			query.Set("pageToken", pageToken)
		}
		var page struct {
			Items         []googleEvent `json:"items"`
			NextPageToken string        `json:"nextPageToken"`
			NextSyncToken string        `json:"nextSyncToken"`
		}
		if err := a.get(ctx, "/calendars/"+url.PathEscape(calendarID)+"/events", query, &page); err != nil {
			if errors.Is(err, ErrGoogleSyncResetRequired) {
				result.ResetRequired = true
			}
			return result, err
		}
		for _, item := range page.Items {
			event, err := normalizeGoogleEvent(item)
			if err != nil {
				return CalendarBatch{}, err
			}
			result.Events = append(result.Events, event)
		}
		if page.NextPageToken != "" {
			pageToken = page.NextPageToken
			continue
		}
		result.NextSyncToken = page.NextSyncToken
		if result.NextSyncToken == "" {
			return CalendarBatch{}, errors.New("google calendar response has no final sync token")
		}
		return result, nil
	}
	return CalendarBatch{}, errors.New("google events exceeded the pagination limit")
}

func normalizeGoogleEvent(item googleEvent) (ImportedEvent, error) {
	if strings.TrimSpace(item.ID) == "" {
		return ImportedEvent{}, errors.New("google calendar event has no identity")
	}
	event := ImportedEvent{RemoteID: item.ID, SeriesID: item.RecurringEventID, Revision: item.ETag, Title: strings.TrimSpace(item.Summary), Location: strings.TrimSpace(item.Location), Link: safeProviderLink(item.HTMLLink), Status: item.Status, Busy: item.Transparency != "transparent" && item.Status != "cancelled" && item.EventType != "workingLocation"}
	event.OriginalStart = item.OriginalStartTime.Date
	if item.OriginalStartTime.DateTime != "" {
		original, err := item.OriginalStartTime.instant()
		if err != nil {
			return ImportedEvent{}, errors.New("google recurring event has an invalid original timestamp")
		}
		event.OriginalStart = original.UTC().Format(time.RFC3339Nano)
	}
	if item.Status == "cancelled" {
		return event, nil
	}
	if item.Start.Date != "" {
		start, err := time.Parse(time.DateOnly, item.Start.Date)
		if err != nil {
			return ImportedEvent{}, errors.New("google all-day event has an invalid start date")
		}
		end, err := time.Parse(time.DateOnly, item.End.Date)
		if err != nil || !end.After(start) {
			return ImportedEvent{}, errors.New("google all-day event has an invalid end date")
		}
		event.LocalDate, event.EndDate, event.DurationMinutes = item.Start.Date, item.End.Date, int(end.Sub(start).Minutes())
		return event, nil
	}
	start, err := item.Start.instant()
	if err != nil {
		return ImportedEvent{}, errors.New("google timed event has an invalid start time")
	}
	end, err := item.End.instant()
	if err != nil || end.Before(start) {
		return ImportedEvent{}, errors.New("google timed event has an invalid end time")
	}
	event.StartAt, event.EndAt = start, end
	event.LocalDate = start.Format(time.DateOnly)
	event.StartMinutes = start.Hour()*60 + start.Minute()
	event.DurationMinutes = int(end.Sub(start).Minutes())
	return event, nil
}

func (a *GoogleAdapter) get(ctx context.Context, path string, query url.Values, target any) error {
	if a.client == nil {
		return fmt.Errorf("google adapter HTTP client is required")
	}
	endpoint := strings.TrimRight(a.baseURL, "/") + path + "?" + query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if a.accessToken != "" {
		req.Header.Set("Authorization", "Bearer "+a.accessToken)
	}
	for attempt := 0; ; attempt++ {
		response, transportErr := a.client.Do(req)
		if transportErr != nil {
			return errors.New("Google Calendar endpoint is unavailable")
		}
		if !googleRetryable(response) {
			return decodeCalendarResponse(response, target)
		}
		retryAfter := googleRetryAfter(response.Header.Get("Retry-After"))
		_ = response.Body.Close()
		if attempt < 2 && retryAfter <= 5*time.Second {
			delay := max(retryAfter, googleRetryDelay(attempt))
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
			continue
		}
		return &providerRetryAfter{retryAfter}
	}
}

type providerRetryAfter struct{ delay time.Duration }

func (*providerRetryAfter) Error() string { return "Google Calendar temporarily refused the request" }

func googleRetryDelay(attempt int) time.Duration {
	delay := time.Duration(1<<attempt) * 250 * time.Millisecond
	if jitter, err := rand.Int(rand.Reader, big.NewInt(250)); err == nil {
		delay += time.Duration(jitter.Int64()) * time.Millisecond
	}
	return delay
}

func googleRetryAfter(raw string) time.Duration {
	if seconds, err := strconv.Atoi(raw); err == nil {
		return time.Duration(max(0, min(seconds, 86400))) * time.Second
	} else if after, err := http.ParseTime(raw); err == nil {
		return max(0, min(time.Until(after), 24*time.Hour))
	}
	return 0
}

func googleRetryable(response *http.Response) bool {
	if response.StatusCode == http.StatusTooManyRequests || response.StatusCode >= 500 {
		return true
	}
	if response.StatusCode != http.StatusForbidden {
		return false
	}
	var detail struct {
		Error struct{ Errors []struct{ Reason string } }
	}
	if json.NewDecoder(io.LimitReader(response.Body, 16*1024)).Decode(&detail) != nil {
		return false
	}
	for _, e := range detail.Error.Errors {
		if e.Reason == "rateLimitExceeded" || e.Reason == "userRateLimitExceeded" {
			return true
		}
	}
	return false
}

func decodeCalendarResponse(response *http.Response, target any) error {
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusGone:
		return ErrGoogleSyncResetRequired
	case http.StatusUnauthorized:
		return ErrProviderReauth
	case http.StatusNotFound:
		return errCalendarUnavailable
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("google calendar returned HTTP %d", response.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 8*1024*1024)).Decode(target); err != nil {
		return errors.New("Google Calendar response could not be decoded")
	}
	return nil
}

// safeProviderLink keeps only the provider's own https calendar pages.
func safeProviderLink(raw string) string {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host != "www.google.com" {
		return ""
	}
	return parsed.String()
}
