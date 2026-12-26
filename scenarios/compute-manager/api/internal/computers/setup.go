package computers

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/plain"
	"compute-manager/internal/rental"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
)

// What can be installed.
const (
	setupTasks         = "tasks"
	setupSystemMonitor = "system_monitor"
)

const (
	setupWorking  = "working"
	setupNeedsYou = "needs_you"
	setupFailed   = "failed"
	setupDone     = "done"
)

// A request that never reached Bridge is given up after this long.
const setupUnsent = 2 * time.Minute

// Progress is how far Bridge got.
type Progress struct {
	// working, needs_password, done or failed.
	State, Reason, NodeID string
}

const (
	progressWorking       = "working"
	progressNeedsPassword = "needs_password"
	progressDone          = "done"
	progressFailed        = "failed"
)

// Installer asks Bridge to change a computer. It never takes a password.
type Installer interface {
	// Connect joins the server at this address and returns Bridge's operation.
	Connect(ctx context.Context, address string) (string, error)
	Connecting(ctx context.Context, operationID string) (Progress, error)
	// Install puts System Monitor on a joined computer and starts it.
	Install(ctx context.Context, nodeID, requestID string) (string, error)
	Installing(ctx context.Context, runID string) (Progress, error)
}

// Courier sends the finished System Monitor to a rented computer, which has
// nothing to build it with.
type Courier interface {
	// Suits says whether there is one for this system, and if not, why.
	Suits(ctx context.Context, os, arch string) (bool, string)
	Send(ctx context.Context, nodeID, requestID string) (string, error)
	Sending(ctx context.Context, operationID string) (Progress, error)
}

func isRental(computerID string) bool { return strings.HasPrefix(computerID, rentalPrefix) }

// TakesTasks says whether a new computer could be given what runs tasks.
func (s *Service) TakesTasks(ctx context.Context, os, arch string) (bool, string) {
	if s.Courier == nil {
		return false, ""
	}
	return s.Courier.Suits(ctx, os, arch)
}

// Unready says why nothing can be installed yet.
type Unready string

func (u Unready) Error() string { return string(u) }

type setup struct {
	ComputerID, What, State, Reason, OperationID, Address string
	StartedAt                                             time.Time
}

func canRunTasks(level string) bool { return level == "operate" || level == "full" }

// limited says who keeps a joined computer from running tasks. Joining gives
// full control, so a person chose this, and nothing here undoes it.
func limited(c *computersv1.Computer) error {
	if c.OwnLimit != "" {
		return Unready("a limit set on that computer keeps it from running tasks")
	}
	return Unready("a limit set in Bridge keeps it from running tasks")
}

// SetUp starts installing what a computer needs, or returns the computer with
// the setup already under way.
func (s *Service) SetUp(ctx context.Context, viewer Viewer, id, what string) (*computersv1.Computer, error) {
	if what != setupTasks && what != setupSystemMonitor {
		return nil, ErrUnknownSetup
	}
	if s.Installer == nil {
		return nil, Unready("Bridge cannot be reached")
	}
	view, err := s.List(ctx, viewer)
	if err != nil {
		return nil, err
	}
	c := view.Find(id)
	if c == nil {
		return nil, ErrNotFound
	}
	if err := s.start(ctx, c, what); err != nil {
		return nil, err
	}
	updated, err := s.List(ctx, viewer)
	if err != nil {
		return nil, err
	}
	return updated.Find(c.Id), nil
}

