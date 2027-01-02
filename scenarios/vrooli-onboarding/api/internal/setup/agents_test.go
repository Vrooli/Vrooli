package setup

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/proto"
)

var repository = filepath.Join("..", "..", "..", "..", "..")

func realAgents(t *testing.T) []Agent {
	t.Helper()
	agents, err := Agents(repository)
	if err != nil {
		t.Fatal(err)
	}
	return agents
}

// sees is a computer with some agents, some of them signed in or out, and some
// keys.
type sees struct {
	here map[string]*bool
	keys []string
	shut bool
	// open says that the app that signs a person in is open.
	open bool
	// room is what it has for a model of its own. Nil: nobody looks.
	room *LocalRoom
}

func (s sees) helpers(t *testing.T, agents []Agent) []Helper {
	eyes := Eyes{
		SignedIn: func(_ context.Context, agent Agent) (*bool, bool) { in, here := s.here[agent.ID]; return in, here },
		HasKey: func(_ context.Context, key AgentKey) (bool, bool) {
			return slices.Contains(s.keys, key.LogicalID+"/"+key.Field), !s.shut
		},
		Page: func(_ context.Context, app, path string) string {
			if !s.open {
				return ""
			}
			return app + path
		},
	}
	if s.room != nil {
		eyes.Room = func(context.Context, LocalModel) LocalRoom { return *s.room }
	}
	return eyes.Helpers(t.Context(), agents)
}

func ids(helpers []Helper) (list []string) {
	for _, helper := range helpers {
		list = append(list, helper.ID)
	}
	return list
}

// What we say about real agents follows from the data of the app that runs them.
func TestEveryAgentThatCanDoAPersonsJobsIsKnown(t *testing.T) {
	roles := map[string]bool{}
	local := false
	for _, agent := range realAgents(t) {
		if local = local || agent.Local != nil; agent.Local != nil && agent.Local.Entry == "" {
			t.Errorf("nobody can see whether %s is downloaded", agent.Local.Model)
		}
		if roles[agent.Role] || agent.DisplayName == "" {
			t.Errorf("%s has no name or shares its way of working: %+v", agent.ID, agent)
		}
		roles[agent.Role] = true
		if !strings.HasPrefix(data.Agents.Pages[agent.ID], "https://") {
			t.Errorf("nobody says where to get %s", agent.DisplayName)
		}
	}
	for id := range data.Agents.Pages {
		if !slices.ContainsFunc(realAgents(t), func(agent Agent) bool { return agent.ID == id }) {
			t.Errorf("there is a page for %s, which can do no job", id)
		}
	}
	if !local {
		t.Error("no way of working uses a model on this computer")
	}
	if len(roles) < 3 {
		t.Errorf("only %d agents are known", len(roles))
	}
}

func TestOnAnEmptyComputerEveryAgentSaysWhereToBegin(t *testing.T) {
	helpers := sees{}.helpers(t, realAgents(t))
	for _, helper := range helpers {
		if helper.Missing == "" || helper.MendURL == "" || helper.Here {
			t.Errorf("%s stands before a closed door: %+v", helper.Name, helper)
		}
	}
	if first := helpers[0].Cost; first != data.Agents.Bills[0].Said {
		t.Errorf("the first one offered is not one that a person already pays for: %s", first)
	}
}

