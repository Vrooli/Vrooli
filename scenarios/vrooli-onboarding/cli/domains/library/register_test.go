package library

import (
	"io"
	"net/http"
	"path"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"vrooli-onboarding/cli/internal/testlibrary"
)

// api answers each method with the next of its answers, and keeps what was asked.
type api struct {
	answers map[string][]string
	asked   map[string][]string
}

func run(t *testing.T, command string, schema cliapp.ArgSchema, args []string, answers map[string][]string) (cliapptest.PrimitiveModes, *api) {
	t.Helper()
	server := &api{answers: answers, asked: map[string][]string{}}
	core := cliapptest.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := path.Base(r.URL.Path)
		body, _ := io.ReadAll(r.Body)
		server.asked[method] = append(server.asked[method], string(body))
		left := server.answers[method]
		if len(left) == 0 {
			t.Errorf("%s was not expected", method)
			return
		}
		if len(left) > 1 {
			server.answers[method] = left[1:]
		}
		_, _ = io.WriteString(w, testlibrary.Answer(body, left[0]))
	}))
	return cliapptest.RunPrimitiveHandlerModes(t, ManifestHandlers(core)[command], schema, args, core), server
}

func planSchema() cliapp.ArgSchema {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: withoutCopy, Repeated: true}, {Name: tryAgain, Repeated: true}}}
	for _, row := range wishFlags {
		schema.Flags = append(schema.Flags, cliapp.Flag{Name: row.flag, Repeated: row.form != "", Bool: row.form == ""})
	}
	return schema
}

// Every wish the API knows can be typed, and what is typed says the same again.
func TestEveryWishCanBeTyped(t *testing.T) {
	typed := []string{"--add a", "--bring-back a2=put_away", "--bring-back a3=none", "--clear a4", "--mode b=when_needed", "--restart c", "--update d", "--update-changed d2", "--go-back e", "--go-back-to e2=1-mine", "--go-back-with-data e3=k1", "--remove f", "--remove-with-data g", "--remove-using-data f2=k2", "--delete-kept f3=1-mine", "--delete-kept-data f4=k4", "--part h=off", "--part i=on", "--room j=study", "--keep-mine k=2.0.0", "--remove-part l", "--remove-part-with-data m", "--rule n=22:00", "--tidy"}
	modes, server := run(t, "LibraryService.PlanChange", planSchema(), strings.Fields(strings.Join(typed, " ")), map[string][]string{"PlanChange": {`{"changes":[]}`}})
	if modes.HumanErr != nil {
		t.Fatal(modes.HumanErr)
	}
	var request libraryv1.PlanChangeRequest
	if err := protojson.Unmarshal([]byte(server.asked["PlanChange"][0]), &request); err != nil {
		t.Fatal(err)
	}
	said, kinds := []string{}, map[string]bool{}
	for _, wish := range request.Wishes {
		said = append(said, flagsOf(wish))
		message := wish.ProtoReflect()
		kinds[string(message.WhichOneof(message.Descriptor().Oneofs().Get(0)).Name())] = true
	}
	if !slices.Equal(said, typed) || request.Target != "local" {
		t.Errorf("typed %q, became %q for %q", typed, said, request.Target)
	}
	if all := (&libraryv1.Wish{}).ProtoReflect().Descriptor().Oneofs().Get(0).Fields().Len(); len(kinds) != all {
		t.Errorf("%d of %d wishes can be typed", len(kinds), all)
	}
}

func TestAWishThatMakesNoSenseIsNotSent(t *testing.T) {
	for _, typed := range []string{"", "--add a=b", "--mode a", "--mode a=sometimes", "--part a=maybe"} {
		modes, server := run(t, "LibraryService.PlanChange", planSchema(), strings.Fields(typed), nil)
		if modes.HumanErr == nil || len(server.asked) != 0 {
			t.Errorf("%q was sent: %v", typed, server.asked)
		}
	}
}

