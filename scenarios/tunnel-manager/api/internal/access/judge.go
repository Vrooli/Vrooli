package access

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Judge says what the setup does with one host. It is pure.
//
// Access lets the most specific application decide and inherits nothing from a
// broader one, so an application for exactly this name overrides the wildcard
// however weak it is. That is why the deciding application is looked up first
// and only then judged.
func Judge(host string, account Account) SetupSignal {
	host = normalHost(host)
	whole, partial := account.matches(host)
	signal, best := account.rootPolicy(whole)
	signal.checkPaths(host, account, partial, best)
	sort.SliceStable(signal.OpenPaths, func(i, j int) bool { return signal.OpenPaths[i].Path < signal.OpenPaths[j].Path })
	signal.Doubtful = sortedUnique(signal.Doubtful)

	if len(signal.OpenPaths) > 0 && signal.State != Open {
		first := signal.OpenPaths[0]
		signal.State = Open
		signal.Detail = fmt.Sprintf("%s is open: the Access application %q (%s) %s.",
			first.Path, first.Application.Name, first.Application.Address, first.Reason)
		if more := len(signal.OpenPaths) - 1; more > 0 {
			signal.Detail += fmt.Sprintf(" %d more like it.", more)
		}
	}
	return signal
}

func (account Account) matches(host string) ([]match, []match) {
	var whole, partial []match
	for _, app := range account.Applications {
		if protectsNothing(app.Type) {
			continue
		}
		for _, address := range app.Addresses {
			p := parsePattern(address)
			if !p.matches(host) {
				continue
			}
			m := match{app: app, pattern: p}
			if p.whole() {
				whole = append(whole, m)
			} else {
				partial = append(partial, m)
			}
		}
	}

	return whole, partial
}

// A tie is resolved conservatively in favor of the least restrictive rule.
func (account Account) rootPolicy(whole []match) (SetupSignal, int) {
	signal := SetupSignal{State: Open, Unasked: true, Detail: "No Access application covers this address, so nothing asks for the sign-in."}
	deciding := mostSpecific(whole)
	best := -1
	var held grip
	for i, m := range deciding {
		best = m.pattern.specificity()
		grip := gripOf(m.app, account.Groups)
		if i > 0 && !grip.looser(held) {
			continue
		}
		held = grip
		applied := m.applied(account.Groups)
		signal.State, signal.Unasked, signal.Application = grip.state, grip.unasked, &applied
		signal.Detail = fmt.Sprintf("The Access application %q (%s) %s.", m.app.Name, m.pattern.raw, grip.words)
	}

	signal.Whole = signal.State

	return signal, best
}

func (signal *SetupSignal) checkPaths(host string, account Account, partial []match, best int) {
	for _, m := range partial {
		if isPublicPath(m.pattern.path) {
			continue
		}
		grip := gripOf(m.app, account.Groups)
		if grip.state == Asks {
			continue
		}
		signal.addPath(m, m.pattern.path, grip, best, account.Groups)
	}
	for _, app := range account.Applications {
		if protectsNothing(app.Type) {
			continue
		}
		for _, o := range app.Overrides {
			p := parsePattern(o.Address)
			if !p.matches(host) || isPublicPath(o.Path) {
				continue
			}
			signal.addPath(match{app: app, pattern: p}, o.Path, grip{Open, "makes this path public", true}, best, account.Groups)
		}
	}
}

// Precedence says how closely an application names a whole host: 0 when it
// doesn't stand in front of it, and more the closer it is. Access lets the
// closest one decide.
func Precedence(app Application, host string) int {
	best := 0
	if protectsNothing(app.Type) {
		return best
	}
	for _, address := range app.Addresses {
		if p := parsePattern(address); p.whole() && p.matches(normalHost(host)) {
			// The bare name goes before the name with "/*", which some write
			// beside it for the same door.
			rank := 2 * p.specificity()
			if p.path == "" {
				rank++
			}
			best = max(best, rank)
		}
	}
	return best
}

// mayBeClosed says whether what opens a path to everyone may be acted on: "/"
// itself, or a path that an application for exactly this name opens. A single
// path opened for all names at once, on the wildcard, is only told: closing
// every address over one webhook would be the larger harm.
func (s SetupSignal) mayBeClosed(path string) bool {
	if s.Whole == Open && s.Unasked {
		return true
	}
	for _, p := range s.OpenPaths {
		if p.Application.Own && p.Unasked && covers(p.Path, path) {
			return true
		}
	}
	return false
}

