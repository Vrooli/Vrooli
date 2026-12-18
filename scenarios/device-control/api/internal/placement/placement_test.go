package placement

import "testing"

func localNode(os HostOS, present ...SubstrateKind) Node {
	return Node{ID: "local", OS: os, Kind: LocalNode, Present: present, Reachable: true}
}

func fleetNode(id string, os HostOS, reachable bool, present ...SubstrateKind) Node {
	return Node{ID: id, OS: os, Kind: FleetNode, Present: present, Reachable: reachable}
}

func TestResolveLocalCandidateWins(t *testing.T) {
	inv := Inventory{Nodes: []Node{localNode(MacOS, Native, MacOSHost)}}
	verdict := Resolve(ForSubstrates(MacOSHost), inv)
	if verdict.Status != StatusAvailable {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, StatusAvailable, verdict.Gap)
	}
	if len(verdict.Candidates) != 1 {
		t.Fatalf("candidates = %d, want 1", len(verdict.Candidates))
	}
	c := verdict.Candidates[0]
	if c.Transport != "local" || c.Consent != "" {
		t.Fatalf("local candidate = %+v, want local transport and no consent", c)
	}
	if c.Evidence != ReleaseGrade {
		t.Fatalf("evidence = %q, want %q", c.Evidence, ReleaseGrade)
	}
}

// The headline case: an iOS simulator requirement on a Linux host is not
// terminal when the fleet has a reachable macOS host.
func TestResolveRemoteMacOSFromLinux(t *testing.T) {
	inv := Inventory{Nodes: []Node{
		localNode(Linux, Native, LinuxKVM),
		fleetNode("mac-mini", MacOS, true, MacOSHost),
	}}
	verdict := Resolve(ForSubstrates(MacOSHost), inv)
	if verdict.Status != StatusRemote {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, StatusRemote, verdict.Gap)
	}
	if len(verdict.Candidates) != 1 {
		t.Fatalf("candidates = %d, want 1: %+v", len(verdict.Candidates), verdict.Candidates)
	}
	c := verdict.Candidates[0]
	if c.Transport != "bridge" {
		t.Fatalf("transport = %q, want bridge", c.Transport)
	}
	if c.NodeID != "mac-mini" {
		t.Fatalf("node = %q, want mac-mini", c.NodeID)
	}
	if c.Consent == "" {
		t.Fatal("a remote candidate must carry a consent step, not imply it")
	}
}

func TestResolveUnsupportedWithoutRemote(t *testing.T) {
	inv := Inventory{Nodes: []Node{localNode(Linux, Native, LinuxKVM)}}
	verdict := Resolve(ForSubstrates(MacOSHost), inv)
	if verdict.Status != StatusUnsupported {
		t.Fatalf("status = %q, want %q", verdict.Status, StatusUnsupported)
	}
	if len(verdict.Candidates) != 0 {
		t.Fatalf("candidates = %+v, want none", verdict.Candidates)
	}
	if verdict.Gap == "" {
		t.Fatal("an unsupported verdict must name the gap")
	}
}

func TestResolveUnavailableWhenNodeUnreachable(t *testing.T) {
	inv := Inventory{Nodes: []Node{
		localNode(Linux, Native, LinuxKVM),
		fleetNode("mac-mini", MacOS, false, MacOSHost),
	}}
	verdict := Resolve(ForSubstrates(MacOSHost), inv)
	if verdict.Status != StatusUnavailable {
		t.Fatalf("status = %q, want %q (gap %q)", verdict.Status, StatusUnavailable, verdict.Gap)
	}
	if len(verdict.Candidates) != 0 {
		t.Fatalf("an unreachable node must not produce a candidate: %+v", verdict.Candidates)
	}
}

func TestResolveLocalOnlyExcludesRemote(t *testing.T) {
	inv := Inventory{Nodes: []Node{
		localNode(Linux, Native, LinuxKVM),
		fleetNode("mac-mini", MacOS, true, MacOSHost),
	}}
	req := ForSubstrates(MacOSHost)
	req.LocalOnly = true
	verdict := Resolve(req, inv)
	if verdict.Status != StatusUnsupported {
		t.Fatalf("status = %q, want %q", verdict.Status, StatusUnsupported)
	}
}

func TestResolveLegacyHostList(t *testing.T) {
	req := FromHosts("darwin")
	if len(req.Hosts) != 1 || req.Hosts[0] != MacOS {
		t.Fatalf("FromHosts(darwin).Hosts = %+v, want [macos]", req.Hosts)
	}
	onMac := Resolve(req, Inventory{Nodes: []Node{localNode(MacOS, Native)}})
	if onMac.Status != StatusAvailable {
		t.Fatalf("macOS status = %q, want available", onMac.Status)
	}
	onLinux := Resolve(req, Inventory{Nodes: []Node{localNode(Linux, Native)}})
	if onLinux.Status != StatusUnsupported {
		t.Fatalf("linux status = %q, want unsupported", onLinux.Status)
	}
}

