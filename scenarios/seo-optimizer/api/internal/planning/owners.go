package planning

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/timerequests"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts"
	desk "github.com/vrooli/vrooli/packages/proto/gen/go/content-desk/v1/artifacts/artifacts_v1connect"
)

type Command struct {
	Project  string `json:"project"`
	Task     string `json:"task"`
	Revision int64  `json:"revision"`
	Action   string `json:"action"`
	Account  int    `json:"account"`
	Version  int64  `json:"version"`
	Time     string `json:"time"`
	Caption  string `json:"caption"`
}

func (c Command) Owner() string {
	switch c.Action {
	case "reserve", "withdraw", "review":
		return "personal-planner"
	case "draft":
		return "content-desk"
	case "channels", "prepare", "propose", "cancel":
		return "channel-manager"
	}
	return ""
}

var client = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

type Owners struct {
	Resolve func(context.Context, string) (string, error)
	Planner *timerequests.Client
}

func Connected() Owners {
	return Owners{Resolve: discovery.ResolveScenarioURLDefault, Planner: planner}
}

func (o Owners) Run(ctx context.Context, c Command, site string, t Task) (any, error) {
	id := fmt.Sprintf("seo-%x", sha256.Sum256([]byte(c.Project+"/"+t.ID)))
	owner := c.Owner()
	if owner == "personal-planner" {
		v, err := o.review(ctx, c.Action, id, t)
		if err != nil {
			return nil, errors.New("Personal Planner could not confirm this request. Check the service, time request credential and app policy.")
		}
		return v, nil
	}
	if owner == "" || t.Type > 1 {
		return nil, errors.New("choose an editorial page")
	}
	base, err := o.Resolve(ctx, owner)
	if err != nil {
		return nil, fmt.Errorf("%s is unavailable. Start the service and retry", owner)
	}
	if owner == "content-desk" {
		if strings.TrimSpace(t.Body) == "" {
			return nil, errors.New("save a private draft first")
		}
		digest := sha256.Sum256([]byte(id + t.Body))
		r, err := desk.NewArtifactsServiceClient(client, base).CreateDraft(ctx, connect.NewRequest(&v1.CreateDraftRequest{Body: t.Body, Channel: "website", Format: "text", OneOff: true, IdempotencyKey: fmt.Sprintf("seo-%x", digest)}))
		if err != nil || r.Msg.GetDraft().GetId() == "" {
			return nil, errors.New("Content Desk did not confirm a draft. Check the connection and retry the same revision")
		}
		return map[string]string{"id": r.Msg.Draft.Id, "status": r.Msg.Draft.Status}, nil
	}
	root, err := url.Parse(site)
	if err != nil || root.Host == "" {
		return nil, errors.New("check the project address")
	}
	path, err := url.ParseRequestURI(t.Path)
	if err != nil || path.IsAbs() || path.Host != "" {
		return nil, errors.New("check the page path")
	}
	return c.channel(ctx, strings.TrimRight(base, "/")+"/api/v1/workspace", root.ResolveReference(path).String(), id, t)
}

type account struct {
	Platform string `json:"p"`
	Handle   string `json:"h"`
	Mode     string `json:"mode"`
}

type workspace struct {
	Revision int64                      `json:"revision"`
	State    map[string]json.RawMessage `json:"state"`
}

type post struct {
	ID        int64  `json:"id"`
	Account   int    `json:"a"`
	Rev       int    `json:"rev"`
	Art       int    `json:"art"`
	Name      string `json:"name"`
	Copy      string `json:"copy"`
	Link      string `json:"link"`
	Day       string `json:"d"`
	Time      string `json:"t"`
	Status    string `json:"st"`
	Source    string `json:"source"`
	Brief     string `json:"seoBrief"`
	Campaign  string `json:"campaign"`
	ReleaseID string `json:"releaseId,omitempty"`
}

