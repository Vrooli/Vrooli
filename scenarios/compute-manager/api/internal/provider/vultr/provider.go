// Package vultr adapts Vultr to Compute Manager's provider boundary. Shapes
// follow https://www.vultr.com/api/. Vultr's API is version 2, its keys are
// full-access, and lists are paged by an opaque cursor.
//
// It has never rented a real computer there. Everything is proved against a
// pretend provider that follows the published API.
package vultr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"
)

const DefaultBaseURL = "https://api.vultr.com/v2"

// DefaultImage is Ubuntu 24.04 LTS, in Vultr's own name for it. Vultr makes an
// instance from an operating system's number, which the adapter looks up.
const DefaultImage = "Ubuntu 24.04 x64"

const currency = "USD"

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	Now        func() time.Time
}

func (*Provider) Name() string { return "vultr" }

// Vultr bills hourly, capped at the monthly price:
// https://www.vultr.com/pricing/.
func (*Provider) Facts() provider.BillingFacts {
	return provider.BillingFacts{RoundingUnit: time.Hour, MinimumBillable: time.Hour, StoppedStillBills: true}
}

func (*Provider) SupportsExactAbsence() {}

// DefaultImage is the system a new server here starts with.
func (*Provider) DefaultImage() string { return DefaultImage }

func (p *Provider) api() provider.API {
	base := p.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return provider.API{Name: "Vultr", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, Explain: explain}
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// explain reads Vultr's own error body: {"error":"...","status":...}. Vultr
// gives no machine-readable code, so the status and the words are all there is.
func explain(status int, body []byte) provider.Reason {
	var answer struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := provider.Reason{Code: answer.Error}
	said := strings.ToLower(answer.Error)
	switch {
	case status == http.StatusNotFound:
		reason.Err = provider.ErrInstanceNotFound
	case status == http.StatusForbidden:
		reason.Err = provider.ErrKeyRefused
	case strings.Contains(said, "out of stock") || strings.Contains(said, "not available") || strings.Contains(said, "sold out") || strings.Contains(said, "capacity"):
		reason.Err = provider.ErrSoldOut
	}
	return reason
}

type instance struct {
	ID          string    `json:"id"`
	Label       string    `json:"label"`
	Hostname    string    `json:"hostname"`
	Region      string    `json:"region"`
	Plan        string    `json:"plan"`
	OS          string    `json:"os"`
	OSID        int       `json:"os_id"`
	MainIP      string    `json:"main_ip"`
	Status      string    `json:"status"`
	VCPUCount   int       `json:"vcpu_count"`
	RAM         int64     `json:"ram"`
	Disk        int64     `json:"disk"`
	DateCreated time.Time `json:"date_created"`
	Tags        []string  `json:"tags"`
}

func (i instance) instance() provider.Instance {
	image := i.OS
	if image == "" && i.OSID > 0 {
		image = strconv.Itoa(i.OSID)
	}
	return provider.Instance{ID: i.ID, Name: i.Label, Region: i.Region, Size: i.Plan, Image: image, Address: i.MainIP, CreatedAt: i.DateCreated.UTC(), Tags: provider.ParseTags(i.Tags)}
}

var uuid = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// imageAliases translates the provider-neutral image name a shared caller may
// pass into Vultr's own name. A number, or a saved image's UUID, is left
// untouched.
var imageAliases = map[string]string{
	"ubuntu-24.04": DefaultImage,
	"ubuntu-22.04": "Ubuntu 22.04 x64",
}

type osItem struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// osID finds the operating system number for a name. Vultr makes an instance
// from a number, so a name has to be looked up.
func (p *Provider) osID(ctx context.Context, image string) (int, error) {
	if number, err := strconv.Atoi(image); err == nil && number > 0 {
		return number, nil
	}
	oses, err := list(ctx, p.api(), "/os", "os", func(o osItem) string { return strconv.Itoa(o.ID) })
	if err != nil {
		return 0, err
	}
	for _, o := range oses {
		if strings.EqualFold(strings.TrimSpace(o.Name), image) {
			return o.ID, nil
		}
	}
	return 0, fmt.Errorf("Vultr has no system called %q", image)
}

type accountKey struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	SSHKey  string `json:"ssh_key"`
	Created string `json:"date_created"`
}

func keyBlob(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

// ensureSSHKey registers Bridge's onboarding key on the account once and
// returns its id. Vultr injects the key at create, so the server accepts
// Bridge from its first boot with no user-data script.
func (p *Provider) ensureSSHKey(ctx context.Context, publicKey string) (string, error) {
	blob := keyBlob(publicKey)
	if blob == "" {
		return "", errors.Join(provider.ErrOnboardingKey, errors.New("the key is not an authorized-key line"))
	}
	keys, err := list(ctx, p.api(), "/ssh-keys", "ssh_keys", func(k accountKey) string { return k.ID })
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if keyBlob(k.SSHKey) == blob {
			return k.ID, nil
		}
	}
	var made struct {
		SSHKey accountKey `json:"ssh_key"`
	}
	body := struct {
		Name   string `json:"name"`
		SSHKey string `json:"ssh_key"`
	}{Name: "vrooli-compute-onboarding", SSHKey: publicKey}
	if err := p.api().Do(ctx, http.MethodPost, "/ssh-keys", nil, body, &made); err != nil {
		return "", errors.Join(provider.ErrOnboardingKey, err)
	}
	if made.SSHKey.ID == "" {
		return "", errors.Join(provider.ErrOnboardingKey, errors.New("the provider returned no key id"))
	}
	return made.SSHKey.ID, nil
}

