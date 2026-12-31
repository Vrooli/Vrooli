// Package runpod adapts RunPod's REST API to Compute Manager's provider
// boundary. Shapes follow https://docs.runpod.io/api-reference-v2/openapi.json.
// It has never run against the live service.
//
// RunPod can also halt a pod without ending it, and then charges twice the
// normal price for its disk. Ending here therefore always means deleting.
package runpod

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

const DefaultBaseURL = "https://api.runpod.io"

// Room for the image, the model being worked on and its results.
const diskGB = 100

type TokenSource func(context.Context) (string, error)

type Provider struct {
	BaseURL    string
	HTTPClient *http.Client
	Token      TokenSource
	Now        func() time.Time
}

func (*Provider) Name() string { return "runpod" }

// Billed per second: https://docs.runpod.io/pods/pricing.
func (*Provider) Facts() provider.BillingFacts {
	return provider.BillingFacts{RoundingUnit: time.Second, MinimumBillable: time.Second, StoppedStillBills: true}
}
func (*Provider) SupportsExactAbsence() {}

// RentsContainers: a pod runs one start command and has no service manager.
func (*Provider) RentsContainers() {}

// CannotJoin: a pod runs one start command, so nothing in it runs a service
// for Bridge to join.
func (*Provider) CannotJoin() {}

func (p *Provider) api() provider.API {
	base := p.BaseURL
	if base == "" {
		base = DefaultBaseURL
	}
	return provider.API{Name: "RunPod", BaseURL: base, HTTPClient: p.HTTPClient, Token: p.Token, Explain: explain}
}

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func explain(status int, body []byte) provider.Reason {
	var answer struct {
		Status int    `json:"status"`
		Detail string `json:"detail"`
		Code   string `json:"code"`
	}
	_ = json.Unmarshal(body, &answer)
	reason := provider.Reason{Code: answer.Code}
	detail := strings.ToLower(answer.Detail)
	switch {
	case status == http.StatusNotFound && answer.Status == http.StatusNotFound:
		reason.Err = provider.ErrInstanceNotFound
	case status == http.StatusForbidden:
		reason.Err = provider.ErrKeyRefused
	case status == http.StatusPaymentRequired:
		reason.Code = "insufficient_balance"
	case status == http.StatusBadRequest && (strings.Contains(detail, "capacity") || strings.Contains(detail, "instances available") || strings.Contains(detail, "could not be placed")):
		// The documentation says a full data center has no code of its own.
		reason.Err = provider.ErrSoldOut
	}
	return reason
}

type pod struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Image  string            `json:"image"`
	Env    map[string]string `json:"env"`
	Center *string           `json:"dataCenterId"`
	GPU    *struct {
		ID    string `json:"id"`
		Count int    `json:"count"`
	} `json:"gpu"`
	SSH *struct {
		Direct *struct {
			Host     string `json:"host"`
			Port     int    `json:"port"`
			Username string `json:"username"`
		} `json:"direct"`
	} `json:"ssh"`
	Mounts struct {
		Network []struct {
			VolumeID string `json:"volumeId"`
		} `json:"network"`
	} `json:"mounts"`
	CreatedAt time.Time `json:"createdAt"`
}

// A pod carries our mark in its environment, the one place that is set at
// create and read back in every list.
var markNames = map[string]string{
	provider.MarkManaged: "VROOLI_MANAGED",
	provider.MarkIntent:  "VROOLI_INTENT_ID",
	provider.MarkBinding: "VROOLI_BINDING",
}

func (d pod) instance() provider.Instance {
	out := provider.Instance{ID: d.ID, Name: d.Name, Image: d.Image, CreatedAt: d.CreatedAt.UTC(), Tags: map[string]string{}}
	if d.Center != nil {
		out.Region = *d.Center
	}
	if d.GPU != nil {
		out.Size = sizeName(d.GPU.ID, d.GPU.Count)
	}
	if d.SSH != nil && d.SSH.Direct != nil {
		out.Address, out.SSHPort, out.SSHUser = d.SSH.Direct.Host, d.SSH.Direct.Port, d.SSH.Direct.Username
	}
	for mark, name := range markNames {
		if value := d.Env[name]; value != "" {
			out.Tags[mark] = value
		}
	}
	return out
}

// A size is a GPU type and how many: "4x NVIDIA GeForce RTX 4090".
func sizeName(gpu string, count int) string {
	if count <= 1 {
		return gpu
	}
	return strconv.Itoa(count) + "x " + gpu
}

var manyGPUs = regexp.MustCompile(`^([1-9][0-9]?)x (.+)$`)

func parseSize(size string) (gpu string, count int) {
	if parts := manyGPUs.FindStringSubmatch(size); parts != nil {
		count, _ = strconv.Atoi(parts[1])
		return parts[2], count
	}
	return size, 1
}

