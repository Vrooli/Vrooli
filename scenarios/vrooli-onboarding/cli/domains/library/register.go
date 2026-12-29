// Package library is the terminal's side of the library: the same list, the same
// plans and the same yes as the screens. It turns words into wishes and answers
// into text; every decision is made by the API.
package library

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	housev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/house"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

const (
	overviewProcedure = "/vrooli.vrooli_onboarding.v1.library.LibraryService/GetOverview"
	listProcedure     = "/vrooli.vrooli_onboarding.v1.library.LibraryService/ListApps"
	showProcedure     = "/vrooli.vrooli_onboarding.v1.library.LibraryService/GetApp"
	partsProcedure    = "/vrooli.vrooli_onboarding.v1.library.LibraryService/ListParts"
	openProcedure     = "/vrooli.vrooli_onboarding.v1.library.LibraryService/OpenApp"
	planProcedure     = "/vrooli.vrooli_onboarding.v1.library.LibraryService/PlanChange"
	applyProcedure    = "/vrooli.vrooli_onboarding.v1.library.LibraryService/ApplyChange"
	changeProcedure   = "/vrooli.vrooli_onboarding.v1.library.LibraryService/GetChange"
	changesProcedure  = "/vrooli.vrooli_onboarding.v1.library.LibraryService/ListChanges"
	worldProcedure    = "/vrooli.vrooli_onboarding.v1.house.HouseService/GetHouse"
	setWorldProcedure = "/vrooli.vrooli_onboarding.v1.house.HouseService/SetWorld"

	name = "vrooli-onboarding library"
)

// followEvery is how often a change is asked how far it is.
var followEvery = time.Second

// patience is how long a change is followed while nobody answers. A restart can
// include a build.
var patience = 5 * time.Minute

// ManifestHandlers binds the library commands of cli/manifest.json.
func ManifestHandlers(*cliapp.ScenarioApp) map[string]cliapp.PrimitiveHandler {
	return map[string]cliapp.PrimitiveHandler{
		"LibraryService.GetOverview": cliapp.ProtoOperational(overview, overviewReport),
		"LibraryService.ListApps":    cliapp.ProtoList(list, listReport),
		"LibraryService.GetApp":      cliapp.ProtoList(show, showReport),
		"LibraryService.ListParts":   cliapp.ProtoList(parts, partsReport),
		"LibraryService.OpenApp":     cliapp.ProtoMutation(open, openReport),
		"LibraryService.PlanChange":  cliapp.ProtoListOutcome(plan, PlanReport, PlanOutcome),
		"LibraryService.ApplyChange": cliapp.ProtoMutation(apply, applyReport),
		"LibraryService.GetChange":   cliapp.ProtoListOutcome(change, changeReport, ChangeOutcome),
		"LibraryService.ListChanges": cliapp.ProtoList(changes, changesReport),
		"HouseService.GetHouse":      cliapp.ProtoList(world, worldReport),
		"HouseService.SetWorld":      cliapp.ProtoMutation(setWorld, setWorldReport),
	}
}

// Ask sends one question to the API and reads its answer.
func Ask[Resp proto.Message](ctx cliapp.OperationContext, procedure string, request proto.Message, response Resp) (Resp, error) {
	var none Resp
	body, err := protojson.Marshal(request)
	if err != nil {
		return none, err
	}
	answer, err := ctx.Core().RequestRoot("POST", procedure, nil, body)
	if err != nil {
		return none, err
	}
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(answer, response); err != nil {
		return none, fmt.Errorf("read the answer: %w", err)
	}
	// The same route serves local and Bridge calls. Never show an answer,
	// offer an approval or follow a change on the wrong computer.
	if named, ok := request.(interface{ GetTarget() string }); ok {
		if result, ok := any(response).(interface{ GetComputer() *libraryv1.Computer }); ok {
			if err := applibrary.CheckComputer(named.GetTarget(), result.GetComputer()); err != nil {
				return none, err
			}
		}
	}
	return response, nil
}

