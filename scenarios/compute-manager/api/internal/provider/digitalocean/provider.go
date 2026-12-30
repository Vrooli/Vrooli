// Package digitalocean adapts the DigitalOcean API to Compute Manager's
// provider boundary. Shapes follow DigitalOcean's published OpenAPI document,
// https://api-engineering.nyc3.cdn.digitaloceanspaces.com/spec-ci/DigitalOcean-public.v2.yaml.
package digitalocean

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"
	"compute-manager/internal/provider/decimal"
)

const DefaultBaseURL = "https://api.digitalocean.com/v2"

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	Now        func() time.Time
}

func (*Provider) Name() string { return "digitalocean" }

func (*Provider) Facts() provider.BillingFacts {
	return provider.BillingFacts{
		RoundingUnit:        time.Second,
		MinimumBillable:     time.Minute,
		StoppedStillBills:   true,
		InboundCountsToward: false,
	}
}

func (*Provider) SupportsExactAbsence() {}

// dottedUbuntu matches the provider-neutral default image name, "ubuntu-24.04".
var dottedUbuntu = regexp.MustCompile(`^ubuntu-(\d+)\.(\d+)$`)

// imageSlug translates the shared default image name to DigitalOcean's slug
// form. The rental default is the conventional "ubuntu-24.04", but
// DigitalOcean names the same image "ubuntu-24-04-x64" and refuses the dotted
// form with HTTP 422 (unprocessable_entity), so every create would fail. A
// numeric saved-snapshot id or an already-correct DigitalOcean slug is left
// untouched.
func imageSlug(image string) string {
	image = strings.TrimSpace(image)
	if match := dottedUbuntu.FindStringSubmatch(image); match != nil {
		return "ubuntu-" + match[1] + "-" + match[2] + "-x64"
	}
	return image
}

