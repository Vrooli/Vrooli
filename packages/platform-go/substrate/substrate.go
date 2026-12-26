// Package substrate is the single canonical model of where a device or guest
// operation can run and what would have to exist there for it to run.
//
// It is the one source of truth for execution substrates: the kinds that exist,
// the catalogue that describes each kind (host requirements, hypervisor need,
// licence, cost, evidence class and declared preference order), the live probe
// that reports what the current machine actually offers, the machine profile
// that launch decisions read, and the pure resolver that turns a declared
// requirement plus an inventory of machines into an ordered plan.
//
// Three things are deliberately kept apart, because conflating them is what
// produced a per-OS matrix of constants before:
//
//   - Requirement — what an adapter declares it needs (declarative data).
//   - Inventory — the machines the operator may place work on, each with the
//     substrates a live probe found present (a fact, not an inference).
//   - Plan — the resolver's ordered verdict, local first, with explicit gaps
//     and consent.
//
// Two invariants are load-bearing and must not be relaxed:
//
//   - No implicit substitution. Resolve never returns a candidate the caller
//     did not declare acceptable, and it never silently prefers a remote node
//     over an unavailable local one. Each candidate carries its transport and
//     any consent it requires, so the caller can see the plan and approve it.
//   - No evidence upgrade. A substrate can only produce the evidence class it
//     is rated for. A Wine, emulated or OCR substrate is not release-grade,
//     and Resolve reports the weaker class rather than the one a caller hoped
//     for.
//
// The resolver imports nothing from the control plane or the strategy
// contract: probing a host produces the facts (Detect, Machine), and the
// decision is a pure function of those facts. That is what makes "the best
// substrate for this machine" a lookup instead of a constant.
package substrate

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// HostOS is a machine operating system. It is the host seam, not the device
// operating system a target runs.
type HostOS string

const (
	Linux   HostOS = "linux"
	MacOS   HostOS = "macos"
	Windows HostOS = "windows"
)

// HostOSFromGOOS maps a runtime.GOOS value onto the host set. An unknown value
// returns the empty HostOS so a caller can treat it as undetermined rather
// than guessing.
func HostOSFromGOOS(goos string) HostOS {
	switch strings.ToLower(strings.TrimSpace(goos)) {
	case "linux":
		return Linux
	case "darwin", "macos":
		return MacOS
	case "windows":
		return Windows
	default:
		return ""
	}
}

// SubstrateKind names a class of execution substrate: the thing that actually
// runs a device runtime. A strategy needs at least one; a machine offers a set.
//
// These string values are the wire vocabulary shared with the Bridge agent
// heartbeat (capability id "substrate") and with the operator-declared node
// JSON. They are stable identifiers; do not rename a value without a migration.
type SubstrateKind string

const (
	// Native runs the adapter in-process on the machine's own operating system.
	Native SubstrateKind = "host-native"
	// LinuxKVM runs Android guests on Linux through KVM.
	LinuxKVM SubstrateKind = "linux-kvm"
	// WindowsWHPX runs Android guests on Windows through Hyper-V/WHPX.
	WindowsWHPX SubstrateKind = "windows-whpx"
	// MacOSHVF runs guests on macOS through Hypervisor.framework.
	MacOSHVF SubstrateKind = "macos-hvf"
	// MacOSHost is a native macOS toolchain host: Xcode, CoreSimulator,
	// devicectl and WebDriverAgent. It is the only legitimate local host for
	// the iOS Simulator.
	MacOSHost SubstrateKind = "macos-host"
	// WindowsGuest runs Windows binaries on a non-Windows host through a
	// compatibility layer such as Wine or Proton.
	WindowsGuest SubstrateKind = "wine"
	// ForeignOSVM runs a complete foreign operating system under a system
	// emulator. A macOS guest reaches the iOS Simulator, subject to the
	// licence recorded on the substrate.
	ForeignOSVM SubstrateKind = "foreign-os-vm"
	// AndroidContainer runs Android natively against a Linux kernel without a
	// full virtual machine.
	AndroidContainer SubstrateKind = "android-container"
	// CloudFleet is a rented device farm reached over the network.
	CloudFleet SubstrateKind = "cloud-device-farm"
)

// CapabilityID is the Bridge capability id under which substrate observations
// ride the node heartbeat. The control plane projects a node's ready
// observations of this capability into that node's present substrates.
const CapabilityID = "substrate"

// EvidenceClass rates what a result produced on a substrate can prove. The
// values mirror the strategy contract's declaration so a consumer can compare
// them without a translation table.
type EvidenceClass string

