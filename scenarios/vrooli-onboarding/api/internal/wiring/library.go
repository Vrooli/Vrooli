// Package wiring joins the library, the setup, the computers and the support page to
// what really holds each answer on this computer.
package wiring

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/appinstall"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keys"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
)

// This file joins the library to the rest of the computer: where the files are,
// how memory is measured, and which door starts and stops things.

func Library(rooms *house.Store) *library.Library {
	door, roots, home := doors.Open()
	meter := &library.SharedMeter{Measure: MeasureMemory, Now: installation.Now}
	config := library.Config{
		Files:        &library.Files{Root: roots.CatalogRoot, Home: home, Bundled: roots.RepoRoot == ""},
		Offers:       offers{root: roots.CatalogRoot, home: home, bundled: roots.RepoRoot == ""},
		House:        rooms,
		Meter:        meter,
		Computer:     thisComputer,
		Now:          installation.Now,
		Installation: library.InstallationRoots{StateRoot: roots.StateRoot, Source: roots.Source},
		Sources:      library.NewPackageSources(doors.Packages()),
	}
	if config.Files.Bundled {
		config.Settings = installation.LoadSettings
		if contract, canRefresh, err := appinstall.DesktopFiles(roots.CatalogRoot); err == nil {
			config.Files.Contract = contract
			config.Control = door
			config.Desktop = doors.DesktopRuntime()
			if canRefresh {
				config.Describe = func(ctx context.Context, id, digest string, seq uint64) ([]byte, error) {
					apps, err := appinstall.Open(appinstall.Options{Root: roots.CatalogRoot, Home: home, Bundled: true})
					if err != nil {
						return nil, err
					}
					return apps.DesktopDescription(ctx, id, digest, seq)
				}
				config.AskSite = func(ctx context.Context) error {
					// Refresh is a read of the public list. A runtime here
					// would also try to recover interrupted installations.
					apps, err := appinstall.Open(appinstall.Options{Root: roots.CatalogRoot, Home: home, Bundled: true})
					if err != nil {
						return err
					}
					_, err = apps.Refresh(ctx)
					return err
				}
			}
		}
	} else {
		meter.Units = measureUnits
		config.Control = door
		config.AskSite = askSite
		config.Questions = openQuestions
	}
	return library.New(config)
}

// openQuestions are the ones that vrooli setup left for a person.
func openQuestions() ([]library.Question, error) {
	waiting, err := operatorcapability.Load()
	if err != nil {
		return nil, err
	}
	var open []library.Question
	for _, one := range waiting.Requests {
		if one.Decision != operatorcapability.DecisionDeclined {
			open = append(open, library.Question{Title: one.Title, Detail: one.Description})
		}
	}
	return open, nil
}

// offers reads the verified list and the added apps. Missing public inputs are
// a repair condition. They say nothing about the network or available apps.
type offers struct {
	root, home string
	bundled    bool
}

func (o offers) Library(ctx context.Context) (appinstall.Library, error) {
	apps, err := appinstall.Open(appinstall.Options{Root: o.root, Home: o.home, Bundled: o.bundled})
	if err != nil && o.bundled {
		return appinstall.Library{Site: appinstall.SiteStatus{RefusedReason: "This installation cannot verify its app catalog. Repair or update the desktop app to add apps."}}, nil
	}
	if err != nil {
		return appinstall.Library{}, err
	}
	return apps.Library(ctx)
}

// askSite fetches the site's list again. No answer from the site is a normal
// answer here: the last good list stays, and says how old it is.
func askSite(ctx context.Context) error {
	_, err := doors.Packages().Refresh(ctx)
	return err
}

// thisComputer is what this computer calls itself in every answer. Its id is the
// one that the part of Vrooli Bridge running here was given when it joined.
func thisComputer() library.Computer {
	name, err := os.Hostname()
	if err != nil {
		name = "This computer"
	}
	system := map[string]string{"darwin": "macos"}[runtime.GOOS]
	if system == "" {
		system = runtime.GOOS
	}
	id, _ := os.ReadFile(nodestate.NodeIDPath(installation.AgentStateDir()))
	return library.Computer{Name: name, System: system, ID: strings.TrimSpace(string(id))}
}

