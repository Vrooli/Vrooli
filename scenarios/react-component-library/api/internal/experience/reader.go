// Package experience projects declarative component contracts and their latest
// Experience Manager evidence for the RCL API. It is deliberately server-side:
// the browser never calls Experience Manager directly.
package experience

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	contractv1 "github.com/vrooli/vrooli/packages/proto/gen/go/experience-manager/v1/contract"
	contractconnect "github.com/vrooli/vrooli/packages/proto/gen/go/experience-manager/v1/contract/contract_v1connect"
)

type Component struct {
	ID        string
	LibraryID string
	Slug      string
	Version   string
}

type (
	State struct{ ID, ExampleName, Description string }
	Claim struct {
		ID, Type, Statement, Tier string
		States                    []string
		Elements                  []string
		Params                    map[string]any
	}
)

type Evidence struct {
	ClaimID, ClaimType, Verdict, StateID, ExampleName, CaptureRef, CheckedAt, Message, Viewport string
	// Route is the preview route the capture visited. For bundle captures
	// CaptureRef is an artifact address that carries no version, so the route
	// is the fallback record of what source was captured.
	Route string
	// CapturedVersion is the library version the capture ran against, read from
	// CaptureRef or, failing that, Route. It is empty when neither records one.
	CapturedVersion               string
	ViewportWidth, ViewportHeight int
	Measurement                   *contractv1.ClaimMeasurement
}

// CapturedOn reports whether the capture ran against exactly this version. A
// capture that records no version describes unknown source and never matches.
func (e Evidence) CapturedOn(version string) bool {
	return version != "" && e.CapturedVersion == version
}

type Snapshot struct {
	ComponentID, LibraryID, Version, ContractID, Title, Purpose string
	States                                                      []State
	Claims                                                      []Claim
	Evidence                                                    []Evidence
	EvidenceStatus, EvidenceMessage                             string
}

type Reader interface {
	Get(context.Context, Component) (Snapshot, error)
}

type reader struct {
	repoRoot     string
	resolver     *discovery.Resolver
	client       *http.Client
	listEvidence func(context.Context, string) ([]Evidence, error)
}

func NewReader(repoRoot string) Reader {
	return &reader{repoRoot: repoRoot, resolver: discovery.NewResolver(discovery.ResolverConfig{}), client: &http.Client{Timeout: 10 * time.Second}}
}