func exchange(ctx context.Context, endpoint string, input *workspace) (workspace, error) {
	method := http.MethodGet
	var data []byte
	if input != nil {
		method = http.MethodPut
		data, _ = json.Marshal(input)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
	if err != nil {
		return workspace{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return workspace{}, errors.New("Channel Manager is unavailable")
	}
	defer resp.Body.Close()
	dec := json.NewDecoder(io.LimitReader(resp.Body, 9<<20))
	if resp.StatusCode != 200 {
		var failure struct{ Error string }
		if dec.Decode(&failure) == nil && failure.Error != "" {
			return workspace{}, errors.New(failure.Error)
		}
		return workspace{}, errors.New("Channel Manager could not confirm the campaign")
	}
	var w workspace
	if dec.Decode(&w) != nil || len(w.State["s"]) == 0 {
		return w, errors.New("set up a campaign in Channel Manager first")
	}
	return w, nil
}

// Preserve unknown workspace fields exactly. Channel Manager performs the
// final revision, destination, cadence, approval and media checks on save.
func (c Command) channel(ctx context.Context, endpoint, link, id string, t Task) (any, error) {
	w, err := exchange(ctx, endpoint, nil)
	if err != nil {
		return nil, err
	}
	var campaign map[string]json.RawMessage
	var accounts []account
	var posts []json.RawMessage
	var name string
	var prefs struct{ Zone string }
	if json.Unmarshal(w.State["s"], &campaign) != nil || json.Unmarshal(campaign["name"], &name) != nil || json.Unmarshal(campaign["posts"], &posts) != nil || json.Unmarshal(campaign["accounts"], &accounts) != nil || len(accounts) == 0 {
		return nil, errors.New("add an account in Channel Manager first")
	}
	_ = json.Unmarshal(w.State["prefs"], &prefs)
	var related []post
	index := -1
	hash := sha256.Sum256([]byte(fmt.Sprintf("%s/%d", id, c.Account)))
	pid := int64(binary.BigEndian.Uint64(hash[:])>>12) + 1
	for i, raw := range posts {
		var p post
		if json.Unmarshal(raw, &p) != nil {
			return nil, errors.New("check the campaign format")
		}
		if p.Brief == id || p.Source == id {
			related = append(related, p)
		}
		if p.ID == pid {
			if p.Brief != id && p.Source != id {
				return nil, errors.New("post id in use")
			}
			index = i
		}
	}
	if c.Action == "channels" {
		return map[string]any{"accounts": accounts, "revision": w.Revision, "posts": related, "campaign": name, "zone": prefs.Zone}, nil
	}
	if c.Version != w.Revision || c.Account < 0 || c.Account >= len(accounts) {
		return nil, errors.New("refresh the campaign before continuing")
	}
	var p post
	if index >= 0 {
		_ = json.Unmarshal(posts[index], &p)
	}
	if c.Action == "cancel" {
		if p.ReleaseID != "" || p.Status != "Review" && p.Status != "Draft" {
			return nil, errors.New("cancel reserved releases in Channel Manager")
		}
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(posts[index], &fields)
		fields["st"] = json.RawMessage(`"Canceled"`)
		posts[index], _ = json.Marshal(fields)
		p.Status = "Canceled"
	} else {
		if index >= 0 && p.Status != "Canceled" {
			return nil, errors.New("this page already has a post here. Edit it in Channel Manager")
		}
		if !date(t.Target) || strings.TrimSpace(c.Caption) == "" {
			return nil, errors.New("add a publication target and a caption first")
		}
		if _, err = time.Parse("15:04", c.Time); err != nil {
			return nil, errors.New("choose a time")
		}
		state := "Draft"
		if c.Action == "propose" {
			state = "Review"
		}
		p = post{ID: pid, Account: c.Account, Rev: p.Rev + 1, Art: 4, Name: t.Title, Copy: c.Caption, Link: link, Day: t.Target, Time: c.Time, Status: state, Source: "SEO Optimizer", Brief: id, Campaign: name}
		raw, _ := json.Marshal(p)
		if index < 0 {
			posts = append(posts, raw)
		} else {
			posts[index] = raw
		}
	}
	campaign["posts"], _ = json.Marshal(posts)
	w.State["s"], _ = json.Marshal(campaign)
	if _, err = exchange(ctx, endpoint, &w); err != nil {
		return nil, err
	}
	return p, nil
}
