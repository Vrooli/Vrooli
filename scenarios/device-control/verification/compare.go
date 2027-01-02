package verification

import "errors"

type Comparison struct {
	PreviousID  string        `json:"previous_id"`
	CurrentID   string        `json:"current_id"`
	Regressions int           `json:"regressions"`
	Fixes       int           `json:"fixes"`
	Unchanged   int           `json:"unchanged"`
	Changes     []CheckChange `json:"changes"`
	Evidence    []ImageChange `json:"evidence"`
}

type CheckChange struct {
	Before Check  `json:"before"`
	After  Check  `json:"after"`
	Action string `json:"action"`
}

type ImageChange struct {
	Before  Evidence `json:"before"`
	After   Evidence `json:"after"`
	Changed bool     `json:"changed"`
}

var errCompare = errors.New("compare two distinct completed checks in time order with identical URL, profile and assertions")

// Compare matches observations by viewport and check, independent of execution
// order. A different JPEG is useful evidence but is never itself a regression.
func Compare(previous, current Report) (Comparison, error) {
	complete := func(r Report) bool { return r.Status == Passed || r.Status == Failed }
	if previous.ID == current.ID || !complete(previous) || !complete(current) ||
		previous.StartedAt.After(current.StartedAt) || previous.InputSHA256 != current.InputSHA256 ||
		!sha256Hex.MatchString(current.InputSHA256) || previous.Profile != current.Profile || previous.URL != current.URL ||
		len(previous.Checks) != len(current.Checks) || len(previous.Evidence) != len(current.Evidence) {
		return Comparison{}, errCompare
	}
	checks := make(map[[2]string]Check)
	for _, c := range previous.Checks {
		checks[[2]string{c.Viewport, c.Name}] = c
	}
	images := make(map[string]Evidence)
	for _, e := range previous.Evidence {
		images[e.Viewport] = e
	}
	diff := Comparison{PreviousID: previous.ID, CurrentID: current.ID, Changes: []CheckChange{}, Evidence: []ImageChange{}}
	for _, c := range current.Checks {
		key := [2]string{c.Viewport, c.Name}
		before, ok := checks[key]
		if !ok {
			return Comparison{}, errCompare
		}
		delete(checks, key)
		if before == c {
			diff.Unchanged++
			continue
		}
		action := "Review the changed observation alongside the two screenshots."
		if c.Status == Failed {
			if before.Status == Passed {
				diff.Regressions++
			}
			action = remedies[c.Name]
		} else if before.Status == Failed {
			diff.Fixes++
			action = "Confirm the fix in the current screenshot."
		}
		diff.Changes = append(diff.Changes, CheckChange{before, c, action})
	}
	for _, e := range current.Evidence {
		before, ok := images[e.Viewport]
		if !ok || before.Width != e.Width || before.Height != e.Height {
			return Comparison{}, errCompare
		}
		delete(images, e.Viewport)
		diff.Evidence = append(diff.Evidence, ImageChange{before, e, before.SHA256 != e.SHA256})
	}
	return diff, nil
}

var remedies = map[string]string{
	"page":          "Check the HTTP status and whether the page renders visible content.",
	"console":       "Reproduce at this viewport and inspect the browser console for errors and uncaught exceptions.",
	"network":       "Check the failing response codes and inspect the page's same-origin resources.",
	"accessibility": "Inspect the listed axe rule IDs and affected nodes, then retest with assistive technology.",
	"layout":        "Find elements wider than this viewport and check their minimum width and wrapping.",
	"expect_text":   "Check whether the expected text is visible before any interaction.",
	"interaction":   "Check the button's accessible name, visibility and the new text revealed on click.",
}
