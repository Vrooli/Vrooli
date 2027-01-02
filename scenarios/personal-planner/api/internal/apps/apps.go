// Package apps is the one registry of apps that put things on the owner's
// calendar: apps that ask for time (time requests), apps Planner reads
// (Portfolio) and apps that report machine activity. It is data, embedded
// from apps.json; adding an app is one entry there.
package apps

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

//go:embed apps.json
var registryJSON []byte

// Placement policies: place automatically, or ask the owner first.
const (
	PlaceAuto = "auto"
	PlaceAsk  = "ask"
)

// Kind is one kind of request an app sends, with its default length.
type Kind struct {
	ID             string `json:"id"`
	Label          string `json:"label"`
	DefaultMinutes int    `json:"defaultMinutes"`
}

// Activity describes an app's machine activity, which is FYI only.
type Activity struct {
	ColorToken string `json:"colorToken"`
	// ObjectTypes maps each activity object type to its label.
	ObjectTypes map[string]string `json:"objectTypes"`
}

// App is one registered app.
type App struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	// Scenario is the Vrooli app whose interface opens the app's links;
	// empty when Planner has no address for it.
	Scenario   string `json:"scenario,omitempty"`
	ColorToken string `json:"colorToken,omitempty"`
	// Pulled apps never call Planner; Planner reads them (Portfolio).
	Pulled bool `json:"pulled,omitempty"`
	// Placement is the default for the app's requests: auto or ask.
	Placement string `json:"placement,omitempty"`
	// NeedsMe is the default for whether a request takes the owner's attention.
	NeedsMe  bool      `json:"needsMe,omitempty"`
	Kinds    []Kind    `json:"kinds,omitempty"`
	Activity *Activity `json:"activity,omitempty"`
}

// RequestsTime reports whether the app puts work on the owner's calendar.
func (a App) RequestsTime() bool { return len(a.Kinds) > 0 }

// AcceptsRequests reports whether the app may call TimeRequestService.
func (a App) AcceptsRequests() bool { return a.RequestsTime() && !a.Pulled }

// Kind is the registered kind id, or the app's first kind for "".
func (a App) Kind(id string) (Kind, bool) {
	if id == "" && len(a.Kinds) > 0 {
		return a.Kinds[0], true
	}
	index := slices.IndexFunc(a.Kinds, func(k Kind) bool { return k.ID == id })
	if index < 0 {
		return Kind{}, false
	}
	return a.Kinds[index], true
}

// ActivityLabel names an activity object type, or returns it unchanged.
func (a App) ActivityLabel(objectType string) string {
	if a.Activity != nil && a.Activity.ObjectTypes[objectType] != "" {
		return a.Activity.ObjectTypes[objectType]
	}
	return objectType
}

// ReportsActivity reports whether objectType is one of the app's activity types.
func (a App) ReportsActivity(objectType string) bool {
	if a.Activity == nil {
		return false
	}
	_, ok := a.Activity.ObjectTypes[objectType]
	return ok
}

var registry = mustLoad(registryJSON)

var appID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)

func mustLoad(data []byte) []App {
	list, err := load(data)
	if err != nil {
		panic(err)
	}
	return list
}

func load(data []byte) ([]App, error) {
	var doc struct {
		Apps []App `json:"apps"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("apps.json: %w", err)
	}
	seen := map[string]bool{}
	for _, app := range doc.Apps {
		switch {
		case !appID.MatchString(app.ID) || seen[app.ID]:
			return nil, fmt.Errorf("apps.json: app id %q is invalid or repeated", app.ID)
		case app.DisplayName == "":
			return nil, fmt.Errorf("apps.json: %s has no display name", app.ID)
		case app.RequestsTime() && app.Placement != PlaceAuto && app.Placement != PlaceAsk:
			return nil, fmt.Errorf("apps.json: %s placement must be auto or ask", app.ID)
		case !app.RequestsTime() && app.Activity == nil:
			return nil, fmt.Errorf("apps.json: %s neither requests time nor reports activity", app.ID)
		}
		kinds := map[string]bool{}
		for _, kind := range app.Kinds {
			if kind.ID == "" || kind.Label == "" || kinds[kind.ID] || kind.DefaultMinutes < 5 || kind.DefaultMinutes > 480 {
				return nil, fmt.Errorf("apps.json: %s kind %q is invalid", app.ID, kind.ID)
			}
			kinds[kind.ID] = true
		}
		seen[app.ID] = true
	}
	return doc.Apps, nil
}

// All returns every registered app in display order.
func All() []App { return slices.Clone(registry) }

// Get returns one registered app.
func Get(id string) (App, bool) {
	index := slices.IndexFunc(registry, func(a App) bool { return a.ID == id })
	if index < 0 {
		return App{}, false
	}
	return registry[index], true
}

// OriginRef is the work origin reference for an app's record: "<app>:<id>".
func OriginRef(appID, id string) string { return appID + ":" + id }

// OriginApp is the registered app an origin reference names, else "": an
// unknown prefix never names an app that does not exist.
func OriginApp(ref string) string {
	id, _, found := strings.Cut(ref, ":")
	if !found {
		return ""
	}
	if _, ok := Get(id); !ok {
		return ""
	}
	return id
}
