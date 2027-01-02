package vrooli

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/platform"
)

const (
	relayedCallerCheckID = "vrooli-relayed-caller"
	// HealthService names this API in its health answer, and the caller field
	// says how it saw whoever asked.
	HealthService      = "Vrooli Autoheal API"
	CallerThisComputer = "this_computer"
	CallerElsewhere    = "elsewhere"

	ownScenario = "vrooli-autoheal"
	ownHealth   = "/api/v1/health"
)

// Where page servers carry another app's pages.
var relayPaths = []string{
	"/embedded/" + ownScenario + ownHealth,
	"/apps/" + ownScenario + "/proxy" + ownHealth,
}

// RelayedCallerCheck finds page servers that show other apps and keep to
// themselves that the caller is in the network.
//
// Apps ask nobody to sign in at the computer they run on. A page server reaches
// them over loopback, so when it does not state the caller's address, every
// device in the network passes for this computer in every app behind it. The
// source may be right while a process started earlier still does this, which
// only asking the running process shows. The check asks each one for this API's
// own health, which says how it saw the caller.
type RelayedCallerCheck struct {
	servers func() ([]pageServer, []string, error)
	network networkCaller
}

func NewRelayedCallerCheck() *RelayedCallerCheck {
	return &RelayedCallerCheck{servers: pageServersHere, network: networkCaller{networkAddresses}}
}

func pageServersHere() ([]pageServer, []string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, nil, err
	}
	return runningPageServers(home)
}

func (c *RelayedCallerCheck) ID() string    { return relayedCallerCheckID }
func (c *RelayedCallerCheck) Title() string { return "Apps Shown Inside Other Apps" }
func (c *RelayedCallerCheck) Description() string {
	return "Asks every running page server, as a device in the network, whether it passes the caller's address on to the apps it shows"
}

func (c *RelayedCallerCheck) Importance() string {
	return "Where it does not, any device in the network opens the apps behind it as if it were this computer, without a sign-in"
}
func (c *RelayedCallerCheck) Category() checks.Category   { return checks.CategoryScenario }
func (c *RelayedCallerCheck) IntervalSeconds() int        { return 900 }
func (c *RelayedCallerCheck) Platforms() []platform.Type  { return nil }
func (c *RelayedCallerCheck) CheckTimeout() time.Duration { return 5 * time.Minute }

// HasOperatorDecisionPath: a restart ends what people have open in an app, so
// the check names the app and leaves the moment to a person.
func (c *RelayedCallerCheck) HasOperatorDecisionPath() bool { return true }

type relayVerdict int

const (
	relaysNothing relayVerdict = iota
	relayStatesCaller
	relayHidesCaller
	relayUnclear
)

func (c *RelayedCallerCheck) Run(ctx context.Context) checks.Result {
	servers, unread, err := c.servers()
	if err != nil {
		return networkResult(c.ID(), checks.StatusUndetermined, "can't tell: the list of running apps is unreadable", nil, nil)
	}
	own := slices.IndexFunc(servers, func(s pageServer) bool { return s.Name == ownScenario })
	if own < 0 {
		return networkResult(c.ID(), checks.StatusUndetermined, "can't tell: the page server of "+ownScenario+" is not running", nil, nil)
	}
	// Every relay ends at this app's own page server, so that one goes first.
	switch c.ask(ctx, servers[own], ownHealth) {
	case relayHidesCaller:
		return networkResult(c.ID(), checks.StatusCritical, "restart "+ownScenario+": its page server passes devices in the network off as this computer", []string{ownScenario}, nil)
	case relayStatesCaller:
	default:
		return networkResult(c.ID(), checks.StatusUndetermined, "can't tell: the page server of "+ownScenario+" gives no clear answer at the network address", nil, []string{ownScenario})
	}
	found := askEach(slices.Delete(servers, own, own+1), func(server pageServer) relayVerdict {
		worst := relaysNothing
		for _, path := range relayPaths {
			switch verdict := c.ask(ctx, server, path); {
			case verdict == relayHidesCaller:
				return verdict
			case verdict > worst:
				worst = verdict
			}
		}
		return worst
	})
	unclear := append(found[relayUnclear], unread...)
	slices.Sort(unclear)
	result := networkFinding(c.ID(), found[relayHidesCaller], unclear,
		"devices in the network pass for this computer in the apps shown inside",
		"every app that shows other apps passes the caller's address on")
	result.Details["statesCaller"] = found[relayStatesCaller]
	return result
}

func (c *RelayedCallerCheck) ask(ctx context.Context, server pageServer, path string) relayVerdict {
	answer, err := c.network.get(ctx, server, path)
	if errors.Is(err, errNotOnNetwork) {
		return relaysNothing
	}
	if err != nil {
		return relayUnclear
	}
	var health struct {
		Service string `json:"service"`
		Caller  string `json:"caller"`
	}
	if json.Unmarshal(answer.Body, &health) != nil || health.Service != HealthService {
		if answer.Status >= http.StatusInternalServerError {
			return relayUnclear
		}
		// Refused, unknown there, or a page of the app itself.
		return relaysNothing
	}
	switch health.Caller {
	case CallerElsewhere:
		return relayStatesCaller
	case CallerThisComputer:
		return relayHidesCaller
	}
	return relayUnclear
}

// networkFinding names the apps to restart, and those that gave no answer.
func networkFinding(checkID string, open, unclear []string, fault, fine string) checks.Result {
	noAnswer := "can't tell for " + strings.Join(unclear, ", ")
	switch {
	case len(open) > 0:
		message := "restart " + strings.Join(open, ", ") + ": " + fault
		if len(unclear) > 0 {
			message += "; " + noAnswer
		}
		return networkResult(checkID, checks.StatusCritical, message, open, unclear)
	case len(unclear) > 0:
		return networkResult(checkID, checks.StatusUndetermined, noAnswer, nil, unclear)
	}
	return networkResult(checkID, checks.StatusOK, fine, nil, nil)
}

func networkResult(checkID string, status checks.Status, message string, open, unclear []string) checks.Result {
	details := map[string]interface{}{"restart": open, "unclear": unclear}
	if status != checks.StatusOK {
		// One lasting incident, whichever apps it names at the moment.
		details["evidenceKind"] = checkID
	}
	return checks.Result{CheckID: checkID, Status: status, Message: message, Details: details, Timestamp: time.Now()}
}