func TestEvidenceIsNeverUpgraded(t *testing.T) {
	inv := Inventory{Nodes: []Node{localNode(Linux, Native, WindowsGuest)}}
	strict := ForSubstrates(WindowsGuest)
	strict.MinEvidence = ReleaseGrade
	verdict := Resolve(strict, inv)
	if len(verdict.Candidates) != 1 {
		t.Fatalf("candidates = %+v, want one", verdict.Candidates)
	}
	if !verdict.Candidates[0].Degraded {
		t.Fatal("Wine producing release-grade must be flagged degraded")
	}
	if verdict.Candidates[0].Evidence != Advisory {
		t.Fatalf("evidence = %q, want %q", verdict.Candidates[0].Evidence, Advisory)
	}
	relaxed := ForSubstrates(WindowsGuest)
	relaxed.MinEvidence = Advisory
	if Resolve(relaxed, inv).Candidates[0].Degraded {
		t.Fatal("advisory requirement should not be degraded by an advisory substrate")
	}
}

func TestResolveOrdersLocalFirstThenPreference(t *testing.T) {
	inv := Inventory{Nodes: []Node{
		fleetNode("tower", Windows, true, WindowsWHPX),
		localNode(Linux, Native, AndroidContainer, LinuxKVM),
	}}
	verdict := Resolve(ForSubstrates(LinuxKVM, AndroidContainer), inv)
	if verdict.Status != StatusAvailable {
		t.Fatalf("status = %q, want available", verdict.Status)
	}
	// Local-first, then catalogue preference: LinuxKVM ranks before AndroidContainer.
	if verdict.Candidates[0].Transport != "local" || verdict.Candidates[0].Substrate != LinuxKVM {
		t.Fatalf("first candidate = %+v, want local LinuxKVM", verdict.Candidates[0])
	}
	if verdict.Candidates[1].Transport != "local" || verdict.Candidates[1].Substrate != AndroidContainer {
		t.Fatalf("second candidate = %+v, want local AndroidContainer", verdict.Candidates[1])
	}
}

func TestAtLeast(t *testing.T) {
	cases := []struct {
		produced, required EvidenceClass
		want               bool
	}{
		{ReleaseGrade, ReleaseGrade, true},
		{AdvisoryOCR, ReleaseGrade, false},
		{Advisory, "", true},
		{"unrated", ReleaseGrade, false},
		{ReleaseGrade, Advisory, true},
	}
	for _, c := range cases {
		if got := AtLeast(c.produced, c.required); got != c.want {
			t.Errorf("AtLeast(%q, %q) = %v, want %v", c.produced, c.required, got, c.want)
		}
	}
}

func TestHostOSFromGOOS(t *testing.T) {
	cases := map[string]HostOS{"linux": Linux, "darwin": MacOS, "windows": Windows, "plan9": ""}
	for in, want := range cases {
		if got := HostOSFromGOOS(in); got != want {
			t.Errorf("HostOSFromGOOS(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestLookupAndPreferenceUnknownSortsLast(t *testing.T) {
	if _, ok := Lookup(MacOSHost); !ok {
		t.Fatal("MacOSHost must be catalogued")
	}
	if _, ok := Lookup("not-a-substrate"); ok {
		t.Fatal("unknown substrate must not resolve")
	}
	unknown := Preference("not-a-substrate")
	known := Preference(Native)
	if unknown <= known {
		t.Fatalf("unknown preference %d must sort after known %d", unknown, known)
	}
}

func TestRequirementForPrefersSubstrates(t *testing.T) {
	substrates := RequirementFor([]string{"macos-host"}, []string{"darwin"})
	if len(substrates.Substrates) != 1 || substrates.Substrates[0] != MacOSHost {
		t.Fatalf("substrates = %+v, want [macos-host]", substrates.Substrates)
	}
	if len(substrates.Hosts) != 0 {
		t.Fatalf("hosts = %+v, want none when a substrate is declared", substrates.Hosts)
	}
	hosts := RequirementFor(nil, []string{"darwin", "linux"})
	if len(hosts.Hosts) != 2 || hosts.Hosts[0] != MacOS {
		t.Fatalf("hosts = %+v, want [macos linux]", hosts.Hosts)
	}
	if blank := RequirementFor([]string{"  "}, []string{"linux"}); len(blank.Substrates) != 0 || len(blank.Hosts) != 1 {
		t.Fatalf("blank substrates should fall back to hosts: %+v", blank)
	}
}

func TestParseNodes(t *testing.T) {
	if nodes, err := ParseNodes("  "); err != nil || nodes != nil {
		t.Fatalf("blank nodes = %+v, %v; want none, nil", nodes, err)
	}
	nodes, err := ParseNodes(`[{"id":"mac-mini","os":"macos","substrates":["macos-host"],"reachable":true}]`)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(nodes) != 1 || nodes[0].Kind != FleetNode {
		t.Fatalf("nodes = %+v, want one fleet node", nodes)
	}
	if _, err := ParseNodes(`[{"os":"macos"}]`); err == nil {
		t.Fatal("a node without an id must fail the parse")
	}
	if _, err := ParseNodes(`not json`); err == nil {
		t.Fatal("malformed JSON must fail")
	}
}