const (
	ReleaseGrade     EvidenceClass = "release-grade"
	StructuralOnly   EvidenceClass = "structural-only"
	TransportFixture EvidenceClass = "transport-fixture"
	ExternalREST     EvidenceClass = "external-rest"
	Fixture          EvidenceClass = "fixture"
	AdvisoryOCR      EvidenceClass = "advisory-ocr"
	Advisory         EvidenceClass = "advisory"
)

// evidenceRank orders classes from strongest to weakest. A class absent from
// the table ranks lowest, so an unrated class can never be mistaken for a
// strong one.
var evidenceRank = map[EvidenceClass]int{
	ReleaseGrade:     6,
	ExternalREST:     5,
	TransportFixture: 4,
	StructuralOnly:   3,
	Fixture:          2,
	Advisory:         1,
	AdvisoryOCR:      0,
}

// AtLeast reports whether produced is at least as strong as required. An
// unrated class never satisfies a rated requirement.
func AtLeast(produced, required EvidenceClass) bool {
	if required == "" {
		return true
	}
	rank, ok := evidenceRank[produced]
	if !ok {
		return false
	}
	return rank >= evidenceRank[required]
}

// Weaker returns the lower-rated of two evidence classes. An unrated class is
// weaker than every rated one, so an unknown producer never outranks a known
// one. It is the mechanism that keeps a result from inheriting more evidence
// than either its substrate or its adapter can prove.
func Weaker(a, b EvidenceClass) EvidenceClass {
	rankA, okA := evidenceRank[a]
	rankB, okB := evidenceRank[b]
	switch {
	case !okA || !okB:
		// An unrated operand is the weaker one; if both are unrated, prefer a
		// deterministically so the result is stable.
		if !okA {
			return a
		}
		return b
	case rankA <= rankB:
		return a
	default:
		return b
	}
}

// LicenseClass records the binding terms that govern a substrate. Licensing,
// not performance, is usually what decides whether a substrate is usable at
// all, so it is a first-class field rather than a footnote.
type LicenseClass string

const (
	LicensePermissive  LicenseClass = "permissive"
	LicenseVendorTerms LicenseClass = "vendor-terms"
	// LicenseVendorEULA marks terms that restrict the substrate to specific
	// hardware, as Apple's licence does for macOS virtualisation.
	LicenseVendorEULA LicenseClass = "vendor-eula"
	LicenseOperator   LicenseClass = "operator-owned"
	LicenseNone       LicenseClass = "none"
)

// CostClass records who pays for the substrate.
type CostClass string

const (
	CostLocal  CostClass = "local"
	CostRented CostClass = "rented"
)

// Substrate is the catalogue's description of one substrate kind. It is static
// reference data: it says what a substrate is, what it needs, and what it can
// honestly prove. Whether a machine currently offers it is a live fact and
// belongs on a Node, never here.
type Substrate struct {
	Kind           SubstrateKind   `json:"kind"`
	Label          string          `json:"label"`
	Hosts          []HostOS        `json:"hosts,omitempty"`    // host operating systems that can provide it
	Requires       []SubstrateKind `json:"requires,omitempty"` // other substrates that must also be present
	Virtualization bool            `json:"virtualization,omitempty"`
	License        LicenseClass    `json:"license"`
	Cost           CostClass       `json:"cost"`
	Evidence       EvidenceClass   `json:"evidence"` // strongest evidence a result may carry
	// Inevitable marks a substrate an operating system provides without a
	// probe: the native host everywhere, and the macOS toolchain host on
	// macOS. Every other substrate needs a live probe (D-002), so it is never
	// inferred from the OS name alone.
	Inevitable bool `json:"inevitable,omitempty"`
}

// supportsHost reports whether a host operating system can provide the
// substrate. An unqualified substrate (no Hosts) is host-agnostic.
func (s Substrate) supportsHost(os HostOS) bool {
	if len(s.Hosts) == 0 {
		return true
	}
	for _, h := range s.Hosts {
		if h == os {
			return true
		}
	}
	return false
}

