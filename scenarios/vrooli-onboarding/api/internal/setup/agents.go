package setup

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	harnesscatalog "github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/vrooli/internal/appinstall"
)

// Agent is a coding agent that can do a person's jobs, before anybody looked at
// this computer.
type Agent struct {
	harnesscatalog.Descriptor
	// Role is the way of working that uses this agent and no other.
	Role string
	// Bill says who is paid, by its ID in rules.json.
	Bill string
	// Key is what it needs when it has no plan of its own.
	Key *AgentKey
	// Local is set when it works with a model on this computer.
	Local *LocalModel
}

// LocalID is the choice of a model on this computer, whichever agent runs it.
const LocalID = "local"

// LocalModel is a model that runs here, and what its owner says it needs.
type LocalModel struct {
	// Part is the shared part that runs it, and PartName what a person calls that.
	Part, PartName, Model string
	// Entry is the file, below the part's own folder, that is there once the model
	// is downloaded. Empty: nobody can say.
	Entry              string
	Graphics, Download uint64
	// Spare is the disk that has to stay free beside the download.
	Spare uint64
}

// LocalRoom is what this computer has for a model of its own. Known says that the
// card and the disk could be seen.
type LocalRoom struct {
	Known          bool
	Graphics, Disk uint64
	// PartHere says that the part that runs it is here, and Downloaded that the
	// model is too.
	PartHere, Downloaded bool
}

// AgentKey is a key that a coding agent works with.
type AgentKey struct{ LogicalID, Field, From string }

type billData struct {
	ID   string `json:"id"`
	Said string `json:"said"`
	// Extra says that a job adds, or may add, something to a bill.
	Extra bool `json:"extra"`
}

// agentsData are the words about coding agents. Which agents there are, and what
// they need, is not in it: the app that runs them knows that.
type agentsData struct {
	// Roles is the file in the folder of that app with its ways of working.
	Roles string `json:"roles"`
	// Bills are in the order in which they are offered.
	Bills []billData `json:"bills"`
	// App is the app that adds an agent and signs a person in, and Path its page
	// for one agent.
	App  string `json:"app"`
	Path string `json:"path"`
	// NotOffered are ways of working that a person cannot choose here yet, because
	// something else pays than the agent's own account and nobody could say so.
	NotOffered []string `json:"notOffered"`
	// Local are the words about a model on this computer.
	Local localWords `json:"local"`
	// Pages are where a maker says how to do that, for when that app is not open.
	Pages map[string]string `json:"pages"`
}

type localWords struct {
	Name       string `json:"name"`
	Entry      string `json:"entry"`
	Download   string `json:"download"`
	Unseen     string `json:"unseen"`
	Graphics   string `json:"graphics"`
	NoGraphics string `json:"noGraphics"`
	Disk       string `json:"disk"`
	Less       string `json:"less"`
	First      string `json:"first"`
	PartPath   string `json:"partPath"`
}

const unknownBill = "unknown"

// Agents lists the coding agents for a person's own jobs. They are the ways of
// working beneath the usual one that name one agent.
func Agents(root string) ([]Agent, error) {
	var ways struct {
		Usual string `json:"defaultRole"`
		Roles map[string]struct {
			Candidates []struct {
				Runner string `json:"runner"`
				Role   string `json:"resourceRole"`
			} `json:"candidates"`
		} `json:"roles"`
	}
	if err := readJSON(filepath.Join(root, "scenarios", WordsFor("work").Owner, filepath.FromSlash(data.Agents.Roles)), &ways); err != nil {
		return nil, fmt.Errorf("the ways of working are not known: %w", err)
	}
	catalog, err := harnesscatalog.Load(root)
	if err != nil {
		return nil, err
	}
	var agents []Agent
	for _, role := range slices.Sorted(maps.Keys(ways.Roles)) {
		candidates := ways.Roles[role].Candidates
		if role != ways.Usual && !strings.HasPrefix(role, ways.Usual+".") || len(candidates) != 1 {
			continue
		}
		if slices.Contains(data.Agents.NotOffered, strings.TrimPrefix(role, ways.Usual+".")) {
			continue
		}
		harness, known := catalog.Lookup(candidates[0].Runner)
		if !known {
			continue
		}
		agent := Agent{Descriptor: harness, Role: role}
		if err = agent.needs(root, candidates[0].Role); err != nil {
			return nil, fmt.Errorf("what %s needs is not known: %w", harness.DisplayName, err)
		}
		if !slices.ContainsFunc(agents, func(other Agent) bool { return other.helperID() == agent.helperID() }) {
			agents = append(agents, agent)
		}
	}
	return agents, nil
}