// unasked says whether anything of the address other than /public is open
// without signing in.
func (s SetupSignal) unasked() bool {
	return s.Whole == Open && s.Unasked || slices.ContainsFunc(s.OpenPaths, func(p OpenPath) bool { return p.Unasked })
}

// addPath records what m does with a path. When the deciding application names
// the host more exactly than m does, Cloudflare doesn't document which of the
// two wins, so the path is left for the request from outside.
func (s *SetupSignal) addPath(m match, path string, g grip, decidingSpecificity int, groups map[string]Policy) {
	if m.pattern.specificity() < decidingSpecificity {
		s.Doubtful = append(s.Doubtful, path)
		return
	}
	if g.state == Open {
		s.OpenPaths = append(s.OpenPaths, OpenPath{Path: path, Application: m.applied(groups), Reason: g.words, Unasked: g.unasked})
		return
	}
	s.Doubtful = append(s.Doubtful, path)
	if worse(g.state, s.State) {
		s.State = g.state
		s.Detail = fmt.Sprintf("%s has the Access application %q (%s) of its own, which %s.", path, m.app.Name, m.pattern.raw, g.words)
	}
}

// grip is how firmly an application holds the door, with the words for it.
type grip struct {
	state State
	words string
	// unasked says that an open door doesn't even ask for a sign-in.
	unasked bool
}

// looser says whether g lets more in than h.
func (g grip) looser(h grip) bool {
	return worse(g.state, h.state) || g.state == h.state && g.unasked && !h.unasked
}

// gripOf judges an application by its loosest policy.
func gripOf(app Application, groups map[string]Policy) grip {
	if !judgedByPolicies(app.Type) {
		return grip{state: NotKnown, words: fmt.Sprintf("is of the kind %q, which can't be judged from here", app.Type)}
	}
	if !app.PoliciesRead {
		return grip{state: NotKnown, words: "didn't tell its policies"}
	}
	loosest := grip{state: Asks, words: "asks for the sign-in"}
	for _, p := range app.Policies {
		if g := gripOfPolicy(p, groups); g.looser(loosest) {
			loosest = g
		}
	}
	return loosest
}

func gripOfPolicy(p Policy, groups map[string]Policy) grip {
	fine := grip{state: Asks}
	unclear := grip{state: NotKnown, words: fmt.Sprintf("has a policy that can't be judged from here (%q)", p.Name)}
	who := reachOf(p, groups, 0)
	switch p.Decision {
	case "deny":
		return fine
	case "allow":
		// This decision always asks for a sign-in. Whom it lets in after that
		// is another question, so a group that can't be read leaves no doubt
		// about the asking.
		if who == everybody {
			return grip{state: Open, words: fmt.Sprintf("lets in everyone who signs in, whoever they are (policy %q)", p.Name)}
		}
		return fine
	case "bypass", "non_identity":
		switch who {
		case everybody:
			return grip{state: Open, words: fmt.Sprintf("lets everyone in without signing in (policy %q)", p.Name), unasked: true}
		case unclearWho:
			return unclear
		case byPlace:
			return grip{state: OpenToSome, words: fmt.Sprintf("lets some in without signing in, by their network, country or device (policy %q)", p.Name)}
		}
		return fine
	}
	return unclear
}

// reach is whom a policy matches, from the narrowest to the widest.
type reach int

const (
	// byProof matches only who shows something: a sign-in, a token, a
	// certificate.
	byProof reach = iota
	// byPlace matches who comes from a network or country or with a device,
	// without showing anything.
	byPlace
	// unclearWho could match anybody.
	unclearWho
	everybody
)

// reachOf looks at whom a policy or a group matches. One of the included rules
// is enough to match, so the widest counts; every required one has to match
// too, so the narrowest counts. Exclusions are left out: everyone but a few is
// still everyone.
func reachOf(p Policy, groups map[string]Policy, depth int) reach {
	who := byProof
	for _, r := range p.Include {
		who = max(who, reachOfRule(r, groups, depth))
	}
	for _, r := range p.Require {
		who = min(who, reachOfRule(r, groups, depth))
	}
	return who
}