// catalogue is the data-driven substrate table. Ordering is the declared
// preference order when several substrates satisfy one requirement: earlier
// entries are more native and favoured over later ones.
var catalogue = []Substrate{
	{Kind: Native, Label: "Host-native operation", Hosts: []HostOS{Linux, MacOS, Windows}, License: LicenseOperator, Cost: CostLocal, Evidence: ReleaseGrade, Inevitable: true},
	{Kind: MacOSHost, Label: "macOS toolchain host (Xcode/CoreSimulator)", Hosts: []HostOS{MacOS}, License: LicenseVendorTerms, Cost: CostLocal, Evidence: ReleaseGrade, Inevitable: true},
	{Kind: LinuxKVM, Label: "Linux KVM Android guest", Hosts: []HostOS{Linux}, Virtualization: true, License: LicensePermissive, Cost: CostLocal, Evidence: ReleaseGrade},
	{Kind: WindowsWHPX, Label: "Windows WHPX Android guest", Hosts: []HostOS{Windows}, Virtualization: true, License: LicensePermissive, Cost: CostLocal, Evidence: ReleaseGrade},
	{Kind: MacOSHVF, Label: "macOS Hypervisor.framework guest", Hosts: []HostOS{MacOS}, Virtualization: true, License: LicenseVendorTerms, Cost: CostLocal, Evidence: ReleaseGrade},
	{Kind: AndroidContainer, Label: "Linux-native Android container", Hosts: []HostOS{Linux}, License: LicensePermissive, Cost: CostLocal, Evidence: ReleaseGrade},
	{Kind: WindowsGuest, Label: "Wine/Proton Windows runtime", Hosts: []HostOS{Linux}, License: LicenseVendorTerms, Cost: CostLocal, Evidence: Advisory},
	{Kind: ForeignOSVM, Label: "Emulated foreign operating system", Hosts: []HostOS{Linux, Windows, MacOS}, Virtualization: true, License: LicenseVendorEULA, Cost: CostLocal, Evidence: Advisory},
	{Kind: CloudFleet, Label: "Rented cloud device farm", Hosts: []HostOS{Linux, MacOS, Windows}, License: LicenseVendorTerms, Cost: CostRented, Evidence: ReleaseGrade},
}

// Catalogue returns the static substrate table in declared preference order.
func Catalogue() []Substrate { return append([]Substrate(nil), catalogue...) }

// Lookup returns the catalogue entry for a substrate kind.
func Lookup(kind SubstrateKind) (Substrate, bool) {
	for _, s := range catalogue {
		if s.Kind == kind {
			return s, true
		}
	}
	return Substrate{}, false
}

// Preference returns the declared order of a substrate kind, or the length of
// the catalogue when it is unknown. Unknown kinds sort last.
func Preference(kind SubstrateKind) int {
	for i, s := range catalogue {
		if s.Kind == kind {
			return i
		}
	}
	return len(catalogue)
}

// InevitableFor returns the substrates an operating system provides without a
// probe: the native host everywhere it is catalogued, plus the macOS toolchain
// host on macOS. It is derived from the catalogue so the OS-to-substrate
// knowledge lives in exactly one place. A hypervisor, container or compatibility
// layer is never inferred here; those still require a live probe (D-002).
func InevitableFor(os HostOS) []SubstrateKind {
	kinds := make([]SubstrateKind, 0, 2)
	for _, s := range catalogue {
		if s.Inevitable && s.supportsHost(os) {
			kinds = append(kinds, s.Kind)
		}
	}
	return kinds
}

// Requirement is what an adapter needs before it can run anywhere. It is
// declarative data, not a probe result: the adapter states it, the inventory
// answers it.
type Requirement struct {
	// Substrates are the acceptable substrate kinds, in no required order.
	// An empty list means the adapter has no substrate constraint and only the
	// native substrate is considered.
	Substrates []SubstrateKind
	// MinEvidence is the weakest evidence class the caller will accept. An
	// empty value accepts whatever the substrate can prove.
	MinEvidence EvidenceClass
	// AdapterEvidence is the evidence class the adapter itself claims
	// (Declaration.EvidenceClass). A candidate's effective evidence is the
	// weaker of this and the substrate's rating, so a result never claims more
	// than either can prove. Empty means no adapter constraint.
	AdapterEvidence EvidenceClass
	// AnyTransport, when false, restricts the plan to candidates that need no
	// remote reach. It defaults to allowing every transport; a caller that
	// must stay local sets LocalOnly.
	LocalOnly bool
}

func (r Requirement) acceptable() []SubstrateKind {
	if len(r.Substrates) > 0 {
		return append([]SubstrateKind(nil), r.Substrates...)
	}
	return []SubstrateKind{Native}
}

// NodeKind describes how a machine is reached.
type NodeKind string

const (
	// LocalNode is the machine running this process.
	LocalNode NodeKind = "local"
	// FleetNode is a trusted Vrooli node reached through the bridge.
	FleetNode NodeKind = "fleet"
	// CloudNode is a rented instance.
	CloudNode NodeKind = "cloud"
)

