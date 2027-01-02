// Package linode adapts Linode (Akamai Connected Cloud) to Compute Manager's
// provider boundary. Shapes follow https://www.linode.com/docs/api/. Linode's
// API is version 4 and its tokens are scoped per resource and permission.
//
// It has never rented a real computer there. Everything is proved against a
// pretend provider that follows the published API.
package linode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"compute-manager/internal/provider"
)

const DefaultBaseURL = "https://api.linode.com/v4"

// DefaultImage is Ubuntu 24.04 LTS, in Linode's own name for it.
const DefaultImage = "linode/ubuntu24.04"

const currency = "USD"

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	Now        func() time.Time
}

func (*Provider) Name() string { return "linode" }

// Linode bills hourly, up to the monthly cap:
// https://www.linode.com/pricing/.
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
	return provider.API{Name: "Linode", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, Explain: explain}
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// explain reads Linode's own error body: {"errors":[{"reason":...,"field":...}]}.
// Linode gives no machine-readable code, so the status and the words are all
// there is.
func explain(status int, body []byte) provider.Reason {
	var answer struct {
		Errors []struct {
			Reason string `json:"reason"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := provider.Reason{}
	said := ""
	if len(answer.Errors) > 0 {
		said = strings.ToLower(answer.Errors[0].Reason)
		reason.Code = answer.Errors[0].Reason
	}
	switch {
	case status == http.StatusNotFound:
		reason.Err = provider.ErrInstanceNotFound
	case status == http.StatusForbidden:
		reason.Err = provider.ErrKeyRefused
	case strings.Contains(said, "out of stock") || strings.Contains(said, "capacity") || strings.Contains(said, "not available"):
		reason.Err = provider.ErrSoldOut
	}
	return reason
}

type instance struct {
	ID      int       `json:"id"`
	Label   string    `json:"label"`
	Region  string    `json:"region"`
	Type    string    `json:"type"`
	Image   string    `json:"image"`
	Status  string    `json:"status"`
	Created time.Time `json:"created"`
	IPv4    []string  `json:"ipv4"`
	Tags    []string  `json:"tags"`
}

func (i instance) instance() provider.Instance {
	out := provider.Instance{ID: strconv.Itoa(i.ID), Name: i.Label, Region: i.Region, Size: i.Type, Image: i.Image, CreatedAt: i.Created.UTC(), Tags: provider.ParseTags(i.Tags)}
	out.Address = publicAddress(i.IPv4)
	return out
}

// publicAddress is the first address that is not on a private range. Linode
// lists an instance's addresses with the public one first.
func publicAddress(addresses []string) string {
	for _, address := range addresses {
		if ip := net.ParseIP(address); ip != nil && !ip.IsPrivate() && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			return address
		}
	}
	if len(addresses) > 0 {
		return addresses[0]
	}
	return ""
}

// imageAliases translates the provider-neutral image name a shared caller may
// pass into Linode's own name. A "linode/..." or "private/..." name, or a
// saved image's ID, is left untouched.
var imageAliases = map[string]string{
	"ubuntu-24.04": DefaultImage,
	"ubuntu-22.04": "linode/ubuntu22.04",
}

func imageName(image string) string {
	image = strings.TrimSpace(image)
	if alias, ok := imageAliases[image]; ok {
		return alias
	}
	return image
}

type accountKey struct {
	ID      int    `json:"id"`
	Label   string `json:"label"`
	SSHKey  string `json:"ssh_key"`
	Created string `json:"created"`
}

func keyBlob(line string) string {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}

// ensureSSHKey registers Bridge's onboarding key on the profile once and
// returns it. Linode injects the key at create, so the server accepts Bridge
// from its first boot with no user-data script. This is the pure topology.
func (p *Provider) ensureSSHKey(ctx context.Context, publicKey string) (string, error) {
	blob := keyBlob(publicKey)
	if blob == "" {
		return "", errors.Join(provider.ErrOnboardingKey, errors.New("the key is not an authorized-key line"))
	}
	keys, err := list(ctx, p.api(), "/profile/sshkeys", "data", func(k accountKey) string { return strconv.Itoa(k.ID) })
	if err != nil {
		return "", err
	}
	for _, k := range keys {
		if keyBlob(k.SSHKey) == blob {
			return k.SSHKey, nil
		}
	}
	var made accountKey
	body := struct {
		Label  string `json:"label"`
		SSHKey string `json:"ssh_key"`
	}{Label: "vrooli-compute-onboarding", SSHKey: publicKey}
	if err := p.api().Do(ctx, http.MethodPost, "/profile/sshkeys", nil, body, &made); err != nil {
		return "", errors.Join(provider.ErrOnboardingKey, err)
	}
	if made.ID <= 0 {
		return "", errors.Join(provider.ErrOnboardingKey, errors.New("the provider returned no key id"))
	}
	return publicKey, nil
}

func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	body := struct {
		Label          string   `json:"label"`
		Region         string   `json:"region"`
		Type           string   `json:"type"`
		Image          string   `json:"image"`
		AuthorizedKeys []string `json:"authorized_keys,omitempty"`
		Tags           []string `json:"tags,omitempty"`
		Booted         bool     `json:"booted"`
	}{
		Label:  "vrooli-compute-" + strconv.FormatInt(p.now().UnixNano(), 10),
		Region: spec.Region, Type: spec.Size, Image: imageName(spec.Image),
		Tags: provider.TagList(provider.Marks(spec.Tags)), Booted: true,
	}
	// Linode needs a root password unless it is given a key to trust instead.
	// Handing it the onboarding key is the only path that needs no secret.
	if key := strings.TrimSpace(spec.SSHAuthorizedKey); key != "" {
		trusted, err := p.ensureSSHKey(ctx, key)
		if err != nil {
			return provider.Instance{}, err
		}
		body.AuthorizedKeys = []string{trusted}
	}
	var made instance
	if err := p.api().Do(ctx, http.MethodPost, "/linode/instances", nil, body, &made); err != nil {
		return provider.Instance{}, err
	}
	if made.ID <= 0 || made.Created.IsZero() || made.Region != spec.Region || made.Type != spec.Size {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	for key, value := range provider.Marks(spec.Tags) {
		if !hasTag(made.Tags, key, value) {
			return provider.Instance{}, provider.ErrCreateResponseLost
		}
	}
	return made.instance(), nil
}

func hasTag(tags []string, key, value string) bool {
	return provider.ParseTags(tags)[key] == value
}

func (p *Provider) find(ctx context.Context, id string) (instance, error) {
	if !provider.NumericID(id) {
		return instance{}, errors.New("invalid Linode instance ID")
	}
	var out instance
	if err := p.api().Get(ctx, "/linode/instances/"+id, &out); err != nil {
		return instance{}, err
	}
	if strconv.Itoa(out.ID) != id {
		return instance{}, errors.New("Linode returned a different instance")
	}
	return out, nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	found, err := p.find(ctx, id)
	if err != nil {
		return provider.Instance{}, err
	}
	return found.instance(), nil
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	servers, err := list(ctx, p.api(), "/linode/instances", "data", func(s instance) string { return strconv.Itoa(s.ID) })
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
	if !provider.NumericID(id) {
		return errors.New("invalid Linode instance ID")
	}
	return p.api().Do(ctx, http.MethodDelete, "/linode/instances/"+id, nil, nil, nil)
}

func (*Provider) ServerPage(serverID string) string {
	return "https://cloud.linode.com/linodes/" + serverID
}

// list reads every page or fails. Linode answers with the rows under "data" and
// the paging beside them, so a partial list never passes for the whole.
func list[T any](ctx context.Context, api provider.API, path, field string, id func(T) string) ([]T, error) {
	pages := provider.Paging{
		At: func(page int) string {
			separator := "?"
			if strings.Contains(path, "?") {
				separator = "&"
			}
			return fmt.Sprintf("%s%spage_size=100&page=%d", path, separator, page)
		},
		Next: func(raw map[string]json.RawMessage, page, rows, total int) (int, error) {
			var pages int
			if len(raw["pages"]) > 0 {
				if err := json.Unmarshal(raw["pages"], &pages); err != nil {
					return 0, fmt.Errorf("decode Linode page: %w", err)
				}
			}
			if pages <= page {
				return 0, nil
			}
			return page + 1, nil
		},
	}
	return provider.ReadPages(ctx, api, pages, field, id)
}
