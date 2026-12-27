package setup

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"google.golang.org/protobuf/proto"
)

// Helper is a coding agent that can do a person's jobs. SignedIn is nil when
// nobody could tell.
type Helper struct {
	ID, Name string
	// Here says that it is on this computer.
	Here     bool
	SignedIn *bool
	Cost     string
	Extra    bool
	Role     string
	// Missing says in one sentence why it cannot work yet, and MendURL where a
	// person changes that. Empty: it works.
	Missing, MendURL string

	bill int
	// mendInApp says that MendURL is a page of another app of this Vrooli.
	mendInApp bool
}

func (h Helper) rank() int {
	switch {
	case h.Missing == "" && h.SignedIn != nil:
		return 0
	case h.Missing == "":
		return 1
	case h.Here:
		return 2
	default:
		return 3
	}
}

func here(helpers []Helper) []Helper {
	return slices.DeleteFunc(slices.Clone(helpers), func(helper Helper) bool { return !helper.Here })
}

// WireHelpers writes helpers for the screen. Back is the page of this app that a
// person comes from; another app of this Vrooli gets it, and nobody else.
func WireHelpers(helpers []Helper, back string) []*setupv1.Helper {
	wired := make([]*setupv1.Helper, 0, len(helpers))
	for _, helper := range helpers {
		one := &setupv1.Helper{Id: helper.ID, Name: helper.Name, Cost: helper.Cost, CostsExtra: helper.Extra, Missing: helper.Missing, MendUrl: helper.MendURL}
		if helper.SignedIn != nil {
			one.SignedIn = proto.Bool(*helper.SignedIn)
		}
		if helper.mendInApp && back != "" {
			one.MendUrl += "?" + url.Values{"from": {installation.ScenarioName}, "back": {back}}.Encode()
		}
		wired = append(wired, one)
	}
	return wired
}

// Seen is what one look at the computer found. A zero number was not found out.
type Seen struct {
	System                                 string
	MemoryBytes, FreeMemoryBytes, FreeDisk uint64
	Graphics                               []string
	GraphicsKnown, WatchingKnown, Watching bool
}

// findings says what was seen. What could not be seen is said too.
func findings(seen Seen, helpers []Helper) []*setupv1.Finding {
	list := []*setupv1.Finding{{Id: "system", Label: seen.System, Known: seen.System != ""}}
	memory := &setupv1.Finding{Id: "memory", Label: "Memory", Detail: "We could not see how much there is."}
	if seen.MemoryBytes > 0 {
		memory.Known, memory.Label, memory.Detail = true, size(seen.MemoryBytes)+" of memory", ""
		if seen.FreeMemoryBytes > 0 {
			memory.Detail = size(seen.FreeMemoryBytes) + " free now"
		}
	}
	disk := &setupv1.Finding{Id: "disk", Label: "Disk", Detail: "We could not see how much is free."}
	if seen.FreeDisk > 0 {
		disk.Known, disk.Label, disk.Detail = true, size(seen.FreeDisk)+" free on the disk", ""
	}
	list = append(list, memory, disk)
	for index, name := range seen.Graphics {
		list = append(list, &setupv1.Finding{Id: fmt.Sprintf("graphics-%d", index+1), Label: "A graphics card", Detail: name, Known: true})
	}
	watch := &setupv1.Finding{Id: "watching", Label: "Keeping apps on", Detail: "We could not see whether Vrooli keeps apps on."}
	if seen.WatchingKnown {
		watch.Known, watch.Detail = true, "Vrooli keeps your apps on."
		if !seen.Watching {
			watch.Detail = "Vrooli does not keep your apps on right now."
		}
	}
	list = append(list, watch)
	helpers = here(helpers)
	if len(helpers) == 0 {
		list = append(list, &setupv1.Finding{Id: "helpers", Label: "No coding agent", Detail: "You need one only for jobs that write code.", Known: true})
	}
	for _, helper := range helpers {
		finding := &setupv1.Finding{Id: "helper-" + helper.ID, Label: helper.Name, Known: helper.SignedIn != nil}
		switch {
		case helper.ID == LocalID:
			finding.Known, finding.Detail = true, "Downloaded and ready"
		case helper.SignedIn == nil:
			finding.Detail = "Found here. We cannot see whether you are signed in."
		case *helper.SignedIn:
			finding.Detail = "Signed in"
		default:
			finding.Detail = "Found here, signed out"
		}
		list = append(list, finding)
	}
	return list
}

func size(bytes uint64) string {
	const gigabyte = 1 << 30
	if bytes < 10*gigabyte {
		return strings.Replace(fmt.Sprintf("%.1f GB", float64(bytes)/gigabyte), ".0 ", " ", 1)
	}
	return fmt.Sprintf("%d GB", (bytes+gigabyte/2)/gigabyte)
}

// Look finds what the first day shows.
type Look func(ctx context.Context) Seen