// Node is one machine the operator may place work on, with the substrates it
// currently offers. Present is a live observation, not a capability claim.
type Node struct {
	Name      string          `json:"name,omitempty"`
	ID        string          `json:"id"`
	OS        HostOS          `json:"os"`
	Kind      NodeKind        `json:"kind"`
	Present   []SubstrateKind `json:"substrates"`
	Reachable bool            `json:"reachable"`
}

func (n Node) has(kind SubstrateKind) bool {
	for _, s := range n.Present {
		if s == kind {
			return true
		}
	}
	return false
}

// hasAll reports whether the node presents every listed substrate. An empty
// list is trivially satisfied.
func (n Node) hasAll(kinds []SubstrateKind) bool {
	for _, kind := range kinds {
		if !n.has(kind) {
			return false
		}
	}
	return true
}

// Inventory is every machine that may be considered.
type Inventory struct {
	Nodes []Node
}

// Local returns the local node, if the inventory has one.
func (inv Inventory) Local() (Node, bool) {
	for _, n := range inv.Nodes {
		if n.Kind == LocalNode {
			return n, true
		}
	}
	return Node{}, false
}

// Candidate is one ordered way to satisfy a requirement. It is a proposal, not
// a dispatch: a remote or rented candidate carries the consent a caller must
// obtain before using it.
type Candidate struct {
	NodeID    string        `json:"node_id"`
	NodeOS    HostOS        `json:"node_os"`
	Substrate SubstrateKind `json:"substrate"`
	Transport string        `json:"transport"` // "local", "bridge" or "cloud"
	License   LicenseClass  `json:"license,omitempty"`
	Cost      CostClass     `json:"cost,omitempty"`
	Evidence  EvidenceClass `json:"evidence,omitempty"`
	// Degraded marks a candidate whose substrate cannot reach the requirement's
	// minimum evidence class. The candidate is still offered, truthfully rated.
	Degraded bool `json:"degraded,omitempty"`
	// Consent names the approval a caller must obtain before dispatch, or "".
	Consent string `json:"consent,omitempty"`
}

// Status is the honest verdict of a resolution.
type Status string

const (
	// StatusAvailable means a local candidate satisfies the requirement.
	StatusAvailable Status = "available"
	// StatusRemote means only a reachable remote or rented candidate does, and
	// dispatch requires reach and, for cloud, cost consent.
	StatusRemote Status = "remote"
	// StatusUnavailable means a machine that could satisfy the requirement is
	// known but not currently reachable. A prerequisite is missing, not absent.
	StatusUnavailable Status = "unavailable"
	// StatusUnsupported means no known machine can satisfy the requirement. It
	// is terminal for the current inventory.
	StatusUnsupported Status = "unsupported"
)

// Verdict is the resolution result. Candidates are ordered local-first and,
// within a machine class, by substrate preference.
type Verdict struct {
	Status     Status      `json:"status"`
	Candidates []Candidate `json:"candidates,omitempty"`
	// Gap explains the status when it is not available: what is required, and
	// what the closest machine is missing.
	Gap string `json:"gap,omitempty"`
}