func TestAPlanSaysHowToSayYesOrWhatIsInTheWay(t *testing.T) {
	good, _ := run(t, "LibraryService.PlanChange", planSchema(), []string{"--add", "a", "--target", "attic"}, map[string][]string{"PlanChange": {
		`{"planId":"p1","planDigest":"d1","expiresAt":"2026-12-24T20:00:00Z","changes":[{"sentence":"Writer is set up."}],"warnings":["Painter can do less."]}`,
	}})
	for _, want := range []string{"Writer is set up.", "Painter can do less.", "apply --plan-id p1 --plan-digest d1 --target attic"} {
		if !strings.Contains(good.Human, want) {
			t.Errorf("the plan does not say %q:\n%s", want, good.Human)
		}
	}
	if good.HumanErr != nil {
		t.Error(good.HumanErr)
	}
	refused, _ := run(t, "LibraryService.PlanChange", planSchema(), []string{"--add", "a"}, map[string][]string{"PlanChange": {`{"planId":"p1","blockers":["Base stays."]}`}})
	for mode, err := range map[string]error{"human": refused.HumanErr, "json": refused.JSONErr} {
		if exit, ok := err.(*ExitError); !ok || exit.ExitCode() != 2 || !strings.Contains(exit.Error(), "Base stays.") {
			t.Errorf("%s: %v", mode, err)
		}
	}
	if strings.Contains(refused.Human, "apply --plan-id") {
		t.Error("a blocked plan offers a yes")
	}
	if err := protojson.Unmarshal([]byte(refused.JSON), &libraryv1.PlanChangeResponse{}); err != nil {
		t.Errorf("--json cannot be read when the answer is no: %v", err)
	}
}

func TestTheSameYesHasTheSameKey(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "plan-id"}, {Name: "plan-digest"}}}
	_, server := run(t, "LibraryService.ApplyChange", schema, []string{"--plan-id", "p1", "--plan-digest", "d1"}, map[string][]string{"ApplyChange": {`{"changeId":"c1"}`}})
	if asked := server.asked["ApplyChange"]; len(asked) != 2 {
		t.Fatalf("asked = %v", asked)
	}
	var first, second libraryv1.ApplyChangeRequest
	for index, into := range []*libraryv1.ApplyChangeRequest{&first, &second} {
		if err := protojson.Unmarshal([]byte(server.asked["ApplyChange"][index]), into); err != nil {
			t.Fatal(err)
		}
	}
	if !proto.Equal(&first, &second) || first.IdempotencyKey == "" {
		t.Errorf("first %v, second %v", &first, &second)
	}
}

func TestFollowingAChangeEndsWithItsResult(t *testing.T) {
	followEvery = time.Millisecond
	t.Cleanup(func() { followEvery = time.Second })
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "change", Required: true}}, Flags: []cliapp.Flag{{Name: "target"}, {Name: "wait", Bool: true}}}
	modes, server := run(t, "LibraryService.GetChange", schema, []string{"c1", "--wait"}, map[string][]string{"GetChange": {
		`{"changeId":"c1","steps":[{"state":"STEP_STATE_WORKING"}]}`,
		`{"changeId":"c1","finished":true,"steps":[{"state":"STEP_STATE_DONE","change":{"sentence":"Speller is set up."}},{"state":"STEP_STATE_FAILED","error":"It did not answer."}],"undo":[{"setMode":{"appId":"speller","mode":"MODE_PUT_AWAY"}}]}`,
	}})
	if len(server.asked["GetChange"]) < 3 {
		t.Errorf("asked %d times", len(server.asked["GetChange"]))
	}
	for _, want := range []string{"1 of 2 done.", "Speller is set up.", "It did not answer.", "plan --mode speller=put_away"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("does not say %q:\n%s", want, modes.Human)
		}
	}
	if modes.HumanErr == nil || modes.JSONErr == nil {
		t.Error("a change with a failed step ends as if it went well")
	}
}

