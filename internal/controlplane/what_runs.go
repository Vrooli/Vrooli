package controlplane

import (
	"context"
	"maps"
	"slices"
)

// WhatRuns is what ran at one moment, in the order in which it starts again. It
// is for a change that has to stop everything in between.
type WhatRuns struct {
	Engines [][]string
	Apps    []string
}

// WhatRuns looks now.
func (d *Door) WhatRuns(ctx context.Context) (WhatRuns, error) {
	h, err := d.look(ctx)
	if err != nil {
		return WhatRuns{}, err
	}
	var apps, engines []string
	for id := range maps.Keys(h.instances) {
		if _, known := h.apps[id]; known {
			apps = append(apps, id)
		}
	}
	for id, seen := range h.seen {
		if _, known := h.engines[id]; known && seen.Running {
			engines = append(engines, id)
		}
	}
	waves, apps := h.inOrder(apps, engines)
	for i, wave := range waves {
		// An app may run without an engine it would like to have.
		waves[i] = slices.DeleteFunc(wave, func(id string) bool {
			seen, looked := h.seen[id]
			return looked && !seen.Running
		})
	}
	return WhatRuns{Engines: waves, Apps: apps}, nil
}

// Start starts it again by a vrooli command that the caller chooses, because
// the installed vrooli may be another one by then.
func (w WhatRuns) Start(ctx context.Context, vrooli func(context.Context, ...string) error, logf func(string, ...any)) {
	startAll(ctx, w.Engines, w.Apps, vrooli, logf)
}