// MeasureMemory is a variable so that a test does not measure the real computer.
var MeasureMemory = measureMemory

// The same counters guide lifecycle budgets. Reading them directly avoids a
// full inventory scan, including graphics and desktop discovery, on a cold plan.
func measureMemory(context.Context) (library.Reading, error) {
	host, err := hostinventory.HostMemoryFacts()
	if err != nil || !host.Trustworthy {
		return library.Reading{}, errors.Join(errors.New("this computer did not say how much memory it has"), err)
	}
	return library.Reading{At: installation.Now(), TotalBytes: host.TotalBytes, FreeBytes: host.AvailableBytes}, nil
}

// A group that could not be read says -1 and is left out.
func measureUnits(ctx context.Context) ([]library.Unit, error) {
	data, err := doors.Command(ctx, "vrooli", "capacity", "consumers", "--json", "--limit", "0", "--window", (20 * time.Millisecond).String()).Output()
	if err != nil {
		return nil, fmt.Errorf("measure process memory: %w", err)
	}
	var said struct {
		Consumers []struct {
			Kind  string `json:"kind"`
			Name  string `json:"name"`
			Bytes int64  `json:"memory_bytes"`
		} `json:"consumers"`
	}
	if err := json.Unmarshal(data, &said); err != nil {
		return nil, fmt.Errorf("measure process memory: %w", err)
	}
	units := make([]library.Unit, 0, len(said.Consumers))
	for _, unit := range said.Consumers {
		engine := strings.EqualFold(unit.Kind, "resource")
		if unit.Bytes < 0 || (!engine && !strings.EqualFold(unit.Kind, "scenario")) {
			continue
		}
		units = append(units, library.Unit{Engine: engine, Name: unit.Name, Bytes: uint64(unit.Bytes)})
	}
	return units, nil
}

// ConnectedData joins shared app-data authority resolution to the live Bridge
// fleet inventory and the catalog this installation actually resolved. The
// catalog is built lazily on the first explicit shared open, never during API
// startup.
func ConnectedData(reach *nodereach.Client) *targetproxy.Authority {
	return &targetproxy.Authority{
		Directory: reach,
		Catalog:   connectedCatalog(appinstall.OpenDesktopScopes),
	}
}

// connectedCatalog uses the same catalog root as app installation. A desktop
// build requires the pinned projection, even if a checkout is also present.
func connectedCatalog(open func(string) (appinstall.DesktopScopes, error)) targetproxy.ProcedureScope {
	return targetproxy.NewLazyCatalog(func() (targetproxy.ProcedureScope, error) {
		root, err := installation.Catalog()
		if err != nil {
			return nil, err
		}
		if installation.Packaged() {
			scopes, err := open(root)
			if err != nil {
				return nil, err
			}
			return desktopScopes{scopes: scopes}, nil
		}
		catalog, err := scopecatalog.BuildResilient(root)
		if err != nil {
			return nil, err
		}
		return targetproxy.Catalog{Scopes: catalog}, nil
	})

}

// desktopScopes exposes the packaged catalog's pinned live read scope for only
// the generated live change feed procedure. It is a declaration hint, never a
// grant: remote Bridge approval and canonical publication still decide access.
type desktopScopes struct {
	scopes appinstall.DesktopScopes
}

func (d desktopScopes) DeclaredScope(scenario, procedure string) (string, bool, error) {
	if d.scopes == nil || procedure != livechangev1connect.ChangeFeedServiceWatchChangesProcedure {
		return "", false, nil
	}
	scope, ok := d.scopes.LiveReadScope(scenario)
	if !ok || scope == "" {
		return "", false, nil
	}
	return scope, true, nil
}

// Keys joins the keys that apps ask for to the credential authority.
func Keys(apps *library.Library) *keys.Service {
	return &keys.Service{Asked: apps, Store: keystore.Store{}, Dir: installation.StateDir, Now: installation.Now}
}
