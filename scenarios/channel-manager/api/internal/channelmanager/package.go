package channelmanager

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
	"github.com/vrooli/vrooli/packages/proto/contracts/publication"
)

type Media struct {
	ProducingScenario, ProducerVersion                                         string
	ID, Version, SHA256, RightsRef, MediaType, Alt, Disclosure, Role, Language string
	Bytes                                                                      int64
	Width, Height                                                              int
	AI                                                                         bool
}

// ReleasePackage is the immutable source snapshot. Preserve the reviewed
// timestamp text including its fold selection, plus the IANA zone.
type ReleasePackage struct {
	Origin, DraftID, Revision, DecisionID, Digest, Actor                                 string
	IdentityID, IdentityRevision, PlatformID, Destination, Lane, Route                   string
	Title, Body, DestinationURL, Placement, FirstComment, Disclosure, Visibility, Format string
	DisclosureVisible                                                                    bool
	ScheduledAt, Zone                                                                    string
	ApprovedAt, ExpiresAt                                                                time.Time
	WorkspaceCampaign, CampaignURL, OriginalURL                                          string
	WorkspacePostID, WorkspaceRevision                                                   int64
	CampaignID, ProjectID, EditorialPackageID, EditorialPackageDigest, BrandVersion      string
	Media                                                                                []Media
	RequestDigest                                                                        string
}