func (a Agent) helperID() string {
	if a.Local != nil {
		return LocalID
	}
	return a.ID
}

// needs reads who is paid when the agent does this kind of work, and the key or
// the model on this computer that takes.
func (a *Agent) needs(root, role string) error {
	folder := filepath.Join(root, "resources", a.Resource)
	var policy struct {
		Billing struct {
			Sources []struct {
				ID    string `json:"id"`
				Label string `json:"label"`
				Mode  string `json:"billing_mode"`
				Key   string `json:"credential_key"`
			} `json:"sources"`
		} `json:"billing"`
		Roles map[string]struct {
			Model  string `json:"model"`
			Models []struct {
				Model  string `json:"model"`
				Source string `json:"source"`
			} `json:"models"`
		} `json:"roles"`
	}
	if err := readJSON(filepath.Join(folder, "model-policy.json"), &policy); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			a.Bill = unknownBill
			return nil
		}
		return err
	}
	from := ""
	for _, model := range policy.Roles[role].Models {
		if model.Model == policy.Roles[role].Model {
			from = model.Source
		}
	}
	for _, source := range policy.Billing.Sources {
		if source.ID != from || from == "" {
			continue
		}
		a.Bill = source.Mode
		if source.Mode == "local" {
			var err error
			a.Local, err = localModel(root, source.ID, role)
			return err
		}
		if source.Mode == "subscription" || source.Key == "" {
			return nil
		}
		var manifest struct {
			Credentials struct {
				Descriptors []struct {
					LogicalID string `json:"logical_id"`
					Field     string `json:"field"`
					Env       string `json:"env"`
				} `json:"descriptors"`
			} `json:"credentials"`
		}
		if err := readJSON(filepath.Join(folder, "resource.json"), &manifest); err != nil {
			return err
		}
		for _, key := range manifest.Credentials.Descriptors {
			if key.Env == source.Key {
				a.Key = &AgentKey{LogicalID: key.LogicalID, Field: key.Field, From: source.Label}
				return nil
			}
		}
		return fmt.Errorf("no key goes with %s", source.Label)
	}
	a.Bill = unknownBill
	return nil
}

// localModel reads what a model on this computer needs from the part that runs it.
func localModel(root, part, role string) (*LocalModel, error) {
	var policy struct {
		Roles map[string]struct {
			Model string `json:"model"`
		} `json:"roles"`
		Models map[string]struct {
			Disk     float64 `json:"disk_size_gb_estimate"`
			Graphics float64 `json:"vram_gb_estimate"`
		} `json:"models"`
		Constraints struct {
			Spare float64 `json:"minimum_host_disk_headroom_gb"`
		} `json:"constraints"`
	}
	var manifest struct {
		Name string `json:"display_name"`
	}
	folder := filepath.Join(root, "resources", part)
	if err := errors.Join(readJSON(filepath.Join(folder, "model-policy.json"), &policy), readJSON(filepath.Join(folder, "resource.json"), &manifest)); err != nil {
		return nil, err
	}
	name := policy.Roles[role].Model
	model, known := policy.Models[name]
	if !known || model.Disk <= 0 || model.Graphics <= 0 {
		return nil, fmt.Errorf("%s does not say what its model for %s needs", part, role)
	}
	bytes := func(gb float64) uint64 { return uint64(gb * (1 << 30)) }
	entry := ""
	if family, tag, ok := strings.Cut(name, ":"); ok && !strings.Contains(family, "/") {
		entry = fill(fill(data.Agents.Local.Entry, "name", family), "tag", tag)
	}
	return &LocalModel{
		Part: part, PartName: cmp.Or(manifest.Name, part), Model: name, Entry: entry,
		Graphics: bytes(model.Graphics), Download: bytes(model.Disk), Spare: bytes(policy.Constraints.Spare),
	}, nil
}

func readJSON(path string, into any) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(content, into)
}

// Eyes look at this computer. SignedIn answers nil when nobody can tell, and
// whether the agent is here at all. HasKey answers whether a key is here, and
// whether that could be seen.
type Eyes struct {
	SignedIn func(ctx context.Context, agent Agent) (signedIn *bool, here bool)
	HasKey   func(ctx context.Context, key AgentKey) (has, seen bool)
	// Page returns the address of a page of another app, empty while it is not open.
	Page func(ctx context.Context, app, path string) string
	// Room looks what this computer has for a model of its own. Without it no such
	// model is offered.
	Room func(ctx context.Context, model LocalModel) LocalRoom
}

