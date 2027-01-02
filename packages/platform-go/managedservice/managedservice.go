// Package managedservice lists the background programs Bridge may keep running
// on a computer for another app. Bridge, its agent and the owning app read the
// same row, so adding a program is adding a row.
//
// A row is the whole permission. The agent installs only a program listed
// here, only at its listed path, and passes on only its listed calls.
package managedservice

import (
	"path"
	"path/filepath"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// CapabilityID names the agent's observation about hosting one service. Its ID
// is the service's, and a missing one's detail is a Refusal.
const CapabilityID = "managed-service"

// Refusal is why a computer can't host a service.
type Refusal string

const (
	// The computer only sends readings, so nothing may be installed on it.
	NeedsFullAccess Refusal = "needs_full_access"
	// Its credential store waits for a person after a restart.
	StoreNeedsAPerson Refusal = "store_needs_a_person"
	// Programs there start only once somebody signs in.
	StartsAfterSignIn Refusal = "starts_after_sign_in"
	// Its credential store could not be read, so nothing is known.
	StoreUnknown Refusal = "store_unknown"
)

// WillStartWithoutSignIn is the detail of a computer that can host a service,
// but first has to be told to run this user's services with nobody signed in.
// A person hears that before choosing it.
const WillStartWithoutSignIn = "will_start_without_sign_in"

// Desktop is Device Control's companion. It needs a signed-in screen, so the
// agent runs it through its own lifecycle and reaches it by its own route.
const Desktop = "device-control-desktop"

// ComputeWatcher ends rentals on time when the computer that rented them is off.
const ComputeWatcher = "compute-watcher"

// Service is one program.
type Service struct {
	ID string
	// Label is what a person reads in the computer's own list of services.
	Label, Description string
	// Binary is the file name under ~/.vrooli/bin, without .exe.
	Binary string
	// Scenario, RPCService and Methods are the only calls passed on to it.
	Scenario, RPCService string
	Methods              []string
	// Socket is the owner-only local address the program listens on.
	Socket string
	// StateDir is where the program keeps its files, relative to the home
	// folder. It is passed as --data and deleted with the service.
	StateDir string
	// Unattended means the program works after a restart with nobody there: it
	// starts by itself, and reads its key from the store.
	Unattended bool
	// Component is the part of the owning app that hands the program out, and
	// Package is the program's Go package in that part's module.
	Component, Package string
	// Carried is the folder an installed app keeps ready-made programs in, one
	// for each of Targets. An installed app can't build them itself.
	Carried string
	// Targets are the kinds of computer the program is built for, as os/arch.
	Targets []string
}

var catalogue = []Service{
	{ID: Desktop, Label: "Device Control desktop", Binary: "device-control-companion"},
	{
		ID: ComputeWatcher, Label: "Vrooli compute watcher",
		Description: "Ends rented computers on time when the computer that rented them is off",
		Binary:      "vrooli-compute-watcher",
		Scenario:    "compute-manager",
		RPCService:  "vrooli.compute_manager.v1.watch.WatchKeeperService",
		Methods:     []string{"Exchange"},
		Socket:      "vrooli.compute_manager.v1.watch.WatchKeeperService",
		StateDir:    ".vrooli/compute-watcher",
		Unattended:  true,
		Component:   "api",
		Package:     "./cmd/watcher",
		Carried:     "watchers",
		Targets:     []string{"windows/amd64", "darwin/amd64", "darwin/arm64", "linux/amd64", "linux/arm64"},
	},
}

// All returns every row.
func All() []Service { return append([]Service(nil), catalogue...) }

// Get finds a row. An empty ID is the desktop companion.
func Get(id string) (Service, bool) {
	if id == "" {
		id = Desktop
	}
	for _, s := range catalogue {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

// ForCall finds the program that answers a call Bridge was asked to pass on.
// claimed is true when the call names a listed program, even if the method or
// the path is not allowed. Such a call must not fall through to a scenario.
func ForCall(scenario, service, method, path, verb string) (s Service, allowed, claimed bool) {
	for _, row := range catalogue {
		if row.RPCService == "" || row.RPCService != service || row.Scenario != scenario {
			continue
		}
		for _, name := range row.Methods {
			if name == method && strings.Trim(path, "/") == service+"/"+method && (verb == "" || verb == "POST") {
				return row, true, true
			}
		}
		return row, false, true
	}
	return Service{}, false, false
}

// Path is where the program lives on a computer running goos.
func (s Service) Path(goos, home string) string {
	return repocontract.InstalledProgram(home, s.file(goos))
}

func (s Service) file(goos string) string {
	if goos == "windows" {
		return s.Binary + ".exe"
	}
	return s.Binary
}

// CarriedAt is where an installed app keeps the program for one of Targets,
// relative to the app's own folder and with forward slashes.
func (s Service) CarriedAt(target string) string {
	goos, goarch, _ := strings.Cut(target, "/")
	return path.Join(s.Carried, goos+"-"+goarch, s.file(goos))
}

// Data is where the program keeps its files.
func (s Service) Data(home string) string {
	return filepath.Join(home, filepath.FromSlash(s.StateDir))
}