// Resolve turns a requirement and an inventory into an ordered plan. It never
// invents a candidate and never hides a requirement it could not meet.
func Resolve(req Requirement, inv Inventory) Verdict {
	acceptable := req.acceptable()
	type scored struct {
		candidate Candidate
		rank      int
		nodeOrder int
	}
	scored_ := make([]scored, 0, len(inv.Nodes))
	var sawUnreachable bool
	var sawAnyNode bool

	for nodeIndex, node := range inv.Nodes {
		sawAnyNode = true
		for _, kind := range acceptable {
			sub, known := Lookup(kind)
			if !known {
				continue
			}
			if !node.has(kind) {
				continue
			}
			// The catalogue, not the caller, decides which host operating
			// systems can provide a substrate. A node that reports a substrate
			// its OS cannot host is not a candidate.
			if !sub.supportsHost(node.OS) {
				continue
			}
			// A substrate that depends on another must find it present too.
			if !node.hasAll(sub.Requires) {
				continue
			}
			if req.LocalOnly && node.Kind != LocalNode {
				continue
			}
			if !node.Reachable && node.Kind != LocalNode {
				sawUnreachable = true
				continue
			}
			evidence := sub.Evidence
			if req.AdapterEvidence != "" {
				// A candidate proves no more than the weaker of its substrate
				// and its adapter. A Wine substrate hosting a release-grade
				// adapter, or a release-grade host running an OCR-only adapter,
				// both report the honest, weaker class.
				evidence = Weaker(evidence, req.AdapterEvidence)
			}
			candidate := Candidate{
				NodeID:    node.ID,
				NodeOS:    node.OS,
				Substrate: kind,
				Transport: transportFor(node.Kind),
				License:   sub.License,
				Cost:      sub.Cost,
				Evidence:  evidence,
				Degraded:  !AtLeast(evidence, req.MinEvidence),
				Consent:   consentFor(node.Kind),
			}
			scored_ = append(scored_, scored{candidate: candidate, rank: Preference(kind), nodeOrder: nodeIndex})
		}
	}

	sort.SliceStable(scored_, func(i, j int) bool {
		li, lj := scored_[i].candidate.Transport == "local", scored_[j].candidate.Transport == "local"
		if li != lj {
			return li
		}
		if scored_[i].rank != scored_[j].rank {
			return scored_[i].rank < scored_[j].rank
		}
		return scored_[i].nodeOrder < scored_[j].nodeOrder
	})

	candidates := make([]Candidate, 0, len(scored_))
	for _, s := range scored_ {
		candidates = append(candidates, s.candidate)
	}

	verdict := Verdict{Candidates: candidates}
	switch {
	case len(candidates) > 0 && candidates[0].Transport == "local":
		verdict.Status = StatusAvailable
	case len(candidates) > 0:
		verdict.Status = StatusRemote
	case sawUnreachable:
		verdict.Status = StatusUnavailable
		verdict.Gap = gapReason(acceptable, req, "a machine that can satisfy the requirement is known but is not reachable")
	case sawAnyNode:
		verdict.Status = StatusUnsupported
		verdict.Gap = gapReason(acceptable, req, "no known machine offers the required substrate")
	default:
		verdict.Status = StatusUnsupported
		verdict.Gap = gapReason(acceptable, req, "no machine in the inventory can host the requirement")
	}
	return verdict
}

func transportFor(kind NodeKind) string {
	switch kind {
	case LocalNode:
		return "local"
	case CloudNode:
		return "cloud"
	default:
		return "bridge"
	}
}

func consentFor(kind NodeKind) string {
	switch kind {
	case FleetNode:
		return "select a trusted node to run remotely"
	case CloudNode:
		return "approve rented compute and its cost"
	default:
		return ""
	}
}

func gapReason(acceptable []SubstrateKind, req Requirement, tail string) string {
	parts := make([]string, 0, len(acceptable))
	for _, kind := range acceptable {
		if sub, ok := Lookup(kind); ok {
			parts = append(parts, sub.Label)
			continue
		}
		parts = append(parts, string(kind))
	}
	message := "requires " + strings.Join(parts, " or ")
	if req.MinEvidence != "" {
		message += fmt.Sprintf(" with at least %s evidence", req.MinEvidence)
	}
	return message + "; " + tail
}

// ForSubstrates builds a requirement from acceptable substrate kinds.
func ForSubstrates(kinds ...SubstrateKind) Requirement {
	return Requirement{Substrates: kinds}
}

// HostNode builds the local node observation from a host operating system and
// the substrates a probe found present.
func HostNode(os HostOS, present ...SubstrateKind) Node {
	return Node{ID: "local", OS: os, Kind: LocalNode, Present: present, Reachable: true}
}

// RequirementFor derives a requirement from an adapter's declared substrate
// list. A blank or absent list yields a requirement that only the native
// substrate satisfies.
func RequirementFor(substrates []string) Requirement {
	requirement := Requirement{}
	for _, kind := range substrates {
		trimmed := SubstrateKind(strings.TrimSpace(kind))
		if trimmed != "" {
			requirement.Substrates = append(requirement.Substrates, trimmed)
		}
	}
	return requirement
}

// ParseNodes decodes an operator-declared JSON array of fleet nodes. An empty
// string yields no nodes. A malformed entry fails the whole parse rather than
// dropping a node silently, because a dropped node could hide a required
// consent step.
func ParseNodes(raw string) ([]Node, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	var nodes []Node
	if err := json.Unmarshal([]byte(raw), &nodes); err != nil {
		return nil, fmt.Errorf("decode placement nodes: %w", err)
	}
	for i, node := range nodes {
		if strings.TrimSpace(node.ID) == "" {
			return nil, fmt.Errorf("placement node %d has no id", i)
		}
		if node.Kind == "" {
			nodes[i].Kind = FleetNode
		}
	}
	return nodes, nil
}
