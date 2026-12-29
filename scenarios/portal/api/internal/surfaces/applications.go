package surfaces

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/vrooli/packages/proto/contracts/applibrary"
	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
	cliv1connect "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1/cliv1connect"
	portalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/portal/v1/surfaces"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
)

type Application struct {
	Scenario    string
	Label       string
	Description string
	State       portalv1.ApplicationState
	IconPath    string
	NeedsYou    string
	MemoryBytes *uint64
	FromSite    bool
	Eligibility *libraryv1.Eligibility
	Mode        libraryv1.Mode
}

// needsGet says whether the app has to be got before it can be opened.
func (a Application) needsGet() bool {
	return a.State == portalv1.ApplicationState_APPLICATION_STATE_PUT_AWAY || a.State == portalv1.ApplicationState_APPLICATION_STATE_NOT_HERE
}

// Running says whether there is something to open right now.
func (a Application) Running() bool {
	return a.State == portalv1.ApplicationState_APPLICATION_STATE_ON || a.State == portalv1.ApplicationState_APPLICATION_STATE_TROUBLE
}

type Applications struct {
	ListScenarios func(context.Context) (*cliv1.ScenarioListResponse, error)
	ResolvePort   func(context.Context, string, string) (int, error)
	Branding      *ApplicationBranding
	RunLifecycle  func(context.Context, string, string) error
	// Library is the list Vrooli Onboarding shows. Without an answer from it,
	// the control plane's inventory stands in.
	Library     LibraryConnect
	lifecycleMu sync.Mutex
}

func projectAPIBase() string {
	if base := strings.TrimSpace(os.Getenv("VROOLI_API_BASE_URL")); base != "" {
		return strings.TrimRight(base, "/")
	}
	port := strings.TrimSpace(os.Getenv("VROOLI_API_PORT"))
	if port == "" {
		port = "8092"
	}
	return "http://127.0.0.1:" + port
}

func DefaultApplications() *Applications {
	client := cliv1connect.NewScenarioControlPlaneServiceClient(&http.Client{}, projectAPIBase())
	lifecycle := func(ctx context.Context, name, action string) error {
		var response *connect.Response[cliv1.ScenarioLifecycleResponse]
		var err error
		switch action {
		case "start":
			response, err = client.StartScenario(ctx, connect.NewRequest(&cliv1.StartScenarioRequest{Name: name}))
		case "restart":
			response, err = client.RestartScenario(ctx, connect.NewRequest(&cliv1.RestartScenarioRequest{Name: name}))
		case "stop":
			response, err = client.StopScenario(ctx, connect.NewRequest(&cliv1.StopScenarioRequest{Name: name}))
		default:
			return fmt.Errorf("invalid application lifecycle action")
		}
		if err != nil {
			return err
		}
		if response == nil || response.Msg == nil || !response.Msg.GetSuccess() {
			return fmt.Errorf("application lifecycle did not report success")
		}
		return nil
	}
	return &Applications{
		ListScenarios: func(ctx context.Context) (*cliv1.ScenarioListResponse, error) {
			response, err := client.ListScenarios(ctx, connect.NewRequest(&cliv1.ListScenariosRequest{}))
			if err != nil {
				return nil, err
			}
			if response == nil {
				return nil, fmt.Errorf("empty scenario inventory response")
			}
			return response.Msg, nil
		},
		ResolvePort:  discovery.ResolveScenarioPort,
		Branding:     DefaultApplicationBranding(),
		RunLifecycle: lifecycle,
		Library:      discoverLibrary,
	}
}

