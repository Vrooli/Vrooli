package hygiene

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/vrooli/api-core/demand"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tidinessprovider"
)

const (
	gitPorcelainRecordMinLength = 4
	// statusUntracked is the gitStatuses class for a file git neither tracks
	// nor ignores.
	statusUntracked = "untracked"
)

type Service struct {
	Root                      string
	Home                      string
	PlanReconciler            PlanReconciler
	DependencyFreshnessRunner DependencyFreshnessRunner
	StructureProvider         Provider
	PathAuthorityProvider     Provider
	TidinessProvider          Provider
	DemandClient              demand.LeaseClient
}

func (s Service) Run(req Request) (Report, error) {
	return s.RunContext(context.Background(), req)
}

// RunContext runs hygiene under the caller's operation deadline or cancellation.
func (s Service) RunContext(ctx context.Context, req Request) (Report, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	root := filepath.Clean(strings.TrimSpace(s.Root))
	if root == "" || root == "." {
		return Report{}, fmt.Errorf("repo root is required")
	}
	req = normalizeHygieneRequest(req)
	report := Report{Root: root, Success: true}
	providers := s.providersForRequest(root, req)
	registry := NewRegistry(providers...)
	if err := runHygieneProviders(ctx, req, registry, &report); err != nil {
		return Report{}, err
	}
	report.finish(req.FailOn)
	return report, nil
}

func normalizeHygieneRequest(req Request) Request {
	if req.FailOn == "" {
		req.FailOn = SeverityError
	}
	if req.IncludeContract || req.IncludePlans || req.IncludeDrift || req.IncludeFreshness || req.IncludeTidiness {
		return req
	}
	req.IncludeContract = true
	req.IncludePlans = true
	req.IncludeDrift = true
	req.IncludeFreshness = true
	req.IncludeTidiness = true
	return req
}

func (s Service) providersForRequest(root string, req Request) []Provider {
	providers := make([]Provider, 0, 7)
	statusSnapshot := &gitStatusSnapshot{root: root}
	if req.IncludeContract {
		providers = append(providers, s.structureProvider(), s.layoutProvider(statusSnapshot), s.pathAuthorityProvider(root))
	}
	if req.IncludeTidiness {
		providers = append(providers, s.tidinessProvider())
	}
	if req.IncludePlans {
		providers = append(providers, s.planProvider(statusSnapshot))
	}
	if req.IncludeDrift {
		providers = append(providers, s.sdaFreshnessProvider())
	}
	if req.IncludeFreshness {
		providers = append(providers, testFreshnessProvider{root: root})
	}
	return providers
}

func runHygieneProviders(ctx context.Context, req Request, registry Registry, report *Report) error {
	if req.FixSafe {
		// Safe fixes may change files other providers inspect, so retain the
		// ordered execution path while repairs are enabled.
		return registry.Run(ctx, req, report)
	}
	return registry.RunConcurrent(ctx, req, report)
}

func (s Service) pathAuthorityProvider(root string) Provider {
	if s.PathAuthorityProvider != nil {
		return s.PathAuthorityProvider
	}
	return pathAuthorityProvider{root: root}
}

func (s Service) planProvider(snapshot *gitStatusSnapshot) Provider {
	return plansProvider{root: s.Root, reconciler: s.PlanReconciler, statusSnapshot: snapshot, demandClient: s.DemandClient}
}

func (s Service) sdaFreshnessProvider() Provider {
	return sdaFreshnessProvider{root: s.Root, runner: s.DependencyFreshnessRunner}
}

func (s Service) tidinessProvider() Provider {
	if s.TidinessProvider != nil {
		return s.TidinessProvider
	}
	client := tidinessprovider.NewDefault()
	if s.DemandClient != nil {
		client.Demand = s.DemandClient
	}
	return tidinessProvider{root: s.Root, client: client}
}

func contractFinding(name, message string) Finding {
	return Finding{
		Severity:   SeverityError,
		Code:       "repo_contract_" + name,
		Message:    message,
		Locations:  extractLocations(message),
		Fixability: FixabilityManual,
		NextActions: []Action{{
			Code:    "inspect_repo_contract_check",
			Message: "Inspect the failing repository contract check and rerun hygiene after correcting it.",
			Command: "vrooli contract validate --json",
		}},
	}
}

var locationPattern = regexp.MustCompile(`[A-Za-z0-9_./-]+:\d+`)

func extractLocations(message string) []string {
	matches := locationPattern.FindAllString(message, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	locations := make([]string, 0, len(matches))
	for _, match := range matches {
		if seen[match] {
			continue
		}
		seen[match] = true
		locations = append(locations, match)
	}
	return locations
}

func DetectPlanCandidates(root string) ([]PlanCandidate, error) {
	statuses, err := gitStatuses(root)
	if err != nil {
		return nil, err
	}
	return detectPlanCandidates(root, statuses), nil
}

func detectPlanCandidates(root string, statuses map[string]string) []PlanCandidate {
	var candidates []PlanCandidate
	for rel, status := range statuses {
		if !isPlanCandidatePath(rel) {
			continue
		}
		if isAllowedPlanPath(rel) {
			continue
		}
		candidates = append(candidates, PlanCandidate{Path: rel, Status: status, Reason: "plan-like file in scratch or plan source location"})
	}
	return candidates
}

// gitStatusSnapshot lazily captures one consistent working-tree view shared by
// all checks in a hygiene run that classify changed files.
type gitStatusSnapshot struct {
	root     string
	once     sync.Once
	statuses map[string]string
	err      error
}

func (s *gitStatusSnapshot) entries(ctx context.Context) (map[string]string, error) {
	if s == nil {
		return nil, fmt.Errorf("git status snapshot is not configured")
	}
	s.once.Do(func() { s.statuses, s.err = gitStatusesContext(ctx, s.root) })
	return s.statuses, s.err
}

func gitStatuses(root string) (map[string]string, error) {
	return gitStatusesContext(context.Background(), root)
}

func gitStatusesContext(ctx context.Context, root string) (map[string]string, error) {
	cmd := shell.NewCommandContext(ctx, "git", "status", "--porcelain=v1", "--untracked-files=all", "--no-renames", "-z")
	cmd.Dir = root
	data, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("read repository status: %w", err)
	}
	statuses := make(map[string]string)
	for _, record := range strings.Split(string(data), "\x00") {
		if len(record) < gitPorcelainRecordMinLength {
			continue
		}
		status := strings.TrimSpace(record[:2])
		path := record[3:]
		class := "modified"
		if status == "??" {
			class = statusUntracked
		} else if strings.Contains(status, "D") {
			class = "deleted"
		}
		statuses[filepath.ToSlash(path)] = class
	}
	return statuses, nil
}

