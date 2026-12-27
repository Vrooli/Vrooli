package installation

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/operatorstate"
)

// savedClosure is all that the saved choice brings with it.
func savedClosure(t *testing.T) (Closure, error) {
	t.Helper()
	root, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	models, err := Apps()
	if err != nil {
		t.Fatal(err)
	}
	return ClosureOfChosen(root, models)
}

func said(members []Member) string {
	words := make([]string, 0, len(members))
	for _, member := range members {
		word := member.Name
		if member.Direct {
			word += " chosen"
		}
		if member.Required {
			word += " needed"
		}
		words = append(words, strings.TrimSpace(word+" "+strings.Join(member.NeededBy, "+")))
	}
	return strings.Join(words, ", ")
}

// A small app that could also use a shop is no shop. What it can do without is
// not set up with it, and neither are the needs of that.
func TestOnlyWhatIsNeededComesAlong(t *testing.T) {
	root := t.TempDir()
	testutil.AppFile(t, root, "writer", `"scenarios":{"speller":{"required":true},"shop":{"startup_policy":"try_start"},"clock":{"required":true,"startup_policy":"ignore"}},"resources":{"postgres":{"required":true},"whisper":{}}`)
	testutil.AppFile(t, root, "speller", `"resources":{"postgres":{"required":true}}`)
	testutil.AppFile(t, root, "shop", `"resources":{"minio":{"required":true}}`)
	testutil.AppFile(t, root, "clock", ``)
	for name, needs := range map[string]string{"postgres": `"disks"`, "disks": "", "whisper": "", "minio": "", "redis": ""} {
		testutil.Write(t, filepath.Join(root, "resources", name, "resource.json"), `{"name":"`+name+`","dependencies":[`+needs+`]}`)
	}
	yes, no := true, false
	state := Settings{Resources: map[string]operatorstate.EnabledChoice{"redis": {Enabled: &yes}, "whisper": {Enabled: &no}, "gone": {Enabled: &yes}}}
	got, err := ClosureOf(root, []App{{Name: "writer", Mode: operatorstate.ModeAlwaysOn}, {Name: "shop"}}, state)
	if err != nil {
		t.Fatal(err)
	}
	if apps := said(got.Scenarios); apps != "speller needed writer, writer chosen" {
		t.Errorf("apps = %q", apps)
	}
	if parts := said(got.Resources); parts != "disks needed, postgres needed speller+writer, redis chosen" {
		t.Errorf("parts = %q", parts)
	}
}

// The library adds such apps too, so setup must not refuse them.
func TestAppsThatNeedEachOtherAreSetUp(t *testing.T) {
	root := t.TempDir()
	testutil.AppFile(t, root, "left", `"scenarios":{"right":{"required":true}}`)
	testutil.AppFile(t, root, "right", `"scenarios":{"left":{"required":true}}`)
	got, err := ClosureOfChosen(root, []App{{Name: "left", Mode: operatorstate.ModeAlwaysOn}})
	if err != nil || said(got.Scenarios) != "left chosen needed right, right needed left" {
		t.Errorf("apps = %q, %v", said(got.Scenarios), err)
	}
}

func TestAnAppThatIsNeededAndNotHereIsNamed(t *testing.T) {
	root := t.TempDir()
	testutil.AppFile(t, root, "writer", `"scenarios":{"speller":{"required":true}}`)
	if _, err := ClosureOfChosen(root, []App{{Name: "writer", Mode: operatorstate.ModeAlwaysOn}}); err == nil || !strings.Contains(err.Error(), `"speller"`) {
		t.Errorf("error = %v", err)
	}
}
