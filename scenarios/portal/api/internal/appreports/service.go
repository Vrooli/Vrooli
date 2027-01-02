package appreports

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	MaxScreenshotBytes = 512 << 10
	MaxLogEntries      = 100
	MaxLogMessage      = 1200
)

var (
	ErrInvalidReport = errors.New("invalid application report")
	ErrUnavailable   = errors.New("application report delivery unavailable")
	reportScenario   = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)
)

type Config struct {
	Repository         Repository
	Notifications      NotificationSender
	ResolveOwnerURL    func(context.Context, string, string) (string, error)
	BuildScreenshotURL func(context.Context, string, string) (string, error)
	Now                func() time.Time
}

type Service struct{ config Config }

func NewService(config Config) *Service {
	if config.Now == nil {
		config.Now = time.Now
	}
	return &Service{config: config}
}

func (s *Service) Submit(ctx context.Context, submission Submission) (Record, error) {
	submission, err := s.normalize(ctx, submission)
	if err != nil {
		return Record{}, err
	}
	record, err := s.config.Repository.Reserve(ctx, submission)
	if err != nil {
		return Record{}, err
	}
	if record.Status == "submitted" || record.Status == "uncertain" {
		return record, nil
	}
	return s.send(ctx, record)
}

func (s *Service) Get(ctx context.Context, owner, reportID string) (Record, error) {
	if _, err := canonicalReportID(reportID); err != nil || !validOwner(owner) {
		return Record{}, ErrNotFound
	}
	return s.config.Repository.Get(ctx, owner, reportID)
}

func (s *Service) Reconcile(ctx context.Context, owner, reportID string) (Record, error) {
	if _, err := canonicalReportID(reportID); err != nil || !validOwner(owner) {
		return Record{}, ErrNotFound
	}
	record, err := s.config.Repository.Reconcile(ctx, owner, reportID, s.config.Now())
	if err != nil {
		return Record{}, err
	}
	if record.Status == "not_found" || record.Status == "submitted" {
		return record, nil
	}
	if record.Status != "pending" && record.Status != "uncertain" {
		return Record{}, ErrUnavailable
	}
	return s.send(ctx, record)
}

func (s *Service) Screenshot(ctx context.Context, reportID, capability string) ([]byte, error) {
	if _, err := canonicalReportID(reportID); err != nil || len(capability) < 32 || len(capability) > 128 {
		return nil, ErrNotFound
	}
	return s.config.Repository.Screenshot(ctx, reportID, capability)
}

func (s *Service) normalize(ctx context.Context, input Submission) (Submission, error) {
	if _, err := canonicalReportID(input.ID); err != nil || !validOwner(input.Owner) {
		return Submission{}, ErrInvalidReport
	}
	input.Scenario = strings.TrimSpace(input.Scenario)
	if !reportScenario.MatchString(input.Scenario) || input.Scenario == "portal" {
		return Submission{}, ErrInvalidReport
	}
	if input.Variant != "live" && input.Variant != "shadow" {
		return Submission{}, ErrInvalidReport
	}
	input.OwnerURL = strings.TrimSpace(input.OwnerURL)
	ownerURL, err := url.Parse(input.OwnerURL)
	if err != nil || ownerURL == nil || ownerURL.Host == "" || ownerURL.User != nil || ownerURL.RawQuery != "" || ownerURL.Fragment != "" || ownerURL.Path != "/" || ownerURL.Scheme != "http" && ownerURL.Scheme != "https" {
		return Submission{}, ErrInvalidReport
	}
	if s.config.ResolveOwnerURL == nil {
		return Submission{}, ErrUnavailable
	}
	expectedOwnerURL, err := s.config.ResolveOwnerURL(ctx, input.Scenario, input.Variant)
	if err != nil || strings.TrimRight(expectedOwnerURL, "/") != strings.TrimRight(input.OwnerURL, "/") {
		return Submission{}, ErrInvalidReport
	}
	input.Severity = strings.ToLower(strings.TrimSpace(input.Severity))
	if input.Severity != "low" && input.Severity != "normal" && input.Severity != "high" && input.Severity != "critical" {
		return Submission{}, ErrInvalidReport
	}
	input.Title = strings.TrimSpace(input.Title)
	input.Description = strings.TrimSpace(input.Description)
	if len(input.Title) < 3 || len(input.Title) > 120 || len(input.Description) < 10 || len(input.Description) > 4000 {
		return Submission{}, ErrInvalidReport
	}
	if len(input.ScreenshotPNG) < 8 || len(input.ScreenshotPNG) > MaxScreenshotBytes || string(input.ScreenshotPNG[:8]) != "\x89PNG\r\n\x1a\n" {
		return Submission{}, ErrInvalidReport
	}
	if len(input.Logs) > MaxLogEntries {
		return Submission{}, ErrInvalidReport
	}
	for i := range input.Logs {
		input.Logs[i].Level = bounded(input.Logs[i].Level, 32)
		input.Logs[i].Message = bounded(input.Logs[i].Message, MaxLogMessage)
		input.Logs[i].Timestamp = bounded(input.Logs[i].Timestamp, 64)
	}
	input.Inspect.Selector = bounded(input.Inspect.Selector, 512)
	input.Inspect.Tag = bounded(input.Inspect.Tag, 32)
	input.Inspect.Text = bounded(input.Inspect.Text, 240)
	input.Inspect.FontFamily = bounded(input.Inspect.FontFamily, 120)
	input.Inspect.FontSize = bounded(input.Inspect.FontSize, 32)
	input.Inspect.FontWeight = bounded(input.Inspect.FontWeight, 16)
	input.Inspect.Color = bounded(input.Inspect.Color, 64)
	input.Inspect.BackgroundColor = bounded(input.Inspect.BackgroundColor, 64)
	if input.Inspect.Width < 0 || input.Inspect.Width > 100_000 || input.Inspect.Height < 0 || input.Inspect.Height > 100_000 {
		return Submission{}, ErrInvalidReport
	}
	capBytes := make([]byte, 32)
	if _, err := rand.Read(capBytes); err != nil {
		return Submission{}, ErrUnavailable
	}
	input.ScreenshotCap = base64.RawURLEncoding.EncodeToString(capBytes)
	if s.config.BuildScreenshotURL == nil {
		return Submission{}, ErrUnavailable
	}
	input.ScreenshotURL, err = s.config.BuildScreenshotURL(ctx, input.ID, input.ScreenshotCap)
	if err != nil {
		return Submission{}, ErrUnavailable
	}
	input.Now = s.config.Now().UTC()
	input.PayloadHash, err = payloadHash(input)
	if err != nil {
		return Submission{}, ErrInvalidReport
	}
	input.NotificationBody = notificationBody(input)
	return input, nil
}