// Helpers says of each agent whether it works on this computer, and else what is
// missing. The ones that work come first, then the ones that are here, and within
// those what the person already pays for.
func (e Eyes) Helpers(ctx context.Context, agents []Agent) []Helper {
	if e.Room == nil {
		agents = slices.DeleteFunc(slices.Clone(agents), func(agent Agent) bool { return agent.Local != nil })
	}
	helpers := make([]Helper, len(agents))
	var asking sync.WaitGroup
	for index, agent := range agents {
		asking.Go(func() { helpers[index] = e.look(ctx, agent) })
	}
	asking.Wait()
	slices.SortStableFunc(helpers, func(a, b Helper) int {
		return cmp.Or(cmp.Compare(a.rank(), b.rank()), cmp.Compare(a.bill, b.bill))
	})
	return helpers
}

func (e Eyes) look(ctx context.Context, agent Agent) Helper {
	helper := Helper{ID: agent.helperID(), Name: agent.DisplayName, Role: agent.Role}
	helper.bill = slices.IndexFunc(data.Agents.Bills, func(bill billData) bool { return bill.ID == agent.Bill })
	if helper.bill < 0 {
		helper.bill = slices.IndexFunc(data.Agents.Bills, func(bill billData) bool { return bill.ID == unknownBill })
	}
	helper.Cost, helper.Extra = data.Agents.Bills[helper.bill].Said, data.Agents.Bills[helper.bill].Extra
	if agent.Key == nil {
		// Some providers charge the signed-in account directly.
		helper.Cost = fill(helper.Cost, "from", agent.DisplayName)
	}
	helper.SignedIn, helper.Here = e.SignedIn(ctx, agent)
	if agent.Local != nil {
		return e.lookLocal(ctx, agent, helper)
	}
	works := false
	if agent.Key != nil {
		helper.Cost = fill(helper.Cost, "from", agent.Key.From)
		// The key comes first: whatever starts the agent hands it the key that is here.
		has, seen := e.HasKey(ctx, *agent.Key)
		if !seen || !has {
			helper.MendURL = "/keys/" + agent.Key.LogicalID + "/" + agent.Key.Field
			helper.Missing = "It needs a key from " + agent.Key.From + "."
			if !seen {
				helper.Missing = "We could not check the key from " + agent.Key.From + ". Check it in Keys and try again."
			}
			return helper
		}
		works = true
	}
	switch {
	case !helper.Here:
		helper.Missing = "It is not on this computer yet."
	case !works && helper.SignedIn == nil:
		helper.Missing = "We could not verify your sign-in. Check your account or choose another coding agent."
	case !works && helper.SignedIn != nil && !*helper.SignedIn:
		helper.Missing = "You are signed out of it."
	default:
		return helper
	}
	e.mend(ctx, agent, &helper)
	return helper
}

// mend says where a person adds an agent or signs in to it: in another app of
// this Vrooli, or with its maker.
func (e Eyes) mend(ctx context.Context, agent Agent, helper *Helper) {
	page := e.Page(ctx, data.Agents.App, data.Agents.Path+agent.ID)
	helper.MendURL, helper.mendInApp = cmp.Or(page, data.Agents.Pages[agent.ID]), page != ""
}

// lookLocal says whether a model on this computer can do the work. One that does
// not fit has no way to mend that, only the reason.
func (e Eyes) lookLocal(ctx context.Context, agent Agent, helper Helper) Helper {
	words, model, room := data.Agents.Local, *agent.Local, e.Room(ctx, *agent.Local)
	helper.Name, helper.SignedIn = words.Name, nil // Nobody signs in to a model of one's own.
	if !room.Downloaded {
		helper.Cost += " " + fill(words.Download, "size", appinstall.Size(model.Download))
	}
	switch disk := model.Download + model.Spare; {
	case !room.Known:
		helper.Missing = words.Unseen
	case room.Graphics == 0:
		helper.Missing = fill(words.NoGraphics, "need", appinstall.Size(model.Graphics))
	case room.Graphics < model.Graphics:
		helper.Missing = lacks(words.Graphics, model.Graphics, room.Graphics)
	case !room.Downloaded && room.Disk < disk:
		helper.Missing = lacks(words.Disk, disk, room.Disk)
	case !helper.Here:
		helper.Missing = fill(words.First, "part", agent.DisplayName)
		e.mend(ctx, agent, &helper)
	case !room.PartHere:
		helper.Missing, helper.MendURL = fill(words.First, "part", model.PartName), words.PartPath+model.Part
	}
	helper.Here = helper.Here && room.Downloaded // The agent alone is not the model.
	return helper
}

// lacks says how much is needed and how much there is, also when both round to
// the same number.
func lacks(text string, need, has uint64) string {
	there := appinstall.Size(has)
	if there == appinstall.Size(need) {
		there = data.Agents.Local.Less
	}
	return fill(fill(text, "need", appinstall.Size(need)), "has", there)
}