// Target is the computer that is meant.
func Target(ctx cliapp.OperationContext) string {
	if named := strings.TrimSpace(ctx.Flag("target")); named != "" {
		return named
	}
	return "local"
}

func overview(ctx cliapp.OperationContext) (*libraryv1.GetOverviewResponse, error) {
	return Ask(ctx, overviewProcedure, &libraryv1.GetOverviewRequest{Target: Target(ctx)}, &libraryv1.GetOverviewResponse{})
}

func overviewReport(_ cliapp.OperationContext, answer *libraryv1.GetOverviewResponse) cliapp.OperationalReport {
	report := cliapp.OperationalReport{Status: []string{
		fmt.Sprintf("%s: %d apps on, %d asleep", answer.GetComputer().GetName(), answer.GetOnCount(), answer.GetAsleepCount()),
	}}
	if memory := answer.GetMemory(); memory != nil {
		report.Status = append(report.Status, fmt.Sprintf("Memory: %s free of %s. Apps use %s, shared parts %s.",
			Size(memory.GetFreeBytes()), Size(memory.GetTotalBytes()), Size(memory.GetAppsBytes()), Size(memory.GetPartsBytes())))
	}
	if len(answer.GetAttention()) == 0 {
		report.Status = append(report.Status, "Nothing needs you.")
		report.NextSteps = []string{name + " list"}
		return report
	}
	needs := cliapp.TriageGroup{Heading: "Needs you"}
	for _, item := range answer.GetAttention() {
		needs.Items = append(needs.Items, strings.TrimSpace(item.GetTitle()+". "+item.GetDetail()))
		for _, action := range item.GetActions() {
			if flags := flagsOf(action.GetWish()); action.GetRecommended() && flags != "" {
				report.NextSteps = append(report.NextSteps, name+" plan "+flags)
			}
		}
	}
	report.Triage = []cliapp.TriageGroup{needs}
	return report
}

func list(ctx cliapp.OperationContext) (*libraryv1.ListAppsResponse, error) {
	request := &libraryv1.ListAppsRequest{Target: Target(ctx), Kind: ctx.Flag("kind"), Query: ctx.Flag("query"), Refresh: Refresh(ctx)}
	for _, word := range ctx.FlagValues("shelf") {
		shelf, err := enum(libraryv1.Shelf_value, "SHELF_", word)
		if err != nil {
			return nil, fmt.Errorf("--shelf: %w", err)
		}
		request.Shelves = append(request.Shelves, libraryv1.Shelf(shelf))
	}
	return AllApps(ctx, request)
}

// Refresh records a deliberate list check. Shared readers also serve commands
// that have no such flag.
func Refresh(ctx cliapp.OperationContext) bool {
	return ctx.FlagDeclared("refresh") && ctx.BoolFlag("refresh")
}

// AllApps is used for both browsing and selecting eligible updates.
func AllApps(ctx cliapp.OperationContext, request *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error) {
	return applibrary.Collect(request, func(page *libraryv1.ListAppsRequest) (*libraryv1.ListAppsResponse, error) {
		return Ask(ctx, listProcedure, page, &libraryv1.ListAppsResponse{})
	})
}

