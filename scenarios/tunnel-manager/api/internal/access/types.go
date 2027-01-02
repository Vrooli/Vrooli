// Package access answers one question about every address Tunnel Manager
// publishes: does it ask a stranger to sign in, on every path except /public?
//
// Two independent signals answer it. The setup is what the Cloudflare Access
// applications and their policies say (judge.go, read by cloudflare.go). The
// other is what a request from outside gets when it carries no proof of
// identity (stranger.go, outside.go). An address asks only when both say so.
// That it is open to everyone is proven only when both say that too: a rule for
// one network or one device looks open from this computer and isn't open to
// the world.
//
// The package imports no other domain. What it needs from them comes in
// through Addresses and Setup.
package access

import (
	"context"
	"encoding/json"
	"time"
)

// State answers whether something asks a stranger to sign in.
type State string

const (
	// Asks: a stranger is led to the sign-in of our own team.
	Asks State = "asks"
	// Open to everyone: a stranger gets in, or everyone who signs in does.
	Open State = "open"
	// OpenToSome: some get in without signing in, by their network, country or
	// device, or for a reason the setup doesn't show.
	OpenToSome State = "open_to_some"
	// NotKnown: it could not be established. Never a reason to change anything.
	NotKnown State = "not_known"
)

// PublicPath is the one path that is open on purpose. See
// docs/concepts/PUBLIC_ASSETS.md.
const PublicPath = "/public"

// Address is one hostname to look at.
type Address struct {
	Host     string
	Scenario string
	// Target is where the tunnel sends the requests on this computer.
	Target     string
	HealthPath string
	// Published is false for a route that is switched off.
	Published bool
	// InManifest is false for a hostname on the tunnel without a route.
	InManifest bool
	// Enabled is the route's own switch, as a person set it.
	Enabled bool
	// OnTunnel says that the tunnel serves the address right now.
	OnTunnel bool
	// PublicOpen says that /public should answer strangers here.
	PublicOpen bool
}

// Addresses lists every address on the tunnel and in the manifest.
type Addresses interface {
	Addresses(ctx context.Context) ([]Address, error)
}

// Rule is one condition of a policy: its kind as Cloudflare names it, and what
// it names. For the kind "group" that is the group's ID.
type Rule struct {
	Kind  string
	Value string
}

// Policy is one policy of an application, or one Access group.
type Policy struct {
	Name     string
	Decision string
	Include  []Rule
	Require  []Rule
	Exclude  []Rule
}

// Override makes a path of one of the application's addresses public.
type Override struct {
	Address string
	Path    string
}

// Application is one Access application, as far as it decides who gets in.
type Application struct {
	ID        string
	Name      string
	Type      string
	Addresses []string
	Overrides []Override
	Policies  []Policy
	// PoliciesRead is false when Cloudflare didn't say what the policies are.
	PoliciesRead bool
	// Raw is the application as Cloudflare gave it, to be kept and put back.
	Raw json.RawMessage
}

// Account is everything in the Cloudflare account that decides who gets in.
type Account struct {
	Applications []Application
	// Groups holds the conditions of each Access group by its ID. Nil when no
	// policy uses a group or the groups could not be read.
	Groups map[string]Policy
	// Remark says once for the whole account what of it can't be read. It is
	// about who may pass after signing in, never about whether an address asks.
	Remark string
}

// Setup reads the account. Both calls only read.
type Setup interface {
	Account(ctx context.Context) (Account, error)
	// TeamOrigin is the origin of the team's sign-in, e.g.
	// "https://example.cloudflareaccess.com".
	TeamOrigin(ctx context.Context) (string, error)
}

// AppliedApplication names an application and the pattern through which it
// applies to a host. Own is true when that pattern names exactly this host.
type AppliedApplication struct {
	ID      string
	Name    string
	Address string
	Own     bool
	// Policies are its policies in plain words.
	Policies []string
}

// OpenPath is a path an application opens to strangers.
type OpenPath struct {
	Path        string
	Application AppliedApplication
	Reason      string
	// Unasked is as in SetupSignal.
	Unasked bool
}

// SetupSignal is the verdict of the setup on one host.
type SetupSignal struct {
	State  State
	Detail string
	// Whole is the state of "/" by itself, whatever single paths do.
	Whole State
	// Unasked says that what is open at "/" is open without signing in at all.
	// A rule that lets in everyone who signs in is open too, but no stranger
	// gets past it.
	Unasked bool
	// Application decides about "/". Nil when none covers it.
	Application *AppliedApplication
	OpenPaths   []OpenPath
	// Doubtful are paths where the setup alone doesn't settle which of two
	// applications decides. A request from outside does.
	Doubtful []string
}

// Check is one request from outside, and what it was compared with.
type Check struct {
	Path   string
	State  State
	Detail string
	// Status and Ray are the HTTP status and Cloudflare's identifier of the
	// answer.
	Status int
	Ray    string
	// LocalStatus is what the app on this computer answered to the same
	// request; 0 when it wasn't asked or didn't answer.
	LocalStatus int
	// SameAsLocal says that the outside got the app's own answer.
	SameAsLocal bool
}

// Proof shows whether requests came from outside like anybody's.
type Proof struct {
	Resolver string
	Address  string
	Warp     string
	Gateway  string
	// Missing says why the requests don't count as a stranger's. Empty when
	// they do.
	Missing string
}

// OutsideSignal is the verdict from outside on one host.
type OutsideSignal struct {
	State  State
	Checks []Check
	Proof  Proof
}

// Finding is the verdict on one address.
type Finding struct {
	Address Address
	State   State
	Detail  string
	// Proven says that the setup and a stranger both found it open to
	// everyone. Only such a finding may be acted on.
	Proven bool
	Setup  SetupSignal
	// Outside is nil for an address that isn't published.
	Outside *OutsideSignal
	// Public is the answer of /public, where it should be open. Nil elsewhere.
	Public *Check
	// Declared is set when a person declared the address public.
	Declared *Declaration
	// Closed is set while the address is taken off the tunnel.
	Closed *Closure
}

// Report is one look at all addresses.
type Report struct {
	CheckedAt time.Time
	Findings  []Finding
	// Remark is the account's.
	Remark string
}

// Counts are the number of published addresses per state, and the number of
// switched-off routes that would be open if they were switched on.
type Counts struct {
	Asks, Open, OpenToSome, NotKnown, WouldBeOpen int
}

// Counts adds up the report.
func (r Report) Counts() Counts {
	var c Counts
	for _, f := range r.Findings {
		switch {
		case !f.Address.Published:
			if f.State == Open {
				c.WouldBeOpen++
			}
		case f.State == Asks:
			c.Asks++
		case f.State == Open:
			c.Open++
		case f.State == OpenToSome:
			c.OpenToSome++
		default:
			c.NotKnown++
		}
	}
	return c
}
