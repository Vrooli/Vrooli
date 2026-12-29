package deliveryramp

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"time"
)

//go:embed shops/*.json
var shopData embed.FS

// Shop describes a destination independently of whether an adapter or account exists.
type Shop struct {
	ID         string            `json:"id"`
	Name       string            `json:"name"`
	Building   string            `json:"building"`
	Reviewer   string            `json:"reviewer"`
	Accepts    []string          `json:"accepts"`
	Papers     []string          `json:"papers"`
	Required   []string          `json:"required"`
	Limits     map[string]int    `json:"limits"`
	Questions  map[string]string `json:"questions"`
	SmallStart string            `json:"small_start"`
	Stop       string            `json:"stop"`
	Back       string            `json:"back"`
	ReviewTime string            `json:"review_time"`
	Fee        string            `json:"fee"`
	FeeSource  string            `json:"fee_source,omitempty"`
	CheckedOn  string            `json:"checked_on"`
	HumanJobs  []string          `json:"human_jobs"`
}

type Part struct {
	// Field identifies the listing field that failed a destination rule.
	Field string `json:"field,omitempty"`
	// ShopAction identifies work that must be handled at this destination.
	ShopAction string `json:"shop_action,omitempty"`
	// QuestionID identifies the shared listing fact independently of the wording.
	QuestionID string `json:"question_id,omitempty"`
	OfficeID   string `json:"office_id,omitempty"`
	What       string `json:"what"`
	Who        string `json:"who"`
	Minutes    int    `json:"minutes"`
	WaitsFor   string `json:"waits_for"`
	Proof      string `json:"proof"`
}

func Shops() ([]Shop, error) { return ReadShops(shopData) }

func ReadShops(data fs.FS) ([]Shop, error) {
	files, err := fs.Glob(data, "shops/*.json")
	if err != nil {
		return nil, err
	}
	var shops []Shop
	for _, file := range files {
		b, err := fs.ReadFile(data, file)
		if err != nil {
			return nil, err
		}
		var s Shop
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if s.ID == "" || s.ID != strings.TrimSuffix(path.Base(file), ".json") || s.Name == "" || s.Building == "" || len(s.Accepts) == 0 {
			return nil, fmt.Errorf("invalid shop in %s", file)
		}
		if _, err := time.Parse(time.DateOnly, s.CheckedOn); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		shops = append(shops, s)
	}
	return shops, nil
}

func (s Shop) CheckAgain(now time.Time) bool {
	checked, err := time.Parse(time.DateOnly, s.CheckedOn)
	return err != nil || now.UTC().Truncate(24*time.Hour).After(checked.AddDate(0, 0, 30))
}

type ShopRequest struct {
	Audience      string `json:"audience,omitempty"`
	TrialArtifact int64  `json:"trial_artifact,omitempty"`

	Predecessor   int64  `json:"predecessor,omitempty"`
	Compatibility string `json:"compatibility,omitempty"`
	Key           string `json:"key"`
	App           string `json:"app"`
	Shop          string `json:"shop"`
	Action        string `json:"action"`
	Platform      string `json:"platform"`
	Version       string `json:"version"`
	Digest        string `json:"digest"`
	Profile       string `json:"profile"`
	ApprovalID    string `json:"approval_id"`
	Channel       string `json:"channel"`
	Note          string `json:"note"`
}

type ShopReceipt struct {
	ShopRequest
	OperationID string    `json:"operation_id,omitempty"`
	State       string    `json:"state"`
	Message     string    `json:"message"`
	At          time.Time `json:"at"`
}

var ShopActions = [...]string{"check", "pack", "put", "submit", "status", "open", "halt", "withdraw", "restore", "observe", "report"}

// ShopAdapter performs one operation. Only observation may establish public availability.
type ShopAdapter interface {
	Call(context.Context, ShopRequest) (state, message string, err error)
}
