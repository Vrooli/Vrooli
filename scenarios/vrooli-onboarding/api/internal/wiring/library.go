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

	"github.com/vrooli/platform-go/nodestate"
	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/operatorcapability"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/hostcheck"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keys"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
)

// This file joins the library to the rest of the computer: where the files are,
// how memory is measured, and which door starts and stops things.

func Library(rooms *house.Store) *library.Library {
	door, roots, home := doors.Open()
	return library.New(library.Config{
		Files:     &library.Files{Root: roots.CatalogRoot, Home: home},
		Control:   door,
		Offers:    offers{root: roots.CatalogRoot, home: home},
		AskSite:   askSite,
		House:     rooms,
		Meter:     &library.SharedMeter{Measure: MeasureMemory, Now: installation.Now},
		Computer:  thisComputer,
		Questions: openQuestions,
		Now:       installation.Now,
	})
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

// offers reads the site's kept list and the added apps. A copy of Vrooli without
// its own contract file has neither.
type offers struct{ root, home string }

func (o offers) Library(ctx context.Context) (appinstall.Library, error) {
	apps, err := appinstall.Open(appinstall.Options{Root: o.root, Home: o.home})
	if errors.Is(err, os.ErrNotExist) {
		return appinstall.Library{}, nil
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

// measureMemory asks the control plane what each process group holds right now.
// A group that could not be read says -1 and is left out.
func measureMemory(ctx context.Context) (library.Reading, error) {
	host, err := hostcheck.Probe(ctx)
	if host.MemoryTotalBytes == nil || host.MemoryAvailableBytes == nil {
		return library.Reading{}, errors.Join(errors.New("this computer did not say how much memory it has"), err)
	}
	data, err := doors.Command(ctx, "vrooli", "capacity", "consumers", "--json", "--limit", "0", "--window", (20 * time.Millisecond).String()).Output()
	if err != nil {
		return library.Reading{}, fmt.Errorf("measure memory: %w", err)
	}
	var said struct {
		Consumers []struct {
			Kind  string `json:"kind"`
			Name  string `json:"name"`
			Bytes int64  `json:"memory_bytes"`
		} `json:"consumers"`
	}
	if err := json.Unmarshal(data, &said); err != nil {
		return library.Reading{}, fmt.Errorf("measure memory: %w", err)
	}
	reading := library.Reading{At: installation.Now(), TotalBytes: *host.MemoryTotalBytes, FreeBytes: *host.MemoryAvailableBytes}
	for _, unit := range said.Consumers {
		engine := strings.EqualFold(unit.Kind, "resource")
		if unit.Bytes < 0 || (!engine && !strings.EqualFold(unit.Kind, "scenario")) {
			continue
		}
		reading.Units = append(reading.Units, library.Unit{Engine: engine, Name: unit.Name, Bytes: uint64(unit.Bytes)})
	}
	return reading, nil
}

// Keys joins the keys that apps ask for to the credential authority.
func Keys(apps *library.Library) *keys.Service {
	return &keys.Service{Asked: apps, Store: keystore.Store{}, Dir: installation.StateDir, Now: installation.Now}
}