func listReport(ctx cliapp.OperationContext, answer *libraryv1.ListAppsResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d apps on %s", answer.GetTotal(), answer.GetComputer().GetName())}, ResultsHeading: "Apps",
		RetrievalHints: []string{name + " show <app>" + TargetFlag(ctx)}, ListShaped: true, ResultCount: len(answer.GetApps()),
	}
	for _, app := range answer.GetApps() {
		report.Results = append(report.Results, appLine(app))
	}
	for _, lost := range answer.GetUnreadable() {
		report.Summary = append(report.Summary, fmt.Sprintf("%s cannot be read: %s.", lost.GetId(), lost.GetReason()))
	}
	for _, gone := range answer.GetKeptApps() {
		report.Summary = append(report.Summary, fmt.Sprintf("%s was removed, and what you made with it is still here: %s. See it with: %s show %s", gone.GetName(), Size(gone.GetBytes()), name, gone.GetId()))
	}
	switch site := answer.GetSite(); {
	case site.GetRefusedReason() != "":
		report.Summary = append(report.Summary, site.GetRefusedReason())
	case site.GetViewOnly():
		report.Summary = append(report.Summary, "The included apps have no verified build for this computer. You can browse them here.")
	case site.GetIncluded():
		report.Summary = append(report.Summary, "This list is included with Vrooli.")
	case site.GetDesktop() && !site.GetCanRefresh():
		report.Summary = append(report.Summary, "This installation cannot check for a new app list. You can still open installed apps.")
	case site.GetListedAt() == nil:
		report.Summary = append(report.Summary, "There is no list from vrooli.com yet.")
	case !site.GetReachable():
		report.Summary = append(report.Summary, "vrooli.com does not answer. This list is from "+site.GetListedAt().AsTime().Local().Format("2 January 15:04")+".")
	}
	if answer.GetSite().GetCanRefresh() {
		report.RetrievalHints = append(report.RetrievalHints, name+" list --refresh"+TargetFlag(ctx))
	}
	return report
}

// EligibilityLine repeats the library's reason and keeps the app bytes
// separate from any support claim.
func EligibilityLine(check *libraryv1.Eligibility) string {
	if check == nil {
		return ""
	}
	status := word(check.State.String(), "AVAILABILITY_")
	if check.Included {
		status += ", included"
	}
	if check.Reason != "" {
		status += ". " + check.Reason
	}
	return status
}

func appLine(app *libraryv1.App) string {
	facts := []string{word(app.GetShelf().String(), "SHELF_")}
	if app.GetMode() != libraryv1.Mode_MODE_UNSPECIFIED && app.GetMode() != libraryv1.Mode_MODE_PUT_AWAY {
		facts = append(facts, word(app.GetMode().String(), "MODE_"))
	}
	if app.GetState() != libraryv1.AppState_APP_STATE_UNSPECIFIED {
		facts = append(facts, word(app.GetState().String(), "APP_STATE_"))
	}
	if app.MemoryBytes != nil {
		facts = append(facts, Size(app.GetMemoryBytes()))
	}
	if app.GetUpdate() > libraryv1.UpdateState_UPDATE_STATE_CURRENT {
		facts = append(facts, "update "+word(app.GetUpdate().String(), "UPDATE_STATE_"))
	}
	if check := EligibilityLine(app.GetEligibility()); check != "" {
		facts = append(facts, check)
	}
	return fmt.Sprintf("%s (%s): %s", app.GetName(), app.GetId(), strings.Join(facts, ", "))
}

func show(ctx cliapp.OperationContext) (*libraryv1.GetAppResponse, error) {
	return Ask(ctx, showProcedure, &libraryv1.GetAppRequest{Target: Target(ctx), AppId: ctx.Positional("app")}, &libraryv1.GetAppResponse{})
}