func (s *Service) send(ctx context.Context, record Record) (Record, error) {
	if s.config.Notifications == nil {
		_ = s.config.Repository.SetResult(ctx, record.Owner, record.ID, "uncertain", "", s.config.Now())
		return s.config.Repository.Get(ctx, record.Owner, record.ID)
	}
	result, err := s.config.Notifications.Send(ctx, "Portal app report: "+record.Title, record.NotificationBody, record.Severity, "private", "portal-app-report:"+record.ID, record.ScreenshotURL)
	if err != nil || strings.TrimSpace(result.ID) == "" {
		_ = s.config.Repository.SetResult(ctx, record.Owner, record.ID, "uncertain", "", s.config.Now())
		latest, readErr := s.config.Repository.Get(ctx, record.Owner, record.ID)
		if readErr != nil {
			return Record{}, ErrUnavailable
		}
		return latest, nil
	}
	if err := s.config.Repository.SetResult(ctx, record.Owner, record.ID, "submitted", result.ID, s.config.Now()); err != nil {
		return Record{}, ErrUnavailable
	}
	return s.config.Repository.Get(ctx, record.Owner, record.ID)
}

func canonicalReportID(value string) (string, error) {
	parsed, err := uuid.Parse(value)
	if err != nil || parsed.String() != strings.ToLower(value) {
		return "", ErrInvalidReport
	}
	return parsed.String(), nil
}

func validOwner(value string) bool {
	return value != "" && len(value) <= 256 && strings.TrimSpace(value) == value
}

func bounded(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) > limit {
		return value[:limit]
	}
	return value
}

func payloadHash(input Submission) (string, error) {
	value := struct {
		Scenario, OwnerURL, Variant, Severity, Title, Description string
		Logs                                                      []LogEntry
		Inspect                                                   InspectElement
		Screenshot                                                []byte
	}{input.Scenario, input.OwnerURL, input.Variant, input.Severity, input.Title, input.Description, input.Logs, input.Inspect, input.ScreenshotPNG}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func notificationBody(input Submission) string {
	logs, _ := json.Marshal(input.Logs)
	inspect, _ := json.Marshal(input.Inspect)
	return fmt.Sprintf("Application: %s\nOwner URL: %s\nInstance: %s\nSeverity: %s\nTitle: %s\n\nDescription:\n%s\n\nSelected element:\n%s\n\nOwner logs (JSON):\n%s\n\nScreenshot: %s", input.Scenario, input.OwnerURL, input.Variant, input.Severity, input.Title, input.Description, inspect, logs, input.ScreenshotURL)
}