var sha256Text = regexp.MustCompile("^[a-f0-9]{64}$")
var slugText = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,99}$`)

// Source decisions are excluded from the reviewed workspace bytes. Content
// Desk instead supplies its own canonical digest and resolves it on both gates.
func (p ReleasePackage) WorkspaceDigest() string {
	p.Digest, p.DecisionID, p.Actor, p.RequestDigest = "", "", "", ""
	p.ApprovedAt = time.Time{}
	raw, _ := json.Marshal(p)
	return digest(append([]byte("workspace-release-v2:"), raw...))
}

func (p ReleasePackage) Slot() (time.Time, error) {
	zone, e := time.LoadLocation(p.Zone)
	if e != nil || p.Zone == "" || p.Zone == "Local" {
		return time.Time{}, errors.New("an IANA time zone is required")
	}
	at, e := time.Parse(time.RFC3339Nano, p.ScheduledAt)
	if e != nil || at.Format("2006-01-02T15:04:05-07:00") != at.In(zone).Format("2006-01-02T15:04:05-07:00") {
		return time.Time{}, errors.New("the selected local time or UTC offset does not exist in this time zone")
	}
	return at.In(zone), nil
}

// A campaign placement is a single exact URL. Never derive attribution from
// ambiguous, repeated or legacy UTM fields. Untagged non-campaign links remain
// usable without yielding a measurable placement.
func Placement(raw, platform string) (string, error) {
	if raw == "" {
		return "", nil
	}
	u, err := url.Parse(raw)
	if err != nil || !publicDestination(u, raw) {
		return "", errors.New("a public HTTPS destination is required")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return "", errors.New("invalid destination query")
	}
	aquila := isAquilaDestination(u)
	if !aquila && !containsTracking(q) {
		return "", nil
	}
	if !trackedDestination(q, platform) {
		return "", errors.New("use one new placement key, publisher, campaign and organic_social medium")
	}
	if aquila && !aquilaDestination(u, q) {
		return "", errors.New("choose the reviewed Aquila campaign and action")
	}
	return q.Get("utm_content"), nil
}

func publicDestination(u *url.URL, raw string) bool {
	return u.Scheme == "https" && strings.Contains(u.Hostname(), ".") && u.User == nil && !strings.ContainsAny(raw, " \t\r\n\\")
}

func containsTracking(q url.Values) bool {
	for k := range q {
		if strings.HasPrefix(strings.ToLower(k), "utm_") {
			return true
		}
	}
	return false
}

func trackedDestination(q url.Values, platform string) bool {
	if len(q) != 4 {
		return false
	}
	for _, v := range q {
		if len(v) != 1 {
			return false
		}
	}
	return q.Get("utm_source") == platform && q.Get("utm_medium") == "organic_social" &&
		placement.ValidKey(q.Get("utm_content")) && slugText.MatchString(q.Get("utm_campaign"))
}

func isAquilaDestination(u *url.URL) bool {
	return strings.EqualFold(u.Hostname(), "vrooli.com") && strings.TrimRight(u.Path, "/") == "/apps/aquila"
}

func aquilaDestination(u *url.URL, q url.Values) bool {
	return u.Host == "vrooli.com" && u.EscapedPath() == "/apps/aquila" && u.EscapedFragment() == "web" && q.Get("utm_campaign") == "aquila-first-customers"
}

// A second placement key cannot turn unresolved copy into a new post.
// Compare only an already-validated tagged link, retaining its exact target.
func (p ReleasePackage) comparableBody() string {
	body := strings.TrimSpace(p.Body)
	if p.Placement == "" {
		return body
	}
	u, err := url.Parse(p.DestinationURL)
	if err != nil {
		return body
	}
	u.RawQuery = ""
	return strings.Replace(body, p.DestinationURL, u.String(), 1)
}

func (p ReleasePackage) Query() CapabilityQuery {
	return CapabilityQuery{IdentityID: p.IdentityID, Lane: p.Lane, Destination: p.Destination, Action: "publish", Format: p.Format, Route: p.Route}
}

func (s *Service) validatePackage(p ReleasePackage) (time.Time, error) {
	cap := s.Capability(p.Query())
	if cap.Eligibility != "eligible" {
		return time.Time{}, fmt.Errorf("%s. %s", cap.Reason, cap.Repair)
	}
	if !p.matchesPublisher(cap) {
		return time.Time{}, errors.New("publisher changed since review")
	}
	at, err := p.approvedSlot(s.clock.Now(), cap.ExpiresAt)
	if err != nil {
		return time.Time{}, err
	}
	d := s.Platforms[p.PlatformID]
	if err = p.validateCopy(d); err != nil {
		return time.Time{}, err
	}
	if err = p.validateMedia(d); err != nil {
		return time.Time{}, err
	}
	view, err := s.PreviewRelease(p.previewInput(d))
	if err != nil {
		return time.Time{}, err
	}
	if !view.ReleaseAllowed || view.TitleTruncated || view.CaptionTruncated {
		return time.Time{}, errors.New("title, copy or media does not fit the destination")
	}
	return at, nil
}

func (p ReleasePackage) matchesPublisher(c Capability) bool {
	return c.Revision == p.IdentityRevision && c.Destination == p.Destination && c.PlatformID == p.PlatformID && c.Route == p.Route
}

func (p ReleasePackage) approvedSlot(now, expiry time.Time) (time.Time, error) {
	at, err := p.Slot()
	if err != nil {
		return time.Time{}, err
	}
	if p.ApprovedAt.IsZero() || p.ApprovedAt.After(now) || p.ApprovedAt.After(at) || !at.Before(p.ExpiresAt) || p.ExpiresAt.After(expiry) {
		return time.Time{}, errors.New("the approval and account must cover the entire handoff window")
	}
	if !p.boundDecision() {
		return time.Time{}, errors.New("an exact approved public release is required")
	}
	return at, nil
}

func (p ReleasePackage) boundDecision() bool {
	if !sha256Text.MatchString(p.Digest) || p.DecisionID == "" || p.DraftID == "" || p.Revision == "" {
		return false
	}
	if p.Origin == "workspace" {
		return p.Digest == p.WorkspaceDigest() && p.Actor != "" && p.WorkspacePostID > 0
	}
	return p.Origin == "content-desk"
}

func (p ReleasePackage) validateCopy(d Platform) error {
	if p.Visibility != "public" || strings.TrimSpace(p.Body) == "" {
		return errors.New("an exact approved public release is required")
	}
	key, err := Placement(p.DestinationURL, p.PlatformID)
	if err != nil {
		return err
	}
	if key != p.Placement || p.DestinationURL != "" && strings.Count(p.Body, p.DestinationURL) != 1 {
		return errors.New("include the exact reviewed link once in the copy")
	}
	return p.checkDisclosure(d)
}

func (p ReleasePackage) checkDisclosure(d Platform) error {
	if d.DisclosureRequired && strings.TrimSpace(p.Disclosure) == "" {
		return errors.New("the descriptor requires a visible disclosure")
	}
	if p.Disclosure != "" && !p.visible(p.Disclosure) {
		return errors.New("include the exact disclosure in the caption")
	}
	return nil
}

func (p ReleasePackage) visible(text string) bool {
	return text != "" && p.DisclosureVisible && strings.Contains(p.Body, text)
}

func (p ReleasePackage) previewInput(d Platform) PreviewInput {
	preview := PreviewInput{PlatformID: p.PlatformID, Caption: p.Body, Title: p.Title, FormatKind: p.Format, DisclosureVisible: p.DisclosureVisible, DisclosureInVisibleRegion: p.DisclosureVisible, FirstComment: p.FirstComment}
	for _, kind := range d.PostTypes {
		if kind.FormatKind == p.Format {
			preview.PostType = kind.ID
			break
		}
	}
	if len(p.Media) > 0 {
		preview.MediaWidth, preview.MediaHeight = p.Media[0].Width, p.Media[0].Height
	}
	return preview
}

func (p ReleasePackage) validateMedia(d Platform) error {
	if err := p.checkMediaOrder(); err != nil {
		return err
	}
	seen := map[string]bool{}
	for pos, m := range p.Media {
		if seen[m.ID] {
			return errors.New("each attachment needs a distinct reviewed item")
		}
		seen[m.ID] = true
		if !m.released() {
			return errors.New("missing released media, accessibility or rights evidence")
		}
		if m.AI && !p.visible(m.Disclosure) {
			return errors.New("include the media disclosure in the visible copy")
		}
		if err := m.validateFormat(pos, p.Format, d); err != nil {
			return err
		}
	}
	return nil
}
func (m Media) validateFormat(pos int, kind string, d Platform) error {
	if pos > 0 && !m.validCompanion() {
		return errors.New("check the dimensions of the selected thumbnail or captions")
	}
	if pos == 0 && !m.supported(kind, d) {
		return errors.New("media type or size is unsupported")
	}
	return nil
}

func (p ReleasePackage) checkMediaOrder() error {
	if p.Format == "video" && p.PlatformID == "youtube" && p.Route == "manual" {
		items := make([]publication.Media, 0, len(p.Media))
		for _, m := range p.Media {
			items = append(items, publication.Media{Role: m.Role, Language: m.Language, ProducingScenario: m.ProducingScenario, ProducerVersion: m.ProducerVersion, MediaType: m.MediaType})
		}
		return publication.CheckVideoPackage(items)
	}
	if p.Format == "text" && len(p.Media) != 0 || p.Format != "text" && len(p.Media) != 1 {
		return errors.New("this route requires one compatible media item or a text-only post")
	}
	return nil
}

func (m Media) released() bool {
	return m.ID != "" && m.Version != "" && sha256Text.MatchString(m.SHA256) && m.Bytes > 0 && m.RightsRef != "" && (m.MediaType == "text/vtt" || strings.TrimSpace(m.Alt) != "")
}
func (m Media) validCompanion() bool {
	if m.MediaType == "text/vtt" {
		return m.Width == 0 && m.Height == 0
	}
	return m.Width > 0 && m.Height > 0
}
func (m Media) supported(kind string, d Platform) bool {
	return slices.ContainsFunc(d.Formats, func(f Format) bool {
		return f.Kind == kind && slices.Contains(f.MIMETypes, m.MediaType) && (f.MaxBytes == 0 || m.Bytes <= f.MaxBytes)
	})
}