func showReport(ctx cliapp.OperationContext, answer *libraryv1.GetAppResponse) cliapp.ListReport {
	detail := answer.GetDetail()
	app := detail.GetApp()
	report := cliapp.ListReport{Summary: []string{appLine(app), app.GetLine()}, ResultsHeading: "About"}
	add := func(label, value string) {
		if value != "" {
			report.Results = append(report.Results, label+": "+value)
		}
	}
	add("Trouble", app.GetTrouble())
	if detail.RetainedBytes != nil {
		add("Saved app data on this computer", measured(detail.GetRetainedBytes()))
	}
	if app.DownloadBytes != nil {
		add("Extra download", measured(app.GetDownloadBytes()))
	}
	add("Stays on", app.GetLock().GetReason())
	add("From", strings.TrimSpace(detail.GetPublisher()+" "+detail.GetVersion()))
	for _, kept := range detail.GetKeptData() {
		add("What you made until "+day(kept.GetKeptAt()), strings.Join(slices.DeleteFunc([]string{"copy " + kept.GetId(), Size(kept.GetBytes()), keptWhy[kept.GetWhy()], kept.GetFolder()}, func(word string) bool { return word == "" }), ", "))
	}
	add("Uses", links(append(slices.Clone(detail.GetUsesParts()), detail.GetUsesApps()...)))
	add("Needed by", links(detail.GetNeededBy()))
	add("Keys", strings.Join(detail.GetKeys(), ", "))
	add("Runs on", strings.Join(detail.GetPlatforms(), ", "))
	for _, warning := range detail.GetWarnings() {
		add("Know", warning)
	}
	if detail.GetSuggestedMode() != libraryv1.Mode_MODE_UNSPECIFIED {
		add("Suggested", word(detail.GetSuggestedMode().String(), "MODE_")+". "+detail.GetSuggestionReason())
	}
	check := app.GetEligibility()
	target := TargetFlag(ctx)
	switch {
	case check != nil && check.State != libraryv1.Availability_AVAILABILITY_READY && check.State != libraryv1.Availability_AVAILABILITY_NEEDS_APPROVAL:
		report.RetrievalHints = []string{name + " list" + target}
	case app.GetShelf() == libraryv1.Shelf_SHELF_AVAILABLE || app.GetShelf() == libraryv1.Shelf_SHELF_PUT_AWAY:
		report.RetrievalHints = []string{name + " plan --add " + Quote(app.GetId()) + target}
	case check.GetRequiresDesktopWindow():
		add("Open", "Use the Vrooli desktop window on this computer.")
	default:
		report.RetrievalHints = []string{name + " open " + Quote(app.GetId()) + target, name + " plan --mode " + Quote(app.GetId()) + "=when_needed" + target}
	}
	return report
}

var keptWhy = map[libraryv1.KeptWhy]string{
	libraryv1.KeptWhy_KEPT_WHY_TRIED:          "made with a version that then failed",
	libraryv1.KeptWhy_KEPT_WHY_CUT_OFF:        "kept when a change was cut off",
	libraryv1.KeptWhy_KEPT_WHY_MADE_MEANWHILE: "made after a change was cut off",
	libraryv1.KeptWhy_KEPT_WHY_REPLACED:       "kept when an older copy took its place",
	libraryv1.KeptWhy_KEPT_WHY_BEFORE_ARRIVAL: "what was here before another computer's copy took its place",
}

func links(from []*libraryv1.Link) string {
	names := make([]string, 0, len(from))
	for _, link := range from {
		text := link.GetName()
		if !link.GetRequired() {
			text += " (works better with it)"
		}
		names = append(names, text)
	}
	return strings.Join(names, ", ")
}

func parts(ctx cliapp.OperationContext) (*libraryv1.ListPartsResponse, error) {
	return Ask(ctx, partsProcedure, &libraryv1.ListPartsRequest{Target: Target(ctx)}, &libraryv1.ListPartsResponse{})
}

func partsReport(_ cliapp.OperationContext, answer *libraryv1.ListPartsResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary:        []string{fmt.Sprintf("%d shared parts on %s, and %d tools that only run when called", len(answer.GetParts()), answer.GetComputer().GetName(), answer.GetToolboxCount())},
		ResultsHeading: "Shared parts", ListShaped: true, ResultCount: len(answer.GetParts()),
		RetrievalHints: []string{name + " plan --part <part>=off", name + " parts --json"},
	}
	for _, part := range answer.GetParts() {
		facts := []string{word(part.GetState().String(), "PART_STATE_")}
		if part.GetState() == libraryv1.PartState_PART_STATE_UNSPECIFIED {
			facts[0] = "not known"
		}
		if part.MemoryBytes != nil {
			facts = append(facts, Size(part.GetMemoryBytes()))
		}
		if users := len(part.GetNeededBy()); users > 0 {
			facts = append(facts, fmt.Sprintf("used by %d", users))
		}
		if part.GetTrouble() != "" {
			facts = append(facts, part.GetTrouble())
		}
		report.Results = append(report.Results, fmt.Sprintf("%s (%s): %s", part.GetName(), part.GetId(), strings.Join(facts, ", ")))
	}
	return report
}