func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	image := imageAliases[strings.TrimSpace(spec.Image)]
	if image == "" {
		image = strings.TrimSpace(spec.Image)
	}
	body := struct {
		Region     string   `json:"region"`
		Plan       string   `json:"plan"`
		Label      string   `json:"label"`
		Hostname   string   `json:"hostname"`
		OSID       int      `json:"os_id,omitempty"`
		SnapshotID string   `json:"snapshot_id,omitempty"`
		SSHKeyIDs  []string `json:"sshkey_id,omitempty"`
		Tags       []string `json:"tags,omitempty"`
		Backups    string   `json:"backups"`
	}{
		Region: spec.Region, Plan: spec.Size,
		Label: "vrooli-compute-" + strconv.FormatInt(p.now().UnixNano(), 10), Backups: "disabled",
		Tags: provider.TagList(provider.Marks(spec.Tags)),
	}
	body.Hostname = body.Label
	switch {
	case uuid.MatchString(image):
		// A saved image is a snapshot, not an operating system.
		body.SnapshotID = image
	case image != "":
		osID, err := p.osID(ctx, image)
		if err != nil {
			return provider.Instance{}, err
		}
		body.OSID = osID
	}
	if key := strings.TrimSpace(spec.SSHAuthorizedKey); key != "" {
		id, err := p.ensureSSHKey(ctx, key)
		if err != nil {
			return provider.Instance{}, err
		}
		body.SSHKeyIDs = []string{id}
	}
	var out struct {
		Instance instance `json:"instance"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/instances", nil, body, &out); err != nil {
		return provider.Instance{}, err
	}
	made := out.Instance
	if made.ID == "" || made.DateCreated.IsZero() || made.Region != spec.Region || made.Plan != spec.Size {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	for key, value := range provider.Marks(spec.Tags) {
		if provider.ParseTags(made.Tags)[key] != value {
			return provider.Instance{}, provider.ErrCreateResponseLost
		}
	}
	return made.instance(), nil
}

func (p *Provider) find(ctx context.Context, id string) (instance, error) {
	if !uuid.MatchString(id) {
		return instance{}, errors.New("invalid Vultr instance ID")
	}
	var out struct {
		Instance instance `json:"instance"`
	}
	if err := p.api().Get(ctx, "/instances/"+id, &out); err != nil {
		return instance{}, err
	}
	if out.Instance.ID != id {
		return instance{}, errors.New("Vultr returned a different instance")
	}
	return out.Instance, nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	found, err := p.find(ctx, id)
	if err != nil {
		return provider.Instance{}, err
	}
	return found.instance(), nil
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	servers, err := list(ctx, p.api(), "/instances", "instances", func(s instance) string { return s.ID })
	if err != nil {
		return nil, err
	}
	items := make([]provider.Instance, 0, len(servers))
	for _, item := range servers {
		items = append(items, item.instance())
	}
	return items, nil
}

func (p *Provider) Destroy(ctx context.Context, id string) error {
	if !uuid.MatchString(id) {
		return errors.New("invalid Vultr instance ID")
	}
	return p.api().Do(ctx, http.MethodDelete, "/instances/"+id, nil, nil, nil)
}

func (*Provider) ServerPage(serverID string) string {
	return "https://my.vultr.com/instances/" + serverID + "/"
}

// list follows the cursor to the end or fails, so a partial list never passes
// for the whole. Vultr hands the next cursor back inside a link.
func list[T any](ctx context.Context, api provider.API, path, field string, id func(T) string) ([]T, error) {
	items, seen, cursor := []T{}, map[string]bool{}, ""
	for page := 0; page < 256; page++ {
		separator := "?"
		if strings.Contains(path, "?") {
			separator = "&"
		}
		at := path + separator + "per_page=100"
		if cursor != "" {
			at += "&cursor=" + url.QueryEscape(cursor)
		}
		var raw map[string]json.RawMessage
		if err := api.Get(ctx, at, &raw); err != nil {
			return nil, err
		}
		var rows []T
		if err := json.Unmarshal(raw[field], &rows); err != nil || rows == nil {
			return nil, fmt.Errorf("Vultr list is missing %s", field)
		}
		for _, row := range rows {
			if id != nil {
				key := id(row)
				if key == "" || seen[key] {
					return nil, fmt.Errorf("Vultr %s changed while being read", field)
				}
				seen[key] = true
			}
			items = append(items, row)
		}
		next, err := nextCursor(raw)
		if err != nil {
			return nil, err
		}
		if next == "" {
			return items, nil
		}
		cursor = next
	}
	return nil, errors.New("Vultr list exceeded the page bound")
}

// nextCursor is the cursor of the following page, or empty at the end. Vultr
// gives a whole link, so only its cursor is taken and nothing is fetched from
// an address the provider chose.
func nextCursor(raw map[string]json.RawMessage) (string, error) {
	var meta struct {
		Links struct {
			Next string `json:"next"`
		} `json:"links"`
	}
	if len(raw["meta"]) == 0 {
		return "", nil
	}
	if err := json.Unmarshal(raw["meta"], &meta); err != nil {
		return "", fmt.Errorf("decode Vultr paging: %w", err)
	}
	if meta.Links.Next == "" {
		return "", nil
	}
	link, err := url.Parse(meta.Links.Next)
	if err != nil {
		return "", fmt.Errorf("decode Vultr next link: %w", err)
	}
	cursor := link.Query().Get("cursor")
	if cursor == "" {
		return "", errors.New("Vultr next link carries no cursor")
	}
	return cursor, nil
}