// Act only accepts an exact, currently inventoried application. The control
// plane remains the lifecycle owner; an interrupted command has unknown outcome.
// When the library is absent the control plane can still start its own apps.
// A refused or uncertain operation is never repeated through another owner.
func (a *Applications) Act(ctx context.Context, name, action, authorization string) (Application, error) {
	if !scenarioName.MatchString(name) || name == "portal" || (action != "start" && action != "restart" && action != "stop") {
		return Application{}, fmt.Errorf("invalid application lifecycle request")
	}
	if a.RunLifecycle == nil {
		return Application{}, fmt.Errorf("application lifecycle unavailable")
	}
	if !a.lifecycleMu.TryLock() {
		return Application{}, fmt.Errorf("another application action is in progress")
	}
	defer a.lifecycleMu.Unlock()
	if _, err := a.inventoried(ctx, name); err != nil {
		return Application{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 180*time.Second)
	defer cancel()
	woken := false
	if action == "start" {
		var err error
		if woken, err = a.wake(ctx, name, authorization); err != nil {
			return Application{}, err
		}
	}
	if !woken {
		if err := a.RunLifecycle(ctx, name, action); err != nil {
			return Application{}, fmt.Errorf("application action incomplete; refresh its status before retrying")
		}
	}
	item, err := a.inventoried(ctx, name)
	if err != nil {
		return Application{}, fmt.Errorf("application action returned but status is unavailable; refresh before retrying")
	}
	return a.describe(ctx, item)
}

// wake asks the library to open the app. It reports false when the control plane
// has to be asked instead, and an error when the app must not be started.
func (a *Applications) wake(ctx context.Context, name, authorization string) (bool, error) {
	app, client, err := a.libraryApp(ctx, name)
	if absent(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := app.browserOpen(); err != nil {
		return false, err
	}
	wait, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	opened, err := client.OpenApp(wait, asPerson(&libraryv1.OpenAppRequest{Target: applibrary.Local, AppId: name}, authorization))
	if connect.CodeOf(err) == connect.CodeUnimplemented {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := applibrary.CheckComputer(applibrary.Local, opened.Msg.Computer); err != nil {
		return false, err
	}
	if opened.Msg.DesktopWindow {
		return false, errDesktopWindow
	}
	return true, nil
}

var errDesktopWindow = errors.New("open this app in the Vrooli desktop window on this computer")

func (a Application) browserOpen() error {
	if a.needsGet() {
		return ErrNeedsGet
	}
	if a.Eligibility != nil && a.Eligibility.State != libraryv1.Availability_AVAILABILITY_READY {
		if a.Eligibility.Reason != "" {
			return errors.New(a.Eligibility.Reason)
		}
		return errors.New("the app library could not confirm that this app can open")
	}
	// Private desktop apps can only open through their trusted shell.
	if a.Eligibility.GetRequiresDesktopWindow() {
		return errDesktopWindow
	}
	return nil
}

var scenarioName = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

// List answers with the library's apps, or with the control plane's inventory
// when the library does not answer.
func (a *Applications) List(ctx context.Context) ([]Application, error) {
	list, err := a.Snapshot(ctx)
	return list.Applications, err
}

func (a *Applications) Snapshot(ctx context.Context) (ApplicationList, error) {
	list, err := a.libraryList(ctx)
	if !absent(err) {
		return list, err
	}
	rows, err := a.inventory(ctx)
	return ApplicationList{Applications: rows}, err
}

// inventory is what the control plane knows: which apps are on disk and which
// of them run.
func (a *Applications) inventory(ctx context.Context) ([]Application, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if a.ListScenarios == nil {
		return nil, fmt.Errorf("application inventory unavailable")
	}
	inventory, err := a.ListScenarios(ctx)
	if err != nil || inventory == nil || !inventory.GetSuccess() || len(inventory.GetScenarios()) > 2048 {
		return nil, fmt.Errorf("application inventory unavailable")
	}
	result := make([]Application, 0, len(inventory.GetScenarios()))
	for _, item := range inventory.GetScenarios() {
		if item == nil || !scenarioName.MatchString(item.GetName()) {
			continue
		}
		app := Application{
			Scenario:    item.GetName(),
			Label:       item.GetName(),
			Description: item.GetDescription(),
			State:       inventoryState(item.GetStatus()),
		}
		if a.Branding != nil {
			if brand, err := a.Branding.Metadata(ctx, app.Scenario); err == nil {
				if brand.Label != "" {
					app.Label = brand.Label
				}
				app.IconPath = brand.IconPath
			}
		}
		result = append(result, app)
	}
	slices.SortFunc(result, func(a, b Application) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label)), strings.Compare(a.Scenario, b.Scenario))
	})
	return result, nil
}

func inventoryState(status string) portalv1.ApplicationState {
	switch status {
	case "running":
		return portalv1.ApplicationState_APPLICATION_STATE_ON
	case "available", "stopped":
		return portalv1.ApplicationState_APPLICATION_STATE_ASLEEP
	}
	return portalv1.ApplicationState_APPLICATION_STATE_UNSPECIFIED
}

func (a *Applications) inventoried(ctx context.Context, name string) (Application, error) {
	items, err := a.inventory(ctx)
	if err != nil {
		return Application{}, err
	}
	for _, item := range items {
		if item.Scenario == name {
			return item, nil
		}
	}
	return Application{}, fmt.Errorf("unknown application")
}