func (p *Provider) api() provider.API {
	base := p.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return provider.API{Name: "DigitalOcean", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, Explain: explain}
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func explain(status int, body []byte) provider.Reason {
	var answer struct {
		ID      string `json:"id"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := provider.Reason{Code: answer.ID}
	switch {
	case status == http.StatusNotFound && answer.ID == "not_found":
		reason.Err = provider.ErrInstanceNotFound
	case status == http.StatusForbidden && strings.EqualFold(answer.ID, "forbidden"):
		reason.Err = provider.ErrKeyRefused
	case status == http.StatusUnprocessableEntity && strings.Contains(strings.ToLower(answer.Message), "not available in"):
		// A sold-out size has no code of its own. The words are all there is.
		reason.Err = provider.ErrSoldOut
	}
	return reason
}

type droplet struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Region    region    `json:"region"`
	Size      struct {
		Slug         string      `json:"slug"`
		PriceHourly  json.Number `json:"price_hourly"`
		PriceMonthly json.Number `json:"price_monthly"`
	} `json:"size"`
	Image struct {
		Slug string `json:"slug"`
		Name string `json:"name"`
	} `json:"image"`
	Tags     []string `json:"tags"`
	Networks struct {
		V4 []struct {
			Type string `json:"type"`
			IP   string `json:"ip_address"`
		} `json:"v4"`
	} `json:"networks"`
}

type region struct {
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
}

// accountKey is one SSH public key registered on the DigitalOcean account.
type accountKey struct {
	ID          int    `json:"id"`
	Fingerprint string `json:"fingerprint"`
	PublicKey   string `json:"public_key"`
	Name        string `json:"name"`
}

// keyBlob is the base64 key material of an authorized-key line, without the
// type, options or comment. Two keys are the same exactly when their blobs are.
func keyBlob(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

// ensureSSHKey registers Bridge's onboarding public key on the account once and
// returns its id. It is idempotent: a key already registered under any name is
// found by its material and reused, so nothing is added twice. This is the pure
// topology — the provider injects the key at create, so the server accepts
// Bridge from its first boot without any user-data script.
func (p *Provider) ensureSSHKey(ctx context.Context, publicKey string) (string, error) {
	blob := keyBlob(publicKey)
	if blob == "" {
		return "", errors.Join(provider.ErrOnboardingKey, errors.New("the key is not an authorized-key line"))
	}
	keys, err := list(ctx, p.api(), "/account/keys", "ssh_keys", func(k accountKey) string { return strconv.Itoa(k.ID) })
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if keyBlob(k.PublicKey) == blob {
			return strconv.Itoa(k.ID), nil
		}
	}
	var out struct {
		Key accountKey `json:"ssh_key"`
	}
	body := struct {
		Name      string `json:"name"`
		PublicKey string `json:"public_key"`
	}{Name: "vrooli-compute-onboarding", PublicKey: publicKey}
	if err := p.api().Do(ctx, http.MethodPost, "/account/keys", nil, body, &out); err != nil {
		return "", errors.Join(provider.ErrOnboardingKey, err)
	}
	if out.Key.ID <= 0 {
		return "", errors.Join(provider.ErrOnboardingKey, errors.New("the provider returned no key id"))
	}
	return strconv.Itoa(out.Key.ID), nil
}

func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	body := struct {
		Name     string   `json:"name"`
		Region   string   `json:"region"`
		Size     string   `json:"size"`
		Image    any      `json:"image"`
		UserData string   `json:"user_data,omitempty"`
		SSHKeys  []any    `json:"ssh_keys,omitempty"`
		Tags     []string `json:"tags,omitempty"`
	}{
		Name:     "vrooli-compute-" + strconv.FormatInt(p.now().UnixNano(), 10),
		Region:   spec.Region,
		Size:     spec.Size,
		Image:    imageSlug(spec.Image),
		UserData: spec.UserData,
		Tags:     tagList(provider.Marks(spec.Tags)),
	}
	// A public image goes by its slug, a saved one by its number.
	if provider.NumericID(spec.Image) {
		body.Image = json.Number(spec.Image)
	}
	// The server is reachable the moment it boots: the account holds Bridge's
	// onboarding key and the droplet is made with it. No user-data script is
	// needed for Bridge to get in.
	if key := strings.TrimSpace(spec.SSHAuthorizedKey); key != "" {
		id, err := p.ensureSSHKey(ctx, key)
		if err != nil {
			return provider.Instance{}, err
		}
		body.SSHKeys = []any{id}
	}
	var out struct {
		Droplet droplet `json:"droplet"`
	}
	if err := p.api().Do(ctx, http.MethodPost, "/droplets", nil, body, &out); err != nil {
		return provider.Instance{}, err
	}
	if out.Droplet.ID <= 0 {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	return out.Droplet.instance(), nil
}

func (p *Provider) droplet(ctx context.Context, id string) (droplet, error) {
	if !provider.NumericID(id) {
		return droplet{}, errors.New("invalid DigitalOcean Droplet ID")
	}
	var out struct {
		Droplet droplet `json:"droplet"`
	}
	if err := p.api().Get(ctx, "/droplets/"+id, &out); err != nil {
		return droplet{}, err
	}
	if strconv.Itoa(out.Droplet.ID) != id {
		return droplet{}, errors.New("DigitalOcean returned a different Droplet identity")
	}
	return out.Droplet, nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	found, err := p.droplet(ctx, id)
	if err != nil {
		return provider.Instance{}, err
	}
	return found.instance(), nil
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	droplets, err := list(ctx, p.api(), "/droplets", "droplets", func(d droplet) string { return strconv.Itoa(d.ID) })
	if err != nil {
		return nil, err
	}
	items := make([]provider.Instance, 0, len(droplets))
	for _, item := range droplets {
		items = append(items, item.instance())
	}
	return items, nil
}

func (p *Provider) Destroy(ctx context.Context, id string) error {
	if !provider.NumericID(id) {
		return errors.New("invalid DigitalOcean Droplet ID")
	}
	return p.api().Do(ctx, http.MethodDelete, "/droplets/"+id, nil, nil, nil)
}

func (d droplet) instance() provider.Instance {
	address := ""
	for _, network := range d.Networks.V4 {
		if network.Type == "public" {
			address = network.IP
			break
		}
	}
	image := d.Image.Slug
	if image == "" {
		image = d.Image.Name
	}
	return provider.Instance{ID: strconv.Itoa(d.ID), Name: d.Name, Hourly: decimal.Money(currency, d.Size.PriceHourly.String()), Monthly: decimal.Money(currency, d.Size.PriceMonthly.String()), Region: d.Region.Slug, Size: d.Size.Slug, Image: image, Address: address, CreatedAt: d.CreatedAt.UTC(), Tags: parseTags(d.Tags)}
}

// DigitalOcean tags are names, not a label map. The documented key:value form
// keeps them filterable.
func tagList(tags map[string]string) []string {
	result := make([]string, 0, len(tags))
	for key, value := range tags {
		result = append(result, key+":"+value)
	}
	slices.Sort(result)
	return result
}

func parseTags(tags []string) map[string]string {
	if len(tags) == 0 {
		return nil
	}
	parsed := make(map[string]string, len(tags))
	for _, tag := range tags {
		key, value, ok := strings.Cut(tag, ":")
		if ok && key != "" {
			parsed[key] = value
		}
	}
	return parsed
}

const pageSize = 200

// list reads every page or fails, so a partial list never passes for the
// whole. The provider may cap the page size or omit the total. An id that is
// empty or repeats means the list moved while it was read.
func list[T any](ctx context.Context, api provider.API, path, field string, id func(T) string) ([]T, error) {
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	items, seen, total := []T{}, map[string]bool{}, 0
	for page := 1; page <= 1000; page++ {
		var raw map[string]json.RawMessage
		if err := api.Get(ctx, fmt.Sprintf("%s%sper_page=%d&page=%d", path, separator, pageSize, page), &raw); err != nil {
			return nil, err
		}
		var rows []T
		if err := json.Unmarshal(raw[field], &rows); err != nil || rows == nil {
			return nil, fmt.Errorf("DigitalOcean list is missing %s on page %d", field, page)
		}
		var meta struct {
			Total int `json:"total"`
		}
		if len(raw["meta"]) > 0 {
			if err := json.Unmarshal(raw["meta"], &meta); err != nil {
				return nil, fmt.Errorf("decode DigitalOcean page: %w", err)
			}
		}
		if meta.Total > 0 {
			if total != 0 && meta.Total != total {
				return nil, fmt.Errorf("DigitalOcean %s changed while being read", field)
			}
			total = meta.Total
		}
		for _, row := range rows {
			if id != nil {
				key := id(row)
				if key == "" || key == "0" || seen[key] {
					return nil, fmt.Errorf("DigitalOcean %s has a missing or repeated identity on page %d", field, page)
				}
				seen[key] = true
			}
			items = append(items, row)
		}
		if total == 0 {
			if len(rows) < pageSize {
				return items, nil
			}
			continue
		}
		if len(items) > total || (len(rows) == 0 && len(items) < total) {
			return nil, fmt.Errorf("DigitalOcean %s are incomplete: %d of %d", field, len(items), total)
		}
		if len(items) == total {
			return items, nil
		}
	}
	return nil, fmt.Errorf("DigitalOcean %s exceeded the page bound", field)
}