func TestTheListSaysWhatIsUnknown(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "kind"}, {Name: "query"}, {Name: "shelf", Repeated: true}}}
	modes, server := run(t, "LibraryService.ListApps", schema, []string{"--shelf", "put_away"}, map[string][]string{"ListApps": {
		`{"computer":{"name":"desk","target":"local"},"revision":"r","total":2,"nextPageToken":"n","apps":[{"id":"a","name":"A","shelf":"SHELF_PUT_AWAY","mode":"MODE_PUT_AWAY"}],"unreadable":[{"id":"bad","reason":"it is damaged"}],"keptApps":[{"id":"maps","name":"Old maps","copies":1,"bytes":"1048576"}]}`,
		`{"computer":{"name":"desk","target":"local"},"revision":"r","total":2,"apps":[{"id":"b","name":"B","shelf":"SHELF_YOURS","memoryBytes":"1048576"}]}`,
	}})
	for _, want := range []string{"2 apps on desk", "A (a): put away", "B (b): yours, 1 MB", "bad cannot be read: it is damaged.", "no list from vrooli.com yet", "Old maps was removed", "library show maps"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("does not say %q:\n%s", want, modes.Human)
		}
	}
	if !strings.Contains(server.asked["ListApps"][0], "SHELF_PUT_AWAY") || !strings.Contains(server.asked["ListApps"][1], `"n"`) {
		t.Errorf("asked = %v", server.asked["ListApps"])
	}
}

func TestChoosingAPlaceKeepsTheHouse(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "house"}, {Name: "place"}, {Name: "light"}, {Name: "try", Bool: true}}}
	_, server := run(t, "HouseService.SetWorld", schema, []string{"--place", "sea", "--try"}, map[string][]string{
		"GetHouse": {`{"world":{"house":"town","place":"hills","light":"LIGHT_DAY"}}`}, "SetWorld": {`{"trying":{"house":"town","place":"sea"}}`},
	})
	asked := strings.ReplaceAll(server.asked["SetWorld"][0], " ", "")
	for _, want := range []string{`"house":"town"`, `"place":"sea"`, `"light":"LIGHT_DAY"`, `"onlyTry":true`} {
		if !strings.Contains(asked, want) {
			t.Errorf("asked %s without %s", asked, want)
		}
	}
}

func TestEarlierChangesSayWhatWentWrongAndWhatCanGoBack(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "before"}}}
	modes, server := run(t, "LibraryService.ListChanges", schema, []string{"--before", "c9"}, map[string][]string{"ListChanges": {
		`{"changes":[{"changeId":"c8","sentence":"Writer is added.","finished":true,"canUndo":true},{"changeId":"c7","sentence":"Base is updated.","finished":true,"failedCount":2},{"changeId":"c6","sentence":"Speller sleeps."}],"nextPageToken":"c6"}`,
	}})
	if modes.HumanErr != nil {
		t.Fatal(modes.HumanErr)
	}
	for _, want := range []string{"(c8): Writer is added. Can be undone.", "Base is updated. Not done: 2.", "Speller sleeps. Still working.", "changes --before c6"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("the list does not say %q:\n%s", want, modes.Human)
		}
	}
	if !strings.Contains(server.asked["ListChanges"][0], `"c9"`) {
		t.Errorf("asked = %v", server.asked["ListChanges"])
	}
}

// Without the name it would remove the whole app.
func TestACopyIsNamed(t *testing.T) {
	for flag := range copyFlags {
		modes, server := run(t, "LibraryService.PlanChange", planSchema(), []string{"--" + flag, "a="}, map[string][]string{"PlanChange": {`{"changes":[]}`}})
		if modes.HumanErr == nil || len(server.asked["PlanChange"]) != 0 {
			t.Errorf("--%s without a name is asked: %v", flag, modes.HumanErr)
		}
	}
}