func isPlanCandidatePath(rel string) bool {
	rel = filepath.ToSlash(rel)
	if !strings.EqualFold(filepath.Ext(rel), ".md") {
		return false
	}
	for _, root := range planCandidateRoots {
		if strings.HasPrefix(rel, root) {
			return true
		}
	}
	return strings.HasPrefix(rel, "scenarios/") && strings.Contains(rel, "/docs/plans/")
}

// artifactResidueExtensions are file types that are machine output rather than
// authored prose. Inside a documentation tree a file with one of these
// extensions was generated by a run, not written by anyone.
var artifactResidueExtensions = map[string]struct{}{
	".csv": {}, ".html": {}, ".json": {}, ".log": {},
	".out": {}, ".png": {}, ".tsv": {}, ".txt": {},
}

// artifactResidueDirs name the directories plan execution creates to hold
// captures. The docs-tree test in isArtifactResiduePath has to come first:
// outside a docs tree these same names are routinely real source, because Go
// packages and generated protobuf namespaces are also called "evidence".
var artifactResidueDirs = map[string]struct{}{
	"captures": {}, "evidence": {}, "phases": {}, "reports": {},
}

// artifactResidueRoots are repository-root directories that only ever hold
// generated captures, so anything untracked beneath them is residue whatever
// its file type.
var artifactResidueRoots = []string{".artifacts/", "coverage/", "evidence/"}

var planCandidateRoots = []string{
	"docs/plans/", "plans/", "docs/scratch/", "scratch/", ".claude/", ".codex/",
}

// DetectArtifactResidue reports untracked, unignored files that look like
// generated run evidence parked in a source tree. These are invisible to every
// other gate: no manifest lists them, no ignore rule covers them, and no Go
// code constructs their paths, so nothing else in the repository can see them.
func DetectArtifactResidue(root string) ([]string, error) {
	statuses, err := gitStatuses(root)
	if err != nil {
		return nil, err
	}
	return detectArtifactResidue(root, statuses), nil
}

func detectArtifactResidue(root string, statuses map[string]string) []string {
	var residue []string
	docs := make(map[string]map[string]bool)
	for rel, status := range statuses {
		if status != statusUntracked {
			continue
		}
		if isArtifactResiduePath(rel) && !declaredDoc(root, filepath.ToSlash(rel), docs) {
			residue = append(residue, filepath.ToSlash(rel))
		}
	}
	sort.Strings(residue)
	return residue
}

func isArtifactResiduePath(rel string) bool {
	rel = filepath.ToSlash(rel)
	for _, prefix := range artifactResidueRoots {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	if !isInsideDocsTree(rel) {
		return false
	}
	if _, ok := artifactResidueExtensions[strings.ToLower(filepath.Ext(rel))]; ok {
		return true
	}
	// A capture directory inside a docs tree makes even a .md file residue:
	// docs/reports/ and docs/**/evidence/ hold per-phase write-ups that no
	// manifest registers.
	for _, segment := range strings.Split(filepath.ToSlash(filepath.Dir(rel)), "/") {
		if _, ok := artifactResidueDirs[segment]; ok {
			return true
		}
		if strings.HasPrefix(segment, "phase") {
			return true
		}
	}
	return false
}

func isInsideDocsTree(rel string) bool {
	return strings.HasPrefix(rel, "docs/") || strings.Contains(rel, "/docs/")
}

func isAllowedPlanPath(rel string) bool {
	rel = filepath.ToSlash(rel)
	if strings.Contains(rel, "/backlog/") && strings.HasSuffix(rel, "/plan.md") {
		return true
	}
	if strings.Contains(rel, "/backlog/") && strings.HasSuffix(rel, "/conclusion.md") {
		return true
	}
	if strings.Contains(rel, "/pricing") || strings.Contains(rel, "/product") {
		return true
	}
	return false
}

func (r *Report) addCheck(name string, passed bool, severity Severity, message string) {
	r.Checks = append(r.Checks, Check{Name: name, Passed: passed, Severity: severity, Message: message})
}

func (r *Report) addFinding(finding Finding) {
	r.Findings = append(r.Findings, finding)
}

func (r *Report) finish(failOn Severity) {
	for _, finding := range r.Findings {
		switch finding.Severity {
		case SeverityError:
			r.BlockingFailures++
		case SeverityWarning:
			r.Warnings++
		}
	}
	r.Success = true
	switch failOn {
	case SeverityWarning:
		r.Success = r.BlockingFailures == 0 && r.Warnings == 0
	case SeverityError, "":
		r.Success = r.BlockingFailures == 0
	default:
		r.Success = r.BlockingFailures == 0
	}
}