// describe gives an inventoried app the library's words, keeping whether the
// control plane says it runs.
func (a *Applications) describe(ctx context.Context, item Application) (Application, error) {
	app, _, err := a.libraryApp(ctx, item.Scenario)
	if absent(err) {
		return item, nil
	}
	if err != nil {
		return Application{}, err
	}
	if item.Running() != app.Running() && !app.needsGet() {
		app.State = item.State
	}
	return app, nil
}

type ApplicationRoute struct {
	Application     Application
	URL             string
	Variant         string
	ShadowAvailable bool
}

// ResolveRoute keeps the scenario slug separate from the instance used for
// port discovery. A sibling tunnel hostname cannot encode a shadow port.
func (a *Applications) ResolveRoute(ctx context.Context, name, host, variant string, gateway bool) (ApplicationRoute, error) {
	var route ApplicationRoute
	if variant != "" && variant != "auto" && variant != "live" && variant != "shadow" {
		return route, fmt.Errorf("unknown application variant")
	}
	app, path, err := a.ResolveGateway(ctx, name)
	if err != nil {
		return route, err
	}
	route.Application = app
	if gateway {
		if variant == "shadow" {
			return route, fmt.Errorf("gateway cannot address a shadow instance")
		}
		route.URL, route.Variant = path, "live"
		return route, nil
	}
	if a.ResolvePort == nil {
		return route, fmt.Errorf("application port discovery unavailable")
	}
	lookup := func(suffix string) (int, error) {
		port, err := a.ResolvePort(ctx, name+suffix, discovery.UIPortKey)
		if err != nil {
			return 0, err
		}
		if port < 1024 || port > 65535 {
			return 0, fmt.Errorf("invalid application UI port")
		}
		return port, nil
	}
	suffix := ""
	if variant == "shadow" || variant == "live" {
		suffix = "@" + variant
	}
	port, err := lookup(suffix)
	if err != nil {
		return route, err
	}
	route.URL = discovery.BrowserURLForHost(host, name, port)
	if variant == "" || variant == "auto" {
		live, liveErr := lookup("@live")
		if liveErr == nil && live == port {
			variant = "live"
		} else {
			shadow, shadowErr := lookup("@shadow")
			if shadowErr != nil || shadow != port {
				return route, fmt.Errorf("cannot verify selected application instance")
			}
			variant = "shadow"
		}
	}
	route.Variant = variant
	if strings.HasPrefix(route.URL, "https://") {
		if variant == "shadow" {
			return route, fmt.Errorf("tunnel cannot address a shadow instance")
		}
		return route, nil
	}
	if variant == "shadow" {
		route.ShadowAvailable = true
	} else {
		probe, cancel := context.WithTimeout(ctx, 350*time.Millisecond)
		defer cancel()
		shadow, err := a.ResolvePort(probe, name+"@shadow", discovery.UIPortKey)
		route.ShadowAvailable = err == nil && shadow >= 1024 && shadow <= 65535 && shadow != port
	}
	return route, ctx.Err()
}

// ResolveGateway keeps all browser traffic on the caller's existing Portal
// origin. It is opt-in; existing direct URL clients retain their contract.
func (a *Applications) ResolveGateway(ctx context.Context, name string) (Application, string, error) {
	if !scenarioName.MatchString(name) || name == "portal" {
		return Application{}, "", fmt.Errorf("application cannot be hosted through itself")
	}
	item, err := a.inventoried(ctx, name)
	if err != nil {
		return Application{}, "", err
	}
	if !item.Running() {
		return item, "", fmt.Errorf("application is not running")
	}
	app, err := a.describe(ctx, item)
	if err != nil {
		return Application{}, "", err
	}
	if err := app.browserOpen(); err != nil {
		return Application{}, "", err
	}
	return app, "/apps/" + name + "/proxy/", nil
}

// ProxyTarget exposes numeric owner-discovered ports only for a known running
// application. The shared api-base gateway remains the proxy implementation.
func (a *Applications) ProxyTarget(ctx context.Context, name string) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, _, err := a.ResolveGateway(ctx, name); err != nil {
		return nil, err
	}
	if a.ResolvePort == nil {
		return nil, fmt.Errorf("application port discovery unavailable")
	}
	ui, err := a.ResolvePort(ctx, name+"@live", discovery.UIPortKey)
	if err != nil || ui < 1024 || ui > 65535 {
		return nil, fmt.Errorf("application UI unavailable")
	}
	ports := map[string]int{"UI_PORT": ui}
	if api, err := a.ResolvePort(ctx, name+"@live", "API_PORT"); err == nil && api >= 1024 && api <= 65535 {
		ports["API_PORT"] = api
	}
	return map[string]any{"id": name, "scenario_name": name, "port_mappings": ports}, nil
}
