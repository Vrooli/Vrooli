package computers

import (
	"context"
	"time"

	"compute-manager/internal/rental"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/proto"
)

// Node is one computer Bridge has joined and not revoked.
type Node struct {
	ID, Name, OS, Arch string
	// MachineID is Bridge's physical machine. Rentals name it.
	MachineID string
	// Addresses are the machine's own locators, to recognise a found server.
	Addresses            []string
	ControlPlane, Online bool
	LastSeenAt           time.Time
	Scopes               []string
	// OwnLimit is what a person at that computer limited it to: look-only,
	// operate or nothing. It holds whatever the scopes allow.
	OwnLimit             string
	EnrollmentGeneration int64
	// LooksLike is an older node this one says it is the same computer as.
	LooksLike string
}

// Reading is one moment of the four basics with the sizes that came with it.
type Reading struct {
	Moment  *computersv1.Reading
	Cores   float64
	Memory  int64
	GPU     int64
	Disk    int64
	GPUName string
}

// NodeReadings is what Bridge holds about one node.
type NodeReadings struct {
	// Current means the newest may be shown as now.
	Current bool
	// Oldest first.
	History []Reading
}

// Rental is what this package shows about one rented computer.
type Rental struct {
	ID, Owner, Name string
	// Shared rentals are kept by another app and belong on every person's list.
	Shared                                            bool
	Provider, ProviderName, Region                    string
	Payer                                             sharedv1.Payer
	State                                             computersv1.ComputerState
	Kept                                              bool
	Price                                             *computersv1.Price
	StartsAt, StartedAt, EndsAt, LatestEndAt, EndedAt time.Time
	EndsWhenTasksFinish                               bool
	// Watchable means its current end time is one a watcher holds.
	Watchable                                             bool
	SoFar, AtMost                                         *sharedv1.Money
	NextBillAt                                            time.Time
	ProviderURL, Deployment, MachineID, ServerID, Address string
	// MovedTo is the computer that took over from it.
	MovedTo                                string
	OS, Arch, GPUName                      string
	Cores                                  float64
	MemoryBytes, DiskBytes, GPUMemoryBytes int64
	StillCharging                          *computersv1.StillCharging
	Leaving                                *computersv1.Leaving
	Files                                  *computersv1.FilesPlan
}

// FoundServer is a server in a connected account that was not rented here.
type FoundServer struct {
	Provider, ProviderName, ServerID       string
	Name, Region, Address, ProviderURL     string
	Arch, GPUName                          string
	Cores                                  float64
	MemoryBytes, DiskBytes, GPUMemoryBytes int64
	Monthly                                *sharedv1.Money
	TaxBasis                               string
	CreatedAt, ObservedAt                  time.Time
}

// Task is one task with the computer it is on.
type Task struct {
	ComputerID string
	Slice      *computersv1.TaskSlice
	// Command is what was typed for a task nobody named. Not everybody who looks
	// may see it.
	Command string
}

// seenBy is the task as this viewer may see it.
func (t Task) seenBy(viewer Viewer) *computersv1.TaskSlice {
	if t.Command == "" || !viewer.Commands {
		return t.Slice
	}
	named := proto.Clone(t.Slice).(*computersv1.TaskSlice)
	named.Title = t.Command
	return named
}

// TaskList is System Monitor's answer.
type TaskList struct {
	Tasks []Task
	// Unread names computers whose queue did not answer.
	Unread []string
}

// Screen is Device Control's entry for a computer's own screen.
type Screen struct {
	DeviceID string
	// HostNodeID is empty for the computer Device Control runs on.
	HostNodeID string
}

// Problem is a source that could not be read in full.
type Problem struct {
	Source, Reason string
	LastGoodAt     time.Time
}

// Each source is one call for the whole list. None is asked once per computer.
type (
	Fleet interface {
		Nodes(ctx context.Context) ([]Node, error)
	}
	Readings interface {
		// Readings returns every node's newest reading, or its last hour.
		// looking asks the agents for a quicker pace.
		Readings(ctx context.Context, nodeIDs []string, latestOnly, looking bool) (map[string]NodeReadings, error)
	}
	Rentals interface {
		Rentals(ctx context.Context) ([]Rental, error)
	}
	// Names keeps what a person calls a rental.
	Names interface {
		Rename(ctx context.Context, rentalID, name string) error
	}
	Found interface {
		Found(ctx context.Context) ([]FoundServer, []Problem, error)
	}
	// Apps asks a node which apps run there.
	Apps interface {
		Running(ctx context.Context, nodeID, app string) (bool, error)
	}
	// Monitored names the nodes Bridge has seen System Monitor run on. A node
	// missing from it is unknown, not without it.
	Monitored interface {
		Monitored(ctx context.Context) (map[string]bool, error)
	}
	// Costs owns every monthly figure, so that each page shows the same one.
	Costs interface {
		SoFar(ctx context.Context) (total *sharedv1.Money, byComputer map[string]*sharedv1.Money, err error)
	}
	Tasks interface {
		Tasks(ctx context.Context) (TaskList, error)
	}
	Screens interface {
		Screens(ctx context.Context) ([]Screen, error)
	}
	// Watcher says which computer keeps watch and whether it is awake.
	Watcher interface {
		Watching(ctx context.Context) (rental.Watching, error)
	}
	// Forgetter removes an owned computer at Bridge.
	Forgetter interface {
		Forget(ctx context.Context, nodeID string) error
	}
	// Links gives the browser address of another app's page, or nothing.
	Links interface {
		Screen(ctx context.Context, nodeID string) string
		SystemMonitor(ctx context.Context, computerID string) string
		// Join opens Bridge's own form for connecting one server.
		Join(ctx context.Context, address string) string
	}
)
