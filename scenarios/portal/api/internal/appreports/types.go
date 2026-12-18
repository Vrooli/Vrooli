package appreports

import (
	"context"
	"time"
)

type LogEntry struct {
	Level     string `json:"level"`
	Message   string `json:"message"`
	Timestamp string `json:"timestamp,omitempty"`
}

type InspectElement struct {
	Selector        string `json:"selector"`
	Tag             string `json:"tag"`
	Text            string `json:"text,omitempty"`
	Width           int32  `json:"width"`
	Height          int32  `json:"height"`
	FontFamily      string `json:"font_family,omitempty"`
	FontSize        string `json:"font_size,omitempty"`
	FontWeight      string `json:"font_weight,omitempty"`
	Color           string `json:"color,omitempty"`
	BackgroundColor string `json:"background_color,omitempty"`
}

type Submission struct {
	ID               string
	Owner            string
	Scenario         string
	OwnerURL         string
	Variant          string
	Severity         string
	Title            string
	Description      string
	Logs             []LogEntry
	Inspect          InspectElement
	ScreenshotPNG    []byte
	PayloadHash      string
	ScreenshotCap    string
	ScreenshotURL    string
	NotificationBody string
	Now              time.Time
}

type Record struct {
	ID                string
	Owner             string
	PayloadHash       string
	Scenario          string
	OwnerURL          string
	Variant           string
	Severity          string
	Title             string
	Description       string
	Logs              []LogEntry
	Inspect           InspectElement
	ScreenshotPNG     []byte
	ScreenshotCapHash string
	ScreenshotURL     string
	NotificationBody  string
	Status            string
	NotificationID    string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type Repository interface {
	Reserve(context.Context, Submission) (Record, error)
	Get(context.Context, string, string) (Record, error)
	Reconcile(context.Context, string, string, time.Time) (Record, error)
	SetResult(context.Context, string, string, string, string, time.Time) error
	Screenshot(context.Context, string, string) ([]byte, error)
}

type Notification struct {
	ID string
}

type NotificationSender interface {
	Send(context.Context, string, string, string, string, string, string) (Notification, error)
}
