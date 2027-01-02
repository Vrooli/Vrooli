package scenariocli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
)

func TestAppChangeRequestsSayWhatWasAgreedTo(t *testing.T) {
	for _, tc := range []struct {
		id   CommandID
		args []string
		want AppChangeRequest
	}{
		{CommandAdd, []string{"tide-notes"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionAdd, App: "tide-notes"}}},
		{CommandUpdate, []string{"tide-notes", "--yes"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionUpdate, App: "tide-notes"}, Yes: true}},
		{CommandGoBack, []string{"tide-notes", "--plan", "abc", "--json"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionGoBack, App: "tide-notes"}, Digest: "abc", JSON: true}},
		{CommandRemove, []string{"tide-notes", "--delete-data"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionRemove, App: "tide-notes", DeleteData: true}}},
		{CommandUpdate, []string{"tide-notes", "--set-mine-aside"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionUpdate, App: "tide-notes", SetMineAside: true}}},
		{CommandGoBack, []string{"tide-notes", "--copy", "1.0.0-abc", "--data", "data-1"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionGoBack, App: "tide-notes", Release: "1.0.0-abc", DataCopy: "data-1"}}},
		{CommandAdd, []string{"tide-notes", "--without-copy"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionAdd, App: "tide-notes", WithoutCopy: true}}},
		{CommandUpdate, []string{"tide-notes", "--try-again"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionUpdate, App: "tide-notes", TryAgain: true}}},
		{CommandRemove, []string{"tide-notes", "--delete-copy", "data-1"}, AppChangeRequest{Wish: appinstall.Wish{Action: appinstall.ActionRemove, App: "tide-notes", DeleteCopy: "data-1"}}},
	} {
		got, err := ParseAppChangeRequest(tc.id, false, tc.args)
		if err != nil || got != tc.want {
			t.Errorf("%s %v = %+v, %v", tc.id, tc.args, got, err)
		}
	}
	for id, args := range map[CommandID][]string{
		CommandAdd:    {},
		CommandUpdate: {"tide-notes", "--yes", "--plan", "abc"},
		CommandGoBack: {"tide-notes", "--plan", " "},
		CommandRemove: {"tide-notes", "extra"},
		// Only removing can delete data.
	} {
		if _, err := ParseAppChangeRequest(id, false, args); err == nil {
			t.Errorf("accepted %s %v", id, args)
		}
	}
	if _, err := ParseAppChangeRequest(CommandUpdate, false, []string{"tide-notes", "--delete-data"}); err == nil {
		t.Error("an update accepted --delete-data")
	}
	if _, err := ParseAppChangeRequest(CommandGoBack, false, []string{"tide-notes", "--set-mine-aside"}); err == nil {
		t.Error("going back accepted --set-mine-aside")
	}
	if _, err := ParsePackageRequest(false, []string{"tide-notes"}); err == nil {
		t.Error("packaging accepted no stage")
	}
}

func TestAppPlanShowsHowToAgreeToExactlyThisPlan(t *testing.T) {
	plan := appinstall.Plan{Wish: appinstall.Wish{Action: appinstall.ActionRemove, App: "tide-notes", DeleteData: true}, Digest: "abc", Sentences: []string{"Everything is deleted."}}
	var out bytes.Buffer
	if err := RenderAppPlan(&out, CommandRemove, plan); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); !strings.Contains(text, "- Everything is deleted.") || !strings.Contains(text, "vrooli scenario remove tide-notes --plan abc --delete-data") {
		t.Fatalf("plan reads:\n%s", text)
	}
}

func TestABlockedPlanSaysHowAPersonCanAllowIt(t *testing.T) {
	var out bytes.Buffer
	if err := RenderAppPlan(&out, CommandUpdate, appinstall.Plan{Blocked: "There is no room.", Allow: appinstall.AllowWithoutCopy}); err != nil {
		t.Fatal(err)
	}
	if text := out.String(); !strings.Contains(text, "There is no room.") || !strings.Contains(text, "add --without-copy") {
		t.Fatalf("plan reads:\n%s", text)
	}
}

func TestOffersCannotWriteToTheTerminal(t *testing.T) {
	library := appinstall.Library{Apps: []appinstall.App{{ID: "tide-notes", Tagline: "\x1b[2Jgone", Offered: &appinstall.Release{ID: "1.0.0-abc"}}}}
	var out bytes.Buffer
	if err := RenderOffers(&out, library); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "\x1b") || !strings.Contains(out.String(), "tide-notes") {
		t.Fatalf("offers read %q", out.String())
	}
}

func TestAppChangeRequestsCarrySourcePrivately(t *testing.T) {
	for _, tc := range []struct {
		id   CommandID
		args []string
		want appinstall.Wish
	}{
		{CommandAdd, []string{"tide-notes", "--source", "/private/pkg"}, appinstall.Wish{Action: appinstall.ActionAdd, App: "tide-notes", Source: "/private/pkg"}},
		{CommandUpdate, []string{"tide-notes", "--source", "https://example.test/entry"}, appinstall.Wish{Action: appinstall.ActionUpdate, App: "tide-notes", Source: "https://example.test/entry"}},
	} {
		got, err := ParseAppChangeRequest(tc.id, false, tc.args)
		if err != nil || got.Wish != tc.want {
			t.Errorf("%s %v = %+v, %v", tc.id, tc.args, got, err)
		}
	}
	for id, args := range map[CommandID][]string{
		CommandGoBack: {"tide-notes", "--source", "/private/pkg"},
		CommandRemove: {"tide-notes", "--source", "/private/pkg"},
		CommandAdd:    {"tide-notes", "--source", " "},
	} {
		if _, err := ParseAppChangeRequest(id, false, args); err == nil {
			t.Errorf("%s accepted %v", id, args)
		}
	}
	plan := appinstall.Plan{Wish: appinstall.Wish{Action: appinstall.ActionAdd, App: "tide-notes", Source: "/private/pkg"}, Digest: "abc", Sentences: []string{"Added."}}
	var out bytes.Buffer
	if err := RenderAppPlan(&out, CommandAdd, plan); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.Contains(text, "/private/pkg") || !strings.Contains(text, "--source") || !strings.Contains(text, "<same source>") {
		t.Fatalf("plan hint = %q", text)
	}
	encoded, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "/private/pkg") {
		t.Fatalf("plan JSON leaked source: %s", encoded)
	}
}