func (s *Service) start(ctx context.Context, c *computersv1.Computer, what string) error {
	// Two requests at once must not ask Bridge twice.
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	all, err := s.store.setups(ctx)
	if err != nil {
		return err
	}
	current, found := all[c.Id][what]
	if found && (current.State == setupWorking || current.State == setupDone) {
		return nil
	}
	next := setup{ComputerID: c.Id, What: what, State: setupWorking, StartedAt: s.Now().UTC()}
	var ask func() (string, error)
	switch {
	case what == setupTasks && c.NodeId != "":
		if !canRunTasks(c.GrantLevel) {
			return limited(c)
		}
		return s.store.dropSetup(ctx, c.Id, what)
	case what == setupTasks:
		if c.Tenure != computersv1.Tenure_TENURE_FOUND {
			return Unready("it has not finished joining")
		}
		next.Address = s.address(ctx, c.Id)
		if next.Address == "" {
			return Unready("its provider gives no address to reach it at")
		}
		ask = func() (string, error) { return s.Installer.Connect(ctx, next.Address) }
	case c.ThisComputer:
		return Unready("System Monitor on this computer is installed with vrooli itself")
	case c.NodeId == "":
		return Unready("it has not joined yet")
	case !canRunTasks(c.GrantLevel):
		return limited(c)
	case isRental(c.Id) && s.Courier == nil:
		return Unready("a rented computer cannot take tasks yet")
	default:
		put := s.Installer.Install
		if isRental(c.Id) {
			put = s.Courier.Send
		}
		ask = func() (string, error) {
			return put(ctx, c.NodeId, fmt.Sprintf("system-monitor:%s:%d", c.NodeId, next.StartedAt.Unix()))
		}
	}
	// Written before Bridge is asked, so a lost reply is not asked again at once.
	if err := s.store.saveSetup(ctx, next); err != nil {
		return err
	}
	operation, err := ask()
	if err != nil {
		next.State, next.Reason = setupFailed, "Bridge "+plain.Of(err, "could not do it just now")
	}
	next.OperationID = operation
	return s.store.saveSetup(ctx, next)
}

// monitorAgain is how long a failed start is left alone before the next one.
const monitorAgain = 5 * time.Minute

// Monitor starts System Monitor on a rental that joined, on the same record as
// the button, so the two never start it twice.
func (s *Service) Monitor(ctx context.Context, computerID, machineID string, since time.Time) (rental.Program, error) {
	if s.Courier == nil {
		return rental.Program{State: rental.ProgramNone}, nil
	}
	all, err := s.store.setups(ctx)
	if err != nil {
		return rental.Program{}, err
	}
	last, asked := all[computerID][setupSystemMonitor]
	if asked = asked && !last.StartedAt.Before(since); asked {
		switch {
		case last.State == setupDone:
			return rental.Program{State: rental.ProgramDone}, nil
		case last.State == setupWorking:
			return rental.Program{State: rental.ProgramWorking}, nil
		case s.Now().Sub(last.StartedAt) < monitorAgain:
			return rental.Program{State: rental.ProgramFailed, Reason: last.Reason}, nil
		}
	}
	nodes, err := s.Fleet.Nodes(ctx)
	if err != nil {
		return rental.Program{}, err
	}
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.MachineID == machineID })
	if i < 0 || !nodes[i].Online {
		return rental.Program{State: rental.ProgramWorking}, nil
	}
	n := nodes[i]
	if !canRunTasks(grantLevel(n.Scopes, n.OwnLimit)) {
		return rental.Program{State: rental.ProgramLimited}, nil
	}
	if last.State != "" && !asked {
		// It was about the server this one replaces.
		if err := s.store.dropSetup(ctx, computerID, setupSystemMonitor); err != nil {
			return rental.Program{}, err
		}
	}
	c := &computersv1.Computer{Id: computerID, NodeId: n.ID, GrantLevel: grantLevel(n.Scopes, n.OwnLimit), OwnLimit: n.OwnLimit}
	if err := s.start(ctx, c, setupSystemMonitor); err != nil {
		return rental.Program{}, err
	}
	return rental.Program{State: rental.ProgramWorking}, nil
}

// HasMonitor says whether System Monitor is on a joined computer: because it was
// started from here, because Bridge saw it there, or because the computer says
// that it runs.
func (s *Service) HasMonitor(ctx context.Context, computerID, machineID string) (bool, error) {
	all, err := s.store.setups(ctx)
	if err != nil {
		return false, err
	}
	if put, asked := all[computerID][setupSystemMonitor]; asked && put.State != setupFailed {
		return true, nil
	}
	if s.Fleet == nil || s.Monitored == nil || s.Apps == nil {
		return false, plain.New("Bridge cannot be reached")
	}
	nodes, err := s.Fleet.Nodes(ctx)
	if err != nil {
		return false, err
	}
	i := slices.IndexFunc(nodes, func(n Node) bool { return n.MachineID == machineID })
	if i < 0 || !nodes[i].Online {
		return false, plain.New("That computer does not answer")
	}
	seen, err := s.Monitored.Monitored(ctx)
	if err != nil || seen[nodes[i].ID] {
		return err == nil, err
	}
	return s.Apps.Running(ctx, nodes[i].ID, "system-monitor")
}