func TestOnlyANamedAppGoesOnWithoutACopy(t *testing.T) {
	blocked := `{"changes":[],"blockers":["No room."],"lifts":[{"appId":"a","kind":"LIFT_KIND_WITHOUT_COPY","sentence":"No copy is made first."}]}`
	modes, server := run(t, "LibraryService.PlanChange", planSchema(), strings.Fields("--update a --go-back b --add c --without-copy b --without-copy c"), map[string][]string{"PlanChange": {blocked}})
	if asked := server.asked["PlanChange"]; len(asked) == 0 || strings.Count(asked[0], "ithoutCopy")+strings.Count(asked[0], "ithout_copy") != 2 {
		t.Errorf("asked = %q", asked)
	}
	if !strings.Contains(modes.Human, "--without-copy a. No copy is made first.") {
		t.Errorf("how to allow it is missing:\n%s", modes.Human)
	}
	if modes, _ := run(t, "LibraryService.PlanChange", planSchema(), strings.Fields("--remove a --without-copy a"), map[string][]string{"PlanChange": {blocked}}); modes.HumanErr == nil || !strings.Contains(modes.HumanErr.Error(), "--without-copy a") {
		t.Errorf("error = %v", modes.HumanErr)
	}
}

func TestOnlyANamedAppIsTriedAgain(t *testing.T) {
	blocked := `{"changes":[],"blockers":["It failed."],"lifts":[{"appId":"a","kind":"LIFT_KIND_TRY_AGAIN","sentence":"It is tried once more."}]}`
	modes, server := run(t, "LibraryService.PlanChange", planSchema(), strings.Fields("--update a --add b --update c --try-again b --try-again c"), map[string][]string{"PlanChange": {blocked}})
	if asked := server.asked["PlanChange"]; len(asked) == 0 || strings.Count(asked[0], "ryAgain")+strings.Count(asked[0], "ry_again") != 2 {
		t.Errorf("asked = %q", asked)
	}
	if !strings.Contains(modes.Human, "--try-again a. It is tried once more.") {
		t.Errorf("how to allow it is missing:\n%s", modes.Human)
	}
	if modes, _ := run(t, "LibraryService.PlanChange", planSchema(), strings.Fields("--go-back a --try-again a"), map[string][]string{"PlanChange": {blocked}}); modes.HumanErr == nil || !strings.Contains(modes.HumanErr.Error(), "--try-again a goes with adding or updating") {
		t.Errorf("error = %v", modes.HumanErr)
	}
}

// Each reason has its own words, so that nobody deletes the wrong copy. What was here
// before an arrival never reads as if it had come from the other computer.
func TestEveryKeptCopySaysWhy(t *testing.T) {
	said := map[string]bool{"": true}
	for number, name := range libraryv1.KeptWhy_name {
		if why := keptWhy[libraryv1.KeptWhy(number)]; number != 0 && said[why] {
			t.Errorf("%s says %q", name, why)
		} else {
			said[why] = true
		}
	}
	answer := `{"detail":{"app":{"id":"a"},"keptData":[{"id":"k1","bytes":"5242880","why":"KEPT_WHY_BEFORE_ARRIVAL","folder":"/kept/k1"},{"id":"k2","bytes":"5242880"}]}}`
	modes, _ := run(t, "LibraryService.GetApp", cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}}, Positionals: []cliapp.Positional{{Name: "app", Required: true}}}, []string{"a"}, map[string][]string{"GetApp": {answer}})
	for _, want := range []string{"copy k1, 5 MB, what was here before another computer's copy took its place, /kept/k1\n", "copy k2, 5 MB\n"} {
		if !strings.Contains(modes.Human, want) {
			t.Errorf("%q is missing in\n%s", want, modes.Human)
		}
	}
}

func TestCannotFollowAChangeFromAnotherComputer(t *testing.T) {
	schema := cliapp.ArgSchema{Positionals: []cliapp.Positional{{Name: "change", Required: true}}, Flags: []cliapp.Flag{{Name: "target"}, {Name: "wait", Bool: true}}}
	for _, computer := range []string{`null`, `{}`, `{"target":"local"}`, `{"target":"attic","id":"garage"}`} {
		answer := `{"computer":` + computer + `,"changeId":"c1","finished":true,"steps":[{"change":{"sentence":"Do not disclose"}}]}`
		modes, server := run(t, "LibraryService.GetChange", schema, []string{"c1", "--target", "attic", "--wait"}, map[string][]string{"GetChange": {answer}})
		if modes.HumanErr == nil || modes.JSONErr == nil || strings.Contains(modes.Human+modes.JSON, "Do not disclose") || len(server.asked["GetChange"]) != 2 {
			t.Errorf("unexpected response or retry for %s", computer)
		}
	}
}