// invented writes a house of agents nobody has heard of.
func invented(t *testing.T) []Agent {
	t.Helper()
	root := t.TempDir()
	write := func(name, content string) {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	agent := func(name, bills string) {
		write("resources/"+name+"/resource.json", `{"name":"`+name+`","harness":{"id":"`+name+`","binary":"`+name+`","display_name":"The `+name+`","icon":"x","home_isolation":{"kind":"none"},"features":{}},
			"credentials":{"descriptors":[{"logical_id":"vrooli/other","field":"token","env":"OTHER"},{"logical_id":"vrooli/meter","field":"key","env":"METER"}]}}`)
		if bills != "" {
			write("resources/"+name+"/model-policy.json", `{"billing":{"sources":[`+bills+`]},"roles":{"usual":{"model":"m2","models":[{"model":"m1","source":"elsewhere"},{"model":"m2","source":"mine"}]},"own":{"model":"engine/small","models":[{"model":"engine/small","source":"engine"}]}}}`)
		}
	}
	agent("coin", `{"id":"mine","label":"Meter","billing_mode":"metered","credential_key":"METER"}`)
	agent("home", `{"id":"mine","label":"Home","billing_mode":"metered","credential_key":""},{"id":"engine","label":"Here","billing_mode":"local","credential_key":""}`)
	write("resources/engine/resource.json", `{"name":"engine","display_name":"Engine"}`)
	write("resources/engine/model-policy.json", `{"roles":{"own":{"model":"small"}},"models":{"small":{"disk_size_gb_estimate":7,"vram_gb_estimate":12}},"constraints":{"minimum_host_disk_headroom_gb":20}}`)
	agent("plan", `{"id":"mine","label":"Plan","billing_mode":"subscription","credential_key":"OTHER"}`)
	agent("free", "")
	write("scenarios/"+WordsFor("work").Owner+"/"+data.Agents.Roles, `{"defaultRole":"usual","roles":{
		"usual":{"candidates":[{"runner":"coin","resourceRole":"usual"}]},
		"usual.free":{"candidates":[{"runner":"free","resourceRole":"usual"}]},
		"usual.credits":{"candidates":[{"runner":"home","resourceRole":"usual"}]},
		"usual.home":{"candidates":[{"runner":"home","resourceRole":"usual"}]},
		"usual.here":{"candidates":[{"runner":"home","resourceRole":"own"}]},
		"usual.plan":{"candidates":[{"runner":"plan","resourceRole":"usual"}]},
		"usual.both":{"candidates":[{"runner":"plan","resourceRole":"usual"},{"runner":"coin","resourceRole":"usual"}]},
		"usual.gone":{"candidates":[{"runner":"nobody","resourceRole":"usual"}]},
		"review":{"candidates":[{"runner":"plan","resourceRole":"usual"}]}}}`)
	agents, err := Agents(root)
	if err != nil {
		t.Fatal(err)
	}
	return agents
}

func TestTheListOfAgentsIsNotOurs(t *testing.T) {
	agents := invented(t)
	roles := map[string]string{}
	for _, agent := range agents {
		roles[agent.ID] = agent.Role
	}
	if roles["home"] != "usual.home" {
		t.Errorf("a person who chose an agent pays another way than it says: %s", roles["home"])
	}
	if len(agents) != 5 || roles["coin"] != "usual" || roles["plan"] != "usual.plan" {
		t.Fatalf("the agents are %v", roles)
	}
	// First your own plan or account, then this computer, then what costs extra.
	if got := ids(sees{room: &LocalRoom{}}.helpers(t, agents)); !slices.Equal(got, []string{"plan", "free", LocalID, "coin", "home"}) {
		t.Errorf("they are offered as %v", got)
	}
}

func TestWhatAnAgentLacksIsSaidWithWhereToMendIt(t *testing.T) {
	agents := invented(t)
	in, out := proto.Bool(true), proto.Bool(false)
	one := func(computer sees, id string) Helper {
		t.Helper()
		for _, helper := range computer.helpers(t, agents) {
			if helper.ID == id {
				return helper
			}
		}
		t.Fatalf("%s is not offered", id)
		return Helper{}
	}
	key := "vrooli/meter/key"
	for _, c := range []struct {
		why, id, missing, mend string
		computer               sees
	}{
		{"no key", "coin", "It needs a key from Meter.", "/keys/" + key, sees{here: map[string]*bool{"coin": nil}}},
		{"no key and not here: the key first", "coin", "It needs a key from Meter.", "/keys/" + key, sees{}},
		{"a key and not here", "coin", "It is not on this computer yet.", "", sees{keys: []string{key}}},
		{"a key and here", "coin", "", "", sees{keys: []string{key}, here: map[string]*bool{"coin": nil}}},
		{"nobody can see the keys", "coin", "We could not check the key from Meter. Check it in Keys and try again.", "/keys/" + key, sees{shut: true, here: map[string]*bool{"coin": nil}}},
		{"inconclusive sign-in", "plan", "We could not verify your sign-in. Check your account or choose another coding agent.", "", sees{here: map[string]*bool{"plan": nil}}},
		{"signed out", "plan", "You are signed out of it.", "", sees{here: map[string]*bool{"plan": out}}},
		{"signed out, and there is a page for it", "plan", "You are signed out of it.", data.Agents.App + data.Agents.Path + "plan", sees{open: true, here: map[string]*bool{"plan": out}}},
		{"not here, and there is a page for it", "free", "It is not on this computer yet.", data.Agents.App + data.Agents.Path + "free", sees{open: true}},
		{"a key works without a sign-in", "coin", "", "", sees{open: true, keys: []string{key}, here: map[string]*bool{"coin": out}}},
		{"signed in", "plan", "", "", sees{here: map[string]*bool{"plan": in}}},
		{"no plan needs a key", "plan", "It is not on this computer yet.", "", sees{}},
	} {
		if got := one(c.computer, c.id); got.Missing != c.missing || got.MendURL != c.mend {
			t.Errorf("%s: %q at %q", c.why, got.Missing, got.MendURL)
		}
	}
	if got := one(sees{}, "coin").Cost; got != "You pay Meter for what it uses." {
		t.Errorf("it costs %q", got)
	}
	if got := one(sees{}, "home").Cost; strings.Contains(got, "{") {
		t.Errorf("a provider without a key shows a placeholder: %q", got)
	}
	got := ids(sees{keys: []string{key}, here: map[string]*bool{"plan": out, "home": nil, "coin": in}}.helpers(t, agents))
	if !slices.Equal(got, []string{"coin", "plan", "home", "free"}) {
		t.Errorf("what works does not come first: %v", got)
	}
}

// A model on this computer is offered only where it fits, and says what it
// downloads before a person says yes.
func TestAModelOnThisComputerIsOfferedWhereItFits(t *testing.T) {
	const gb = 1 << 30
	agents := invented(t)
	fits := LocalRoom{Known: true, Graphics: 12 * gb, Disk: 27 * gb, PartHere: true}
	but := func(change func(*LocalRoom)) *LocalRoom { room := fits; change(&room); return &room }
	here := map[string]*bool{"home": nil}
	page := data.Agents.App + data.Agents.Path + "home"
	for _, one := range []struct {
		why, missing, mend string
		computer           sees
	}{
		{"it fits", "", "", sees{here: here, room: &fits}},
		{"nobody can see", "It could not be seen whether it fits this computer.", "", sees{here: here, room: but(func(r *LocalRoom) { r.Known = false })}},
		{"no card", "It needs a graphics card with 12 GB of memory. This computer has none.", "", sees{here: here, room: but(func(r *LocalRoom) { r.Graphics = 0 })}},
		{"a small card", "It needs a graphics card with 12 GB of memory. This computer has 8 GB.", "", sees{here: here, room: but(func(r *LocalRoom) { r.Graphics = 8 * gb })}},
		{"a card that keeps some for itself", "It needs a graphics card with 12 GB of memory. This computer has a little less.", "", sees{here: here, room: but(func(r *LocalRoom) { r.Graphics = 12*gb - 6<<20 })}},
		{"a full disk", "It needs 27 GB of free disk to download. This computer has 26 GB.", "", sees{here: here, room: but(func(r *LocalRoom) { r.Disk = 26 * gb })}},
		{"a full disk, but it is here", "", "", sees{here: here, room: but(func(r *LocalRoom) { r.Disk, r.Downloaded = 0, true })}},
		{"no agent to run it", "It needs The home first.", page, sees{open: true, room: &fits}},
		{"nothing to run it on", "It needs Engine first.", "/apps/parts/engine", sees{here: here, room: but(func(r *LocalRoom) { r.PartHere = false })}},
	} {
		helpers := one.computer.helpers(t, agents)
		at := slices.IndexFunc(helpers, func(helper Helper) bool { return helper.ID == LocalID })
		if at < 0 {
			t.Fatalf("%s: it is not named", one.why)
		}
		got := helpers[at]
		if got.Missing != one.missing || got.MendURL != one.mend {
			t.Errorf("%s: %q at %q", one.why, got.Missing, got.MendURL)
		}
		cost := "Runs on this computer and costs nothing."
		if !one.computer.room.Downloaded {
			cost += " The first time it downloads 7 GB."
		}
		if got.Name != "A model on this computer" || got.Role != "usual.here" || got.SignedIn != nil || got.Cost != cost {
			t.Errorf("%s: it is offered as %+v", one.why, got)
		}
	}
	for downloaded, want := range map[bool]string{true: "Downloaded and ready", false: ""} {
		got := ""
		for _, finding := range findings(Seen{}, sees{here: here, room: but(func(r *LocalRoom) { r.Downloaded = downloaded })}.helpers(t, agents)) {
			if finding.GetId() == "helper-"+LocalID {
				got = finding.GetDetail()
			}
		}
		if got != want {
			t.Errorf("downloaded %t: the first look says %q", downloaded, got)
		}
	}
	if slices.Contains(ids(sees{here: here}.helpers(t, agents)), LocalID) {
		t.Error("it is offered although nobody looks whether it fits")
	}
	unavailable := sees{here: here, room: but(func(r *LocalRoom) { r.Downloaded = true; r.PartHere = false })}
	for _, finding := range findings(Seen{}, unavailable.helpers(t, agents)) {
		if finding.GetId() == "helper-"+LocalID && !strings.Contains(finding.GetDetail(), "needs Engine") {
			t.Errorf("a downloaded model with no engine is shown as ready: %v", finding)
		}
	}
}

// Another app of this Vrooli knows where the person came from. The maker's page
// is told nothing.
func TestOnlyAnAppOfThisVrooliGetsTheWayBack(t *testing.T) {
	agents := invented(t)
	page := data.Agents.App + data.Agents.Path + "plan"
	for _, one := range []struct {
		open       bool
		back, want string
	}{
		{true, "/app/notes/job", page + "?back=%2Fapp%2Fnotes%2Fjob&from=vrooli-onboarding"},
		{true, "", page},
		{false, "/app/notes/job", ""},
	} {
		helpers := WireHelpers(sees{open: one.open}.helpers(t, agents), one.back)
		at := slices.IndexFunc(helpers, func(helper *setupv1.Helper) bool { return helper.GetId() == "plan" })
		if got := helpers[at].GetMendUrl(); got != one.want {
			t.Errorf("open %t, back %q: %q", one.open, one.back, got)
		}
		for _, helper := range helpers {
			if strings.HasPrefix(helper.GetMendUrl(), "/") && strings.Contains(helper.GetMendUrl(), "?") {
				t.Errorf("our own page gets %q", helper.GetMendUrl())
			}
		}
	}
	for _, helper := range WireHelpers(sees{}.helpers(t, realAgents(t)), "/app/notes/job") {
		if strings.Contains(helper.GetMendUrl(), "vrooli-onboarding") {
			t.Errorf("the maker of %s learns %q", helper.GetName(), helper.GetMendUrl())
		}
	}
}

func TestAnAgentSaysWhetherAJobAddsToABill(t *testing.T) {
	got := map[string]bool{}
	for _, helper := range WireHelpers(sees{room: &LocalRoom{}}.helpers(t, invented(t)), "") {
		got[helper.GetId()] = helper.GetCostsExtra()
	}
	if want := map[string]bool{"plan": false, LocalID: false, "free": true, "coin": true, "home": true}; !maps.Equal(got, want) {
		t.Errorf("extra = %v, want %v", got, want)
	}
}