func (r *reader) Get(ctx context.Context, component Component) (Snapshot, error) {
	component.Version = strings.TrimSpace(component.Version)
	contractID := kebabID(component.Slug)
	if contractID == "" {
		contractID = kebabID(strings.TrimPrefix(component.LibraryID, "react-component-library:"))
	}
	out := Snapshot{ComponentID: component.ID, LibraryID: component.LibraryID, Version: component.Version, ContractID: contractID, EvidenceStatus: "unavailable"}
	data, err := r.readContract(component)
	if err != nil {
		if os.IsNotExist(err) {
			out.EvidenceStatus = "not-configured"
			out.EvidenceMessage = "This component does not yet have an experience contract."
			return out, nil
		}
		return Snapshot{}, fmt.Errorf("read component experience contract: %w", err)
	}
	var doc struct {
		Component struct {
			ID      string `json:"id"`
			Title   string `json:"title"`
			Purpose string `json:"purpose"`
		} `json:"component"`
		States []struct {
			ID          string `json:"id"`
			Example     string `json:"example"`
			Description string `json:"description"`
		} `json:"states"`
		Claims []struct {
			ID        string         `json:"id"`
			Type      string         `json:"type"`
			Statement string         `json:"statement"`
			Tier      string         `json:"tier"`
			States    []string       `json:"states"`
			Elements  []string       `json:"elements"`
			Params    map[string]any `json:"params"`
		} `json:"claims"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Snapshot{}, fmt.Errorf("decode component experience contract: %w", err)
	}
	out.ContractID, out.Title, out.Purpose = doc.Component.ID, doc.Component.Title, doc.Component.Purpose
	for _, state := range doc.States {
		out.States = append(out.States, State{ID: state.ID, ExampleName: state.Example, Description: state.Description})
	}
	for _, claim := range doc.Claims {
		out.Claims = append(out.Claims, Claim{ID: claim.ID, Type: claim.Type, Statement: claim.Statement, Tier: claim.Tier, States: append([]string(nil), claim.States...), Elements: append([]string(nil), claim.Elements...), Params: claim.Params})
	}
	evidence, err := r.evidence(ctx, out.ContractID)
	if err != nil {
		out.EvidenceMessage = "Experience Manager could not return evidence; declared behavior is shown without a live verdict."
		return out, nil
	}
	out.Evidence = normalizeEvidence(evidence, out.Claims, component.Version)
	coverage := assessCoverage(out.States, out.Evidence, component.Version)
	out.EvidenceStatus = coverage.status
	out.EvidenceMessage = evidenceMessage(coverage, component.Version, out.Evidence, r.statesWithoutStory(component, out.States))
	return out, nil
}

// coverage is what the evidence says about the declared states of one version.
type coverage struct {
	status string
	// failing lists the declared states a capture of this version failed or
	// warned on, in contract order.
	failing []string
	// unversioned is true when there is evidence but none of it records the
	// version it ran against, so none of it can be tied to any version.
	unversioned bool
}

// assessCoverage derives the one evidence status the workbench can trust. It
// is derived from declared states, not from the transport: a reachable
// Experience Manager with failing or skipped captures is not "available"
// coverage.
//
// A state is covered only when a capture of the requested version passed it
// and no capture of that version failed or warned on it: one passing claim
// does not outweigh a failing one. A capture on another version, or on no
// recorded version, describes different or unknown source: it is "stale" when
// that is all there is, and never counted.
func assessCoverage(states []State, evidence []Evidence, version string) coverage {
	if len(states) == 0 {
		return coverage{status: "unmeasured"}
	}
	type outcome struct{ passed, defective bool }
	current := make(map[string]outcome, len(evidence))
	otherVersion, anyVersion := false, false
	for _, row := range evidence {
		if row.CapturedVersion != "" {
			anyVersion = true
		}
		if row.StateID == "" {
			continue
		}
		switch verdict := Verdict(row.Verdict); {
		case row.CapturedOn(version):
			seen := current[row.StateID]
			seen.passed = seen.passed || verdict == "pass"
			seen.defective = seen.defective || verdict == "fail" || verdict == "warn"
			current[row.StateID] = seen
		case verdict == "pass" && row.CapturedVersion != "":
			otherVersion = true
		}
	}
	out := coverage{unversioned: len(evidence) > 0 && !anyVersion}
	covered := 0
	for _, state := range states {
		seen := current[state.ID]
		switch {
		case seen.defective:
			out.failing = append(out.failing, state.ID)
		case seen.passed:
			covered++
		}
	}
	switch {
	case covered == len(states):
		out.status = "covered"
	case covered > 0:
		out.status = "partial"
	case otherVersion:
		out.status = "stale"
	default:
		out.status = "unmeasured"
	}
	return out
}

// evidenceMessage explains the status in one sentence the workbench can show:
// what keeps evidence from counting (another version, no recorded version,
// failing states), which contract states have no story in this version,
// otherwise the newest capture's own message.
func evidenceMessage(c coverage, version string, evidence []Evidence, withoutStory []string) string {
	var parts []string
	if c.status == "stale" {
		parts = append(parts, fmt.Sprintf("Experience Manager last passed this component on %s, not %s; capture it again for this version.", newestOtherVersion(evidence, version), version))
	}
	if c.unversioned {
		parts = append(parts, fmt.Sprintf("Experience Manager's captures do not record which version they ran against, so none can be counted for %s; capture it again.", version))
	}
	if len(c.failing) > 0 {
		parts = append(parts, fmt.Sprintf("Captures of %s failed or warned on: %s.", version, strings.Join(c.failing, ", ")))
	}
	if len(withoutStory) > 0 {
		parts = append(parts, fmt.Sprintf("Contract states without a matching story in %s: %s.", version, strings.Join(withoutStory, ", ")))
	}
	if len(parts) == 0 {
		if len(evidence) == 0 {
			return "No reconciliation capture has been recorded yet."
		}
		return firstEvidenceMessage(evidence)
	}
	return strings.Join(parts, " ")
}

// newestOtherVersion names the version of the newest passing capture that is
// not the requested one. Evidence arrives newest first.
func newestOtherVersion(evidence []Evidence, version string) string {
	for _, row := range evidence {
		if Verdict(row.Verdict) == "pass" && row.CapturedVersion != "" && row.CapturedVersion != version {
			return row.CapturedVersion
		}
	}
	return "another version"
}

// statesWithoutStory lists contract states whose example is not a story in the
// requested version's story.json. Such a state cannot be captured for this
// version no matter how often capture runs, so it must be named, not folded
// into a coverage count. A version without a readable story.json is not
// checked: the contract is still the claim, and the story gate owns that file.
func (r *reader) statesWithoutStory(component Component, states []State) []string {
	stories, ok := r.storyIDs(component)
	if !ok {
		return nil
	}
	var missing []string
	for _, state := range states {
		example := state.ExampleName
		if example == "" {
			example = state.ID
		}
		if !stories[example] {
			missing = append(missing, state.ID)
		}
	}
	return missing
}

func firstEvidenceMessage(evidence []Evidence) string {
	for _, row := range evidence {
		if strings.TrimSpace(row.Message) != "" {
			return strings.TrimSpace(row.Message)
		}
	}
	return ""
}

// assetName is the library folder and contract name for a component.
func assetName(component Component) string {
	name := strings.TrimSpace(component.Slug)
	if name == "" {
		name = strings.TrimPrefix(strings.TrimSpace(component.LibraryID), "react-component-library:")
	}
	return name
}

// readContract reads the scenario-level experience declaration, which is the
// only authority for a component's claims. A version folder carries no
// contract of its own: an immutable release cannot be the source of a claim
// that must keep changing as the component's states do.
func (r *reader) readContract(component Component) ([]byte, error) {
	name := assetName(component)
	if name == "" {
		return nil, os.ErrNotExist
	}
	return os.ReadFile(filepath.Join(r.repoRoot, "scenarios", "react-component-library", "experience", "components", kebabID(name)+".json"))
}

// storyIDs reads the ids of the stories in the requested version of the
// component, whichever library tier (components, hooks, ...) holds it.
func (r *reader) storyIDs(component Component) (map[string]bool, bool) {
	name, version := assetName(component), strings.TrimSpace(component.Version)
	if name == "" || version == "" {
		return nil, false
	}
	pattern := filepath.Join(r.repoRoot, "scenarios", "react-component-library", "library", "*", filepath.Clean(name), "versions", filepath.Clean(version), "story.json")
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) != 1 {
		return nil, false
	}
	data, err := os.ReadFile(matches[0])
	if err != nil {
		return nil, false
	}
	var doc struct {
		Stories []struct {
			ID string `json:"id"`
		} `json:"stories"`
	}
	if json.Unmarshal(data, &doc) != nil {
		return nil, false
	}
	ids := make(map[string]bool, len(doc.Stories))
	for _, story := range doc.Stories {
		ids[story.ID] = true
	}
	return ids, true
}

// Verdict is the RCL display vocabulary. Experience Manager records evidence
// as passed/failed/skipped, while the workbench and the component test reports
// use pass/fail/warn/unmeasured. One projection, one vocabulary.
func Verdict(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "pass", "passed", "ok", "success":
		return "pass"
	case "warn", "warned", "warning":
		return "warn"
	case "fail", "failed", "error":
		return "fail"
	default:
		return "unmeasured"
	}
}

// normalizeEvidence reduces a component's raw capture rows to one verdict per
// declared claim and state, newest capture first. A capture of the requested
// version always supersedes one of another version, however recent: the newest
// capture of different source is not the newest evidence for this version.
//
// Experience Manager returns every viewport, every floor claim and every
// historical sweep for a component. The contract is the authority for which
// claims belong to the component, and a workbench row can only show one verdict
// per claim. Keeping the raw stream made a skipped capture look like state
// coverage and repeated the same verdict dozens of times.
func normalizeEvidence(raw []Evidence, claims []Claim, version string) []Evidence {
	declared := make(map[string]map[string]struct{}, len(claims))
	for _, claim := range claims {
		states := make(map[string]struct{}, len(claim.States))
		for _, state := range claim.States {
			states[state] = struct{}{}
		}
		declared[claim.ID] = states
	}
	type key struct{ claim, state string }
	latest := make(map[key]Evidence, len(raw))
	order := make([]key, 0, len(raw))
	for _, row := range raw {
		row.CapturedVersion = capturedVersion(row.CaptureRef, row.Route)
		if len(declared) > 0 {
			states, ok := declared[row.ClaimID]
			if !ok {
				continue
			}
			// An empty state applies to the claim as a whole; a named state
			// must be one the contract declares. Older sweeps can carry a
			// renamed state that no longer belongs to this contract.
			if row.StateID != "" {
				if _, ok := states[row.StateID]; !ok && len(states) > 0 {
					continue
				}
			}
		}
		k := key{row.ClaimID, row.StateID}
		previous, seen := latest[k]
		if !seen {
			order = append(order, k)
			latest[k] = row
			continue
		}
		if newerEvidence(row, previous, version) {
			latest[k] = row
		}
	}
	out := make([]Evidence, 0, len(order))
	for _, k := range order {
		out = append(out, latest[k])
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].CheckedAt > out[j].CheckedAt
	})
	for i := range out {
		out[i].Verdict = Verdict(out[i].Verdict)
	}
	return out
}

func newerEvidence(next, previous Evidence, version string) bool {
	if onVersion := next.CapturedOn(version); onVersion != previous.CapturedOn(version) {
		return onVersion
	}
	if next.CheckedAt != previous.CheckedAt {
		return next.CheckedAt > previous.CheckedAt
	}
	return verdictStrength(next.Verdict) > verdictStrength(previous.Verdict)
}

// capturedVersion reads the library version a capture ran against. The
// capture reference carries it as a query on the visited URL
// (`scenario=react-component-library,path=/preview/<id>/harness.html?story=x&version=1.3.0`);
// bundle captures replace that reference with an artifact address, so the
// preview route the capture visited is the fallback. "" when neither names one.
func capturedVersion(captureRef, route string) string {
	for _, source := range []string{captureRef, route} {
		if _, query, found := strings.Cut(source, "?"); found {
			if version := strings.TrimSpace(urlValues(query).Get("version")); version != "" {
				return version
			}
		}
	}
	return ""
}

func urlValues(query string) url.Values {
	values, _ := url.ParseQuery(query)
	return values
}

func verdictStrength(raw string) int {
	switch Verdict(raw) {
	case "fail":
		return 3
	case "warn":
		return 2
	case "pass":
		return 1
	default:
		return 0
	}
}

func (r *reader) evidence(ctx context.Context, componentID string) ([]Evidence, error) {
	if r.listEvidence != nil {
		return r.listEvidence(ctx, componentID)
	}
	base, err := r.resolver.ResolveScenarioURLDefault(ctx, "experience-manager")
	if err != nil {
		return nil, err
	}
	client := contractconnect.NewStudioSessionServiceClient(r.client, base)
	response, err := client.ListEvidence(ctx, connect.NewRequest(&contractv1.ListEvidenceRequest{Scenario: "react-component-library", Component: componentID, Limit: 500}))
	if err != nil {
		return nil, err
	}
	out := make([]Evidence, 0, len(response.Msg.GetEvidence()))
	for _, item := range response.Msg.GetEvidence() {
		out = append(out, Evidence{ClaimID: item.GetClaim(), ClaimType: item.GetClaimType(), Verdict: item.GetVerdict(), StateID: item.GetState(), ExampleName: item.GetExampleName(), CaptureRef: item.GetCaptureRef(), Route: item.GetRoute(), CheckedAt: item.GetCheckedAt(), Message: item.GetMessage(), Viewport: item.GetViewport(), ViewportWidth: int(item.GetViewportWidth()), ViewportHeight: int(item.GetViewportHeight()), Measurement: item.GetMeasurement()})
	}
	return out, nil
}

func kebabID(in string) string {
	var out []rune
	for i, r := range strings.TrimSpace(in) {
		if unicode.IsUpper(r) && i > 0 {
			out = append(out, '-')
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, unicode.ToLower(r))
		}
	}
	return strings.Trim(string(out), "-")
}