func reachOfRule(r Rule, groups map[string]Policy, depth int) reach {
	switch r.Kind {
	case "everyone":
		return everybody
	case "group":
		// Groups may hold groups; the depth ends a circle.
		if group, read := groups[r.Value]; read && depth < maxGroupDepth {
			return reachOf(group, groups, depth+1)
		}
		return unclearWho
	}
	kind, known := ruleKinds[r.Kind]
	if !known {
		return unclearWho
	}
	return kind.reach
}

const maxGroupDepth = 8

// protectsNothing names the kinds of application that carry an address without
// standing in front of it: a bookmark is only a link.
func protectsNothing(kind string) bool {
	switch kind {
	case "bookmark", "saas", "app_launcher", "warp", "biso", "dash_sso", "infrastructure", "proxy_endpoint":
		return true
	}
	return false
}

func judgedByPolicies(kind string) bool {
	switch kind {
	case "self_hosted", "ssh", "vnc", "rdp", "mcp", "mcp_portal":
		return true
	}
	return false
}

func worse(a, b State) bool {
	order := map[State]int{Asks: 0, NotKnown: 1, OpenToSome: 2, Open: 3}
	return order[a] > order[b]
}

type match struct {
	app     Application
	pattern pattern
}

func (m match) applied(groups map[string]Policy) AppliedApplication {
	return AppliedApplication{
		ID: m.app.ID, Name: m.app.Name, Address: m.pattern.raw,
		Own:      !strings.Contains(m.pattern.host, "*"),
		Policies: inWords(m.app, groups),
	}
}

func mostSpecific(ms []match) []match {
	var out []match
	best := -1
	for _, m := range ms {
		switch s := m.pattern.specificity(); {
		case s > best:
			best, out = s, []match{m}
		case s == best:
			out = append(out, m)
		}
	}
	return out
}

// pattern is an address as Access writes it: a hostname and an optional path,
// each with "*" as a wildcard. A path without one includes everything below.
type pattern struct {
	raw, host, path string
}

func parsePattern(raw string) pattern {
	value := strings.TrimSpace(raw)
	if i := strings.Index(value, "://"); i >= 0 {
		value = value[i+3:]
	}
	host, path := value, ""
	if i := strings.Index(value, "/"); i >= 0 {
		host, path = value[:i], value[i:]
	}
	return pattern{raw: value, host: normalHost(host), path: path}
}

func (p pattern) whole() bool { return wholePath(p.path) }

// covers says whether an address pattern's path, or an override's, takes in a
// path. Only an address without a wildcard includes what lies below it.
func covers(pattern, path string) bool {
	if wholePath(pattern) || pattern == path || strings.HasPrefix(path, strings.TrimSuffix(pattern, "/")+"/") {
		return true
	}
	before, after, wild := strings.Cut(pattern, "*")
	return wild && len(path) >= len(before)+len(after) && strings.HasPrefix(path, before) && strings.HasSuffix(path, after)
}

func wholePath(path string) bool { return path == "" || path == "/" || path == "/*" }

// matches compares label by label, because "*" never reaches across a dot.
func (p pattern) matches(host string) bool {
	want, have := strings.Split(p.host, "."), strings.Split(host, ".")
	if p.host == "" || len(want) != len(have) {
		return false
	}
	for i, w := range want {
		before, after, wild := strings.Cut(w, "*")
		if !wild {
			if w != have[i] {
				return false
			}
			continue
		}
		if len(have[i]) < len(before)+len(after) || !strings.HasPrefix(have[i], before) || !strings.HasSuffix(have[i], after) {
			return false
		}
	}
	return true
}

// specificity ranks patterns that match the same host: an exact name first,
// then the wildcard that spells out more of it.
func (p pattern) specificity() int {
	if !strings.Contains(p.host, "*") {
		return 1 << 20
	}
	return len(p.host) - strings.Count(p.host, "*")
}

func normalHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if i := strings.LastIndex(host, ":"); i >= 0 {
		host = host[:i]
	}
	return strings.TrimSuffix(host, ".")
}

// isPublicPath accepts /public and what lies below it, but not a neighbour
// such as /publications.
func isPublicPath(path string) bool {
	return path == PublicPath || strings.HasPrefix(path, PublicPath+"/")
}

func sortedUnique(in []string) []string {
	sort.Strings(in)
	out := in[:0]
	for i, v := range in {
		if i == 0 || v != in[i-1] {
			out = append(out, v)
		}
	}
	return out
}