// address is where a found server can be reached.
func (s *Service) address(ctx context.Context, computerID string) string {
	s.found.mu.Lock()
	servers := s.found.value.servers
	s.found.mu.Unlock()
	keys, err := s.store.ids(ctx)
	if err != nil {
		return ""
	}
	for i := range servers {
		key := foundKey(&servers[i])
		if key == computerID || keys[key] == computerID {
			return servers[i].Address
		}
	}
	return ""
}

// Advance looks at every setup that is not over and records how it went.
func (s *Service) Advance(ctx context.Context) error {
	if s.Installer == nil {
		return nil
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	all, err := s.store.setups(ctx)
	if err != nil {
		return err
	}
	var pending []setup
	for _, byWhat := range all {
		for _, v := range byWhat {
			if v.State == setupWorking || v.State == setupNeedsYou {
				pending = append(pending, v)
			}
		}
	}
	if len(pending) == 0 {
		return nil
	}
	view, err := s.List(ctx, Viewer{})
	if err != nil {
		return err
	}
	var failures []error
	for _, v := range pending {
		failures = append(failures, s.advance(ctx, v, view.Find(v.ComputerID)))
	}
	return errors.Join(failures...)
}

func (s *Service) advance(ctx context.Context, v setup, c *computersv1.Computer) error {
	fail := func(reason string) error {
		v.State, v.Reason = setupFailed, reason
		return s.store.saveSetup(ctx, v)
	}
	// A server joined through Bridge's own form counts like any other.
	if v.What == setupTasks && c != nil && c.NodeId != "" {
		return s.store.dropSetup(ctx, v.ComputerID, v.What)
	}
	if v.State == setupNeedsYou {
		return nil
	}
	if v.OperationID == "" {
		if s.Now().Sub(v.StartedAt) > setupUnsent {
			return fail("It was interrupted before Bridge answered.")
		}
		return nil
	}
	read := s.Installer.Connecting
	if v.What == setupSystemMonitor {
		read = s.Installer.Installing
		if isRental(v.ComputerID) {
			if s.Courier == nil {
				return fail("A rented computer cannot take tasks yet.")
			}
			read = s.Courier.Sending
		}
	}
	progress, err := read(ctx, v.OperationID)
	if err != nil {
		// Not knowing is not failing. It is asked again.
		return err
	}
	switch progress.State {
	case progressNeedsPassword:
		v.State, v.Reason = setupNeedsYou, "Bridge couldn't sign in there. Finish it in Bridge."
	case progressFailed:
		return fail(progress.Reason)
	case progressDone:
		if v.What == setupSystemMonitor {
			v.State = setupDone
			break
		}
		return s.store.dropSetup(ctx, v.ComputerID, v.What)
	default:
		return nil
	}
	return s.store.saveSetup(ctx, v)
}

// describe puts a computer's setups on it.
func (s *Service) describe(ctx context.Context, c *computersv1.Computer, byWhat map[string]setup) {
	if byWhat[setupSystemMonitor].State == setupDone {
		c.HasSystemMonitor = true
	}
	var newest setup
	for _, v := range byWhat {
		if v.State != setupDone && v.StartedAt.After(newest.StartedAt) {
			newest = v
		}
	}
	if newest.State == "" {
		return
	}
	c.Setup = &computersv1.Setup{What: newest.What, State: newest.State, Reason: newest.Reason, StartedAt: stamp(newest.StartedAt)}
	if newest.State == setupNeedsYou && s.Links != nil {
		c.Setup.OpenUrl = s.Links.Join(ctx, newest.Address)
	}
}