func open(ctx cliapp.OperationContext) (*libraryv1.OpenAppResponse, error) {
	return Ask(ctx, openProcedure, &libraryv1.OpenAppRequest{Target: Target(ctx), AppId: ctx.Positional("app")}, &libraryv1.OpenAppResponse{})
}

func openReport(ctx cliapp.OperationContext, answer *libraryv1.OpenAppResponse) cliapp.MutationReport {
	where := answer.GetUrl()
	if answer.GetDesktopWindow() {
		where = "Open the app in the Vrooli desktop window on this computer."
	}
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("%s is %s", ctx.Positional("app"), word(answer.GetState().String(), "APP_STATE_")), where}}
}

func world(ctx cliapp.OperationContext) (*housev1.GetHouseResponse, error) {
	return Ask(ctx, worldProcedure, &housev1.GetHouseRequest{Target: Target(ctx)}, &housev1.GetHouseResponse{})
}

func worldReport(_ cliapp.OperationContext, answer *housev1.GetHouseResponse) cliapp.ListReport {
	report := cliapp.ListReport{
		Summary:        []string{worldLine(answer.GetWorld())},
		RetrievalHints: []string{name + " set-world --house <house> --place <place> --light night|dusk|day"},
	}
	if answer.GetTrying() != nil {
		report.Summary = append(report.Summary, "For tonight only: "+worldLine(answer.GetTrying()))
	}
	return report
}

func worldLine(world *housev1.World) string {
	return fmt.Sprintf("%s, %s, %s", world.GetHouse(), world.GetPlace(), word(world.GetLight().String(), "LIGHT_"))
}

// setWorld changes what was named and keeps the rest.
func setWorld(ctx cliapp.OperationContext) (*housev1.SetWorldResponse, error) {
	now, err := world(ctx)
	if err != nil {
		return nil, err
	}
	next := now.GetWorld()
	if next == nil {
		next = &housev1.World{}
	}
	if house := ctx.Flag("house"); house != "" {
		next.House = house
	}
	if place := ctx.Flag("place"); place != "" {
		next.Place = place
	}
	if light := ctx.Flag("light"); light != "" {
		value, err := enum(housev1.Light_value, "LIGHT_", light)
		if err != nil {
			return nil, fmt.Errorf("--light: %w", err)
		}
		next.Light = housev1.Light(value)
	}
	return Ask(ctx, setWorldProcedure, &housev1.SetWorldRequest{Target: Target(ctx), World: next, OnlyTry: ctx.BoolFlag("try")}, &housev1.SetWorldResponse{})
}

func setWorldReport(_ cliapp.OperationContext, answer *housev1.SetWorldResponse) cliapp.MutationReport {
	if answer.GetTrying() != nil {
		return cliapp.MutationReport{Result: []string{"For tonight only: " + worldLine(answer.GetTrying())}}
	}
	return cliapp.MutationReport{Result: []string{worldLine(answer.GetWorld())}}
}

// word turns SHELF_PUT_AWAY into "put away".
func word(value, prefix string) string {
	return strings.ToLower(strings.ReplaceAll(strings.TrimPrefix(value, prefix), "_", " "))
}

// enum reads "put_away", "put-away" or "put away".
func enum(values map[string]int32, prefix, text string) (int32, error) {
	key := prefix + strings.ToUpper(strings.NewReplacer("-", "_", " ", "_").Replace(strings.TrimSpace(text)))
	if value := values[key]; value != 0 {
		return value, nil
	}
	known := make([]string, 0, len(values))
	for full, value := range values {
		if value != 0 {
			known = append(known, strings.ToLower(strings.TrimPrefix(full, prefix)))
		}
	}
	slices.Sort(known)
	return 0, fmt.Errorf("%q is not one of %s", text, strings.Join(known, ", "))
}

func Size(bytes uint64) string {
	if bytes >= 1<<30 {
		return fmt.Sprintf("%.1f GB", float64(bytes)/(1<<30))
	}
	return fmt.Sprintf("%d MB", bytes>>20)
}
