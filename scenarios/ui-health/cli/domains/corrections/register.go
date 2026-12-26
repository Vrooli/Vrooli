package corrections

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"

	"github.com/vrooli/cli-core/cliapp"
)

var (
	ownerSlug    = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	correctionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	eventDigest  = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	return cliapp.LoadFromManifest(manifest, "corrections", map[string]func(cliapp.RunContext) error{
		"list": func(ctx cliapp.RunContext) error { return list(core, ctx) },
		"read": func(ctx cliapp.RunContext) error { return record(core, ctx, "read") },
		"ack":  func(ctx cliapp.RunContext) error { return record(core, ctx, "ack") },
	})
}

type correction struct {
	ID         string          `json:"correction_id"`
	Owner      string          `json:"owner_scenario"`
	Digest     string          `json:"event_sha256"`
	Event      json.RawMessage `json:"correction"`
	QueuedAt   string          `json:"queued_at"`
	AgeSeconds int64           `json:"age_seconds"`
}

func (c correction) matches(owner string) bool {
	return c.Owner == owner && c.ID != "" && c.Digest != "" && len(c.Event) != 0 && c.Event[0] == '{'
}

type correctionPage struct {
	Corrections []correction `json:"corrections"`
	NextCursor  string       `json:"next_cursor,omitempty"`
}

type correctionReceipt struct {
	correction
	Schema         string `json:"schema"`
	Status         string `json:"status"`
	ReadBy         string `json:"read_by"`
	ReadAt         string `json:"read_at"`
	AcknowledgedBy string `json:"acknowledged_by,omitempty"`
	AcknowledgedAt string `json:"acknowledged_at,omitempty"`
}

func ownerInbox(owner string) string {
	return "/ux/region-feedback/owners/" + owner + "/corrections"
}

func list(core *cliapp.ScenarioApp, ctx cliapp.RunContext) error {
	owner := ctx.Flag("owner")
	if !ownerSlug.MatchString(owner) {
		return fmt.Errorf("owner must be a scenario slug")
	}
	query := url.Values{}
	if value := ctx.Flag("limit"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 || limit > 100 {
			return fmt.Errorf("limit must be an integer from 1 to 100")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if cursor := ctx.Flag("cursor"); cursor != "" {
		query.Set("cursor", cursor)
	}
	raw, err := core.Get(ownerInbox(owner), query)
	if err != nil {
		return err
	}
	var page correctionPage
	if err := json.Unmarshal(raw, &page); err != nil || page.Corrections == nil {
		return fmt.Errorf("UI Health did not return a correction page")
	}
	for _, item := range page.Corrections {
		if !item.matches(owner) {
			return fmt.Errorf("UI Health returned a correction outside the requested inbox or without its receipt")
		}
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), page)
	}
	if len(page.Corrections) == 0 {
		_, err := fmt.Fprintln(ctx.Stdout(), "No corrections in this page.")
		return err
	}
	for _, item := range page.Corrections {
		if _, err := fmt.Fprintf(ctx.Stdout(), "%q  %q\n", item.ID, item.Digest); err != nil {
			return err
		}
	}
	if page.NextCursor != "" {
		if _, err := fmt.Fprintf(ctx.Stdout(), "Next cursor: %q\n", page.NextCursor); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(ctx.Stdout(), "Use --json locally to read exact correction records.")
	return err
}

func record(core *cliapp.ScenarioApp, ctx cliapp.RunContext, action string) error {
	owner, id := ctx.Flag("owner"), ctx.Flag("id")
	if !ownerSlug.MatchString(owner) || !correctionID.MatchString(id) {
		return fmt.Errorf("provide a scenario slug and an exact correction ID")
	}
	var body any
	var digest string
	if action == "ack" {
		digest = ctx.Flag("event-sha256")
		if !eventDigest.MatchString(digest) {
			return fmt.Errorf("provide the lowercase SHA-256 digest from the read receipt")
		}
		body = map[string]string{"event_sha256": digest}
	}
	raw, err := core.Request(http.MethodPost, ownerInbox(owner)+"/"+url.PathEscape(id)+"/"+action, nil, body)
	if err != nil {
		return err
	}
	var receipt correctionReceipt
	if json.Unmarshal(raw, &receipt) != nil || !receipt.matches(owner) || receipt.ID != id ||
		(action == "ack" && (receipt.Digest != digest || receipt.AcknowledgedAt == "")) ||
		receipt.ReadBy == "" || receipt.ReadAt == "" {
		return fmt.Errorf("UI Health returned a mismatched or incomplete correction receipt")
	}
	if ctx.JSON() {
		return cliapp.PrintJSON(ctx.Stdout(), receipt)
	}
	_, err = fmt.Fprintf(ctx.Stdout(), "Correction %q · %q · digest %q\nUse --json locally to inspect the exact receipt.\n", receipt.ID, receipt.Status, receipt.Digest)
	return err
}