func TestRefreshOnceAndNoDeadEndOffer(t *testing.T) {
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "target"}, {Name: "kind"}, {Name: "query"}, {Name: "shelf", Repeated: true}, {Name: "refresh", Bool: true}}}
	modes, server := run(t, "LibraryService.ListApps", schema, []string{"--refresh"}, map[string][]string{"ListApps": {
		`{"revision":"r","total":2,"nextPageToken":"n","site":{"desktop":true,"included":true,"viewOnly":true},"apps":[{"id":"one","name":"One","eligibility":{"state":"AVAILABILITY_UNVERIFIED","included":true,"reason":"No verified build here."}}]}`,
		`{"revision":"r","total":2,"apps":[{"id":"two","name":"Two","eligibility":{"state":"AVAILABILITY_UNSUPPORTED","reason":"Unsupported processor."}}]}`,
	}})
	if modes.HumanErr != nil || !strings.Contains(modes.Human, "No verified build here.") || !strings.Contains(modes.Human, "Unsupported processor.") || strings.Contains(modes.Human, "vrooli.com") || strings.Contains(modes.Human, "--refresh") {
		t.Fatal(modes.Human, modes.HumanErr)
	}
	for _, body := range server.asked["ListApps"] {
		page := &libraryv1.ListAppsRequest{}
		if err := protojson.Unmarshal([]byte(body), page); err != nil || page.Refresh != (page.PageToken == "") {
			t.Fatal(body, err)
		}
	}
}

func TestPlanCountsCombinedPeakAndReserveOnce(t *testing.T) {
	plan := &libraryv1.PlanChangeResponse{Desktop: true}
	for i := 0; i < 2; i++ {
		plan.Changes = append(plan.Changes, &libraryv1.Change{Kind: libraryv1.ChangeKind_CHANGE_KIND_ADD_APP, DownloadBytes: proto.Uint64(0), Space: []*libraryv1.VolumeCost{{Id: "volume", Drive: "C:", FreeBytes: 217 << 20, ReserveBytes: 50 << 20, PeakBytes: 72 << 20, RetainedBytes: 31 << 20}}})
	}
	got := strings.Join(Costs(plan), " ")
	for _, word := range []string{"Extra download: none", "C:", "62 MiB added", "144 MiB peak", "Keep 50 MiB", "217 MiB is available"} {
		if !strings.Contains(got, word) {
			t.Error(got)
		}
	}
	plan.Changes[0].DownloadBytes = nil
	if !strings.Contains(strings.Join(Costs(plan), " "), "could not be confirmed") {
		t.Fatal("unknown package treated as included")
	}
}

func TestReadOnlyPlanRetainsConsequencesWithoutApprovalHint(t *testing.T) {
	modes, server := run(t, "LibraryService.PlanChange", planSchema(), []string{"--add", "writer"}, map[string][]string{"PlanChange": {
		`{"computer":{"target":"local","canChange":false},"planId":"id","planDigest":"digest","desktop":true,"changes":[{"sentence":"Writer is added.","kind":"CHANGE_KIND_ADD_APP","downloadBytes":"0","space":[{"id":"v","freeBytes":"268435456","retainedBytes":"31457280","recoveryBytes":"1048576","peakBytes":"75497472","reserveBytes":"52428800","drive":"C:"}]}]}`,
	}})
	if modes.HumanErr != nil || !strings.Contains(modes.Human, NeedApproval) || !strings.Contains(modes.Human, "31 MiB added") || strings.Contains(modes.Human, "apply --plan-id") || len(server.asked["ApplyChange"]) != 0 {
		t.Fatal(modes.Human, modes.HumanErr)
	}
}