func (p *Provider) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	gpu, count := parseSize(spec.Size)
	if gpu == "" || spec.Region == "" || spec.Image == "" {
		return provider.Instance{}, errors.New("a RunPod rental needs a GPU type, a data center and a container image")
	}
	env := map[string]string{}
	marks := provider.Marks(spec.Tags)
	for mark, value := range marks {
		env[markNames[mark]] = value
	}
	if spec.SSHAuthorizedKey != "" {
		env["PUBLIC_KEY"] = spec.SSHAuthorizedKey
	}
	body := map[string]any{
		"name": "vrooli-compute-" + strconv.FormatInt(p.now().UnixNano(), 10), "image": spec.Image, "disk": diskGB,
		"cloud": "SECURE", "dataCenterIds": []string{spec.Region}, "gpu": map[string]any{"id": gpu, "count": count},
		"env": env, "ports": []string{"22/tcp"}, "startSsh": true,
	}
	if spec.UserData != "" {
		// A pod is a container. Nothing in it reads cloud-init.
		if !strings.HasPrefix(spec.UserData, "#!") {
			return provider.Instance{}, errors.New("a RunPod rental runs a start script, not cloud-init")
		}
		body["entrypoint"], body["cmd"] = []string{"/bin/sh", "-c"}, []string{spec.UserData}
	}
	header := http.Header{}
	if id := marks[provider.MarkIntent]; id != "" {
		header.Set("Idempotency-Key", id)
	}
	var made pod
	if err := p.api().Do(ctx, http.MethodPost, "/v2/pods", header, body, &made); err != nil {
		return provider.Instance{}, err
	}
	got := made.instance()
	if made.ID == "" || got.Size != spec.Size || (got.Region != "" && got.Region != spec.Region) {
		return provider.Instance{}, provider.ErrCreateResponseLost
	}
	got.Region = spec.Region
	return got, nil
}

var plainID = regexp.MustCompile(`^[0-9A-Za-z_-]{1,64}$`)

func (p *Provider) pod(ctx context.Context, id string) (pod, error) {
	if !plainID.MatchString(id) {
		return pod{}, errors.New("invalid RunPod pod ID")
	}
	var out pod
	if err := p.api().Get(ctx, "/v2/pods/"+id, &out); err != nil {
		return pod{}, err
	}
	if out.ID != id {
		return pod{}, errors.New("RunPod returned a different pod")
	}
	return out, nil
}

func (p *Provider) Describe(ctx context.Context, id string) (provider.Instance, error) {
	found, err := p.pod(ctx, id)
	if err != nil {
		return provider.Instance{}, err
	}
	return found.instance(), nil
}

func (p *Provider) pods(ctx context.Context) ([]pod, error) {
	return list(ctx, p.api(), "/v2/pods?includeClusterPods=true", "pods", func(d pod) string { return d.ID })
}

func (p *Provider) List(ctx context.Context) ([]provider.Instance, error) {
	pods, err := p.pods(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]provider.Instance, 0, len(pods))
	for _, item := range pods {
		out = append(out, item.instance())
	}
	return out, nil
}

func (p *Provider) Destroy(ctx context.Context, id string) error {
	if !plainID.MatchString(id) {
		return errors.New("invalid RunPod pod ID")
	}
	return p.api().Do(ctx, http.MethodDelete, "/v2/pods/"+id, nil, nil, nil)
}

func (*Provider) ServerPage(serverID string) string {
	return "https://console.runpod.io/pods?id=" + url.QueryEscape(serverID)
}

// list follows the cursor to the end or fails, so a partial list never passes
// for the whole.
func list[T any](ctx context.Context, api provider.API, path, field string, id func(T) string) ([]T, error) {
	items, seen, cursor := []T{}, map[string]bool{}, ""
	for page := 0; page < 256; page++ {
		at := path
		if cursor != "" {
			separator := "?"
			if strings.Contains(path, "?") {
				separator = "&"
			}
			at += separator + "cursor=" + url.QueryEscape(cursor)
		}
		var raw map[string]json.RawMessage
		if err := api.Get(ctx, at, &raw); err != nil {
			return nil, err
		}
		var rows []T
		if err := json.Unmarshal(raw[field], &rows); err != nil || rows == nil {
			return nil, fmt.Errorf("RunPod list is missing %s", field)
		}
		for _, row := range rows {
			if id(row) == "" || seen[id(row)] {
				return nil, fmt.Errorf("RunPod %s changed while being read", field)
			}
			seen[id(row)] = true
			items = append(items, row)
		}
		var next struct {
			Cursor *string `json:"nextCursor"`
			More   *bool   `json:"hasNextPage"`
		}
		if err := json.Unmarshal(raw["pagination"], &next); err != nil || next.More == nil {
			return nil, fmt.Errorf("RunPod %s do not say whether there are more", field)
		}
		if !*next.More {
			return items, nil
		}
		if next.Cursor == nil || *next.Cursor == "" || *next.Cursor == cursor {
			return nil, fmt.Errorf("RunPod %s are incomplete", field)
		}
		cursor = *next.Cursor
	}
	return nil, fmt.Errorf("RunPod %s exceeded the page bound", field)
}
