package agentharness

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"
)

// Filesystem removal is floor policy: it is decided the same way under every
// rollout profile. The floor protects what no provider can open up (the
// filesystem root, the home and repository roots, .git) and supplies safe
// defaults. Providers such as storage-manager refine it with PathRules that
// name the locations they own.

const floorSource = "policy-floor"

// RemovalContext is the host state one removal decision reads. It is a value
// so the decision is testable and identical in and out of a hook process.
type RemovalContext struct {
	WorkingDirectory string
	Home             string
	RepoRoot         string
	// ProjectConfigDir and ScratchDir are repository-relative, from the repo
	// contract layout. Empty means the repository declares none.
	ProjectConfigDir string
	ScratchDir       string
	TempRoots        []string
	Lookup           func(string) (string, bool)
	CaseInsensitive  bool
	Rules            []PathRule
	// ApprovalCommand is the provider's command for requesting the operator's
	// approval to delete a withheld path; the refusal names it with each
	// withheld path appended as --path. Empty leaves the refusal as is.
	ApprovalCommand string
	// Stat reports whether an existing target is a directory; nil skips the
	// check, treating every recursive flag as reaching a tree.
	Stat func(string) (fs.FileInfo, error)
	// ReadDir lists a folder, so a folder whose whole tree holds only
	// folders can be told apart from one that holds data; nil skips the check.
	ReadDir func(string) ([]fs.DirEntry, error)
	// Created resolves, on first need, what the session created. Nil means no
	// creation evidence: the floor and the declarations decide alone.
	Created func() CreationEvidence
}

// HostRemovalContext resolves the context from this process: the user's home,
// the repository the working directory (or VROOLI_ROOT) belongs to, and the
// operating system's temporary directories.
func HostRemovalContext(workingDirectory string) RemovalContext {
	ctx := RemovalContext{
		WorkingDirectory: workingDirectory,
		TempRoots:        hostTempRoots(),
		Lookup:           os.LookupEnv,
		CaseInsensitive:  runtime.GOOS == "windows" || runtime.GOOS == "darwin",
		Stat:             os.Lstat,
		ReadDir:          os.ReadDir,
	}
	if home, err := os.UserHomeDir(); err == nil {
		ctx.Home = home
	}
	for _, start := range []string{workingDirectory, os.Getenv("VROOLI_ROOT")} {
		if strings.TrimSpace(start) == "" {
			continue
		}
		root, err := repocontract.FindRepoRoot(start)
		if err != nil {
			continue
		}
		contract, err := repocontract.LoadDefault(root)
		if err != nil {
			continue
		}
		layout := contract.Layout()
		ctx.RepoRoot, ctx.ProjectConfigDir, ctx.ScratchDir = root, layout.ProjectConfigDir, layout.ScratchDir
		// The runtime home's own temporary folder is where agents put scratch
		// that is not under the system temporary directory, so it counts as one.
		if ctx.Home != "" {
			if runtimeHome, err := contract.RuntimeHome(ctx.Home); err == nil {
				ctx.TempRoots = append(ctx.TempRoots, filepath.Join(runtimeHome, "tmp"))
			}
		}
		break
	}
	return ctx
}

func hostTempRoots() []string {
	roots := []string{os.TempDir()}
	if runtime.GOOS != "windows" {
		roots = append(roots, "/tmp", "/var/tmp")
	}
	return roots
}

// removalTargetsFor lists what an event would delete. A shell string is
// parsed; an argument vector is read as argv, first with the tool as the
// program and then, for generic tool names such as "shell", without it.
func removalTargetsFor(event ToolEvent, env removalEnv) []RemovalTarget {
	if strings.TrimSpace(event.Shell) != "" {
		dialect := dialectPOSIX
		if event.Context != nil {
			dialect = dialectFromName(event.Context["shell_dialect"])
		}
		return parseRemovals(event.Shell, dialect, env)
	}
	if len(event.Arguments) == 0 {
		return nil
	}
	if strings.TrimSpace(event.Tool) != "" {
		if targets := parseArgvRemovals(append([]string{event.Tool}, event.Arguments...), env); len(targets) > 0 {
			return targets
		}
	}
	return parseArgvRemovals(event.Arguments, env)
}

type removalVerdict struct {
	target RemovalTarget
	path   string
	action DecisionAction
	zone   string
	reason string
	source string
	// provider is the snapshot whose rule decided; empty for the floor.
	provider string
	// vouch is set when the creation resolvers loosened this verdict.
	vouch *Vouch
}

type resolvedRule struct {
	PathRule
	root string
}

type removalZones struct {
	ctx     RemovalContext
	home    string
	repo    string
	git     string
	config  string
	scratch string
	temps   []string
	rules   []resolvedRule
	// created is the creation evidence, resolved once per decision.
	created *CreationEvidence
}

// EvaluateRemoval decides a set of removal targets. The strictest target
// decides the event; every target is reported as evidence.
func (ctx RemovalContext) EvaluateRemoval(targets []RemovalTarget) Decision {
	decision := Decision{ContractVersion: ContractVersion, Action: ActionAllow, Risk: RiskFilesystemRemoval, Reason: "the command deletes nothing", Evidence: []Evidence{}}
	if len(targets) == 0 {
		return decision
	}
	zones := ctx.zones()
	verdicts := make([]removalVerdict, 0, len(targets))
	for _, target := range targets {
		verdicts = append(verdicts, zones.classify(target))
	}
	worst := verdicts[0]
	for _, verdict := range verdicts[1:] {
		if actionRank(verdict.action) > actionRank(worst.action) ||
			(verdict.action == ActionDeny && worst.action == ActionDeny &&
				((verdict.zone == "unresolved" && !hardFloorZones[worst.zone]) ||
					(hardFloorZones[verdict.zone] && worst.zone == "unresolved"))) {
			worst = verdict
		}
	}
	decision.Action, decision.Reason = worst.action, worst.reason
	if worst.zone == "unresolved" {
		decision.EvaluatorID = floorCheckPrefix + floorName("REMOVAL_UNRESOLVED")
	}
	if worst.action != ActionAllow {
		decision.Reason += approvalClause(ctx.ApprovalCommand, verdicts)
	}
	if worst.provider != "" {
		decision.ProviderID, decision.UsedSnapshot = worst.provider, true
	}
	for _, verdict := range verdicts {
		facts := map[string]string{"verb": verdict.target.Verb, "raw": verdict.target.Raw, "zone": verdict.zone, "action": string(verdict.action), "recursive": fmt.Sprint(verdict.target.Recursive)}
		if verdict.path != "" {
			facts["path"] = verdict.path
		}
		if verdict.vouch != nil {
			facts["created_by"], facts["certainty"] = verdict.vouch.Source, verdict.vouch.Certainty.String()
		}
		decision.Evidence = append(decision.Evidence, Evidence{Code: "REMOVAL_" + strings.ToUpper(strings.ReplaceAll(verdict.zone, "-", "_")), Message: verdict.reason, Source: verdict.source, Facts: facts, Severity: actionSeverity(verdict.action)})
	}
	return decision
}

func (ctx RemovalContext) zones() *removalZones {
	z := &removalZones{ctx: ctx, home: resolveExisting(ctx.Home), repo: resolveExisting(ctx.RepoRoot)}
	if z.repo != "" {
		z.git = filepath.Join(z.repo, ".git")
		if dir := strings.TrimSpace(ctx.ProjectConfigDir); dir != "" {
			z.config = filepath.Join(z.repo, filepath.FromSlash(dir))
		}
		if dir := strings.TrimSpace(ctx.ScratchDir); dir != "" {
			z.scratch = filepath.Join(z.repo, filepath.FromSlash(dir))
		}
	}
	for _, root := range ctx.TempRoots {
		if resolved := resolveExisting(root); resolved != "" {
			z.temps = append(z.temps, resolved)
		}
	}
	for _, rule := range ctx.Rules {
		root := resolveExisting(rule.Root)
		if root == "" || !filepath.IsAbs(root) {
			continue
		}
		// A rule cannot open up what the floor protects; it can only add
		// protection there.
		if rule.Action != ActionDeny {
			if _, protected := z.hardFloor(root, false, true); protected {
				continue
			}
		}
		if strings.TrimSpace(rule.Match) != "" {
			// A declaration of generated names covers each existing child that
			// matches; the folder itself is not covered.
			children, _ := os.ReadDir(root)
			for _, child := range children {
				if ok, _ := filepath.Match(rule.Match, child.Name()); ok {
					z.rules = append(z.rules, resolvedRule{PathRule: rule, root: filepath.Join(root, child.Name())})
				}
			}
			continue
		}
		z.rules = append(z.rules, resolvedRule{PathRule: rule, root: root})
	}
	return z
}

func (z *removalZones) classify(target RemovalTarget) removalVerdict {
	verdict := removalVerdict{target: target, source: floorSource}
	if target.Unresolved != "" {
		verdict.action, verdict.zone = ActionDeny, "unresolved"
		verdict.reason = fmt.Sprintf("cannot tell what %q deletes: %s. Identify the exact targets in a separate read-only step, then re-evaluate the operation using those exact paths", target.Raw, target.Unresolved)
		return verdict
	}
	path := z.targetPath(target)
	verdict.path = path
	recursive := target.Recursive
	if recursive && !target.Glob && z.ctx.Stat != nil {
		// A recursive flag on a file still deletes only that file.
		if info, err := z.ctx.Stat(path); err == nil && !info.IsDir() {
			recursive = false
		}
	}
	subject := path
	if target.Glob {
		subject = "the contents of " + path
	}
	if floor, protected := z.hardFloor(path, target.Glob, recursive); protected {
		floor.target, floor.path = target, path
		floor.reason = subject + floor.reason
		return floor
	}
	if z.holdsNothing(path, target) {
		verdict.action, verdict.zone = ActionAllow, "empty-folder"
		verdict.reason = subject + " is a folder that holds nothing but empty folders, so deleting it loses no data"
		return verdict
	}
	if rule, ok := z.containingRule(path); ok {
		verdict.action, verdict.zone, verdict.source, verdict.provider = rule.Action, "declared", rule.Source, rule.Provider
		verdict.reason = subject + ruleClause(rule, "is inside")
		if rule.Action == ActionAllow && len(rule.Only) > 0 {
			if stray := z.strayBeyondOnly(rule, path); stray != "" {
				verdict.action = ActionAsk
				verdict.reason = fmt.Sprintf("%s is declared disposable by %s only while it holds nothing but %s, and %s is something else", subject, rule.Source, strings.Join(rule.Only, ", "), stray)
			}
		}
	} else {
		verdict.action, verdict.zone, verdict.reason = z.floorDefault(path, recursive, target.Glob)
		verdict.reason = subject + verdict.reason
	}
	if recursive {
		z.stricterNested(&verdict, path, subject)
	}
	if verdict.action != ActionAllow {
		z.loosenCreated(&verdict, target, path, recursive)
	}
	return verdict
}

// emptyTreeBudget bounds how many entries holdsNothing reads before it gives
// up and lets the ordinary rules decide.
const emptyTreeBudget = 256

// holdsNothing reports whether deleting path loses no data: path is an
// existing folder whose whole tree holds only folders (a file, link or device
// anywhere is data). Protection exists for data that cannot be recovered
// (RULES.md bright line 4), and an empty folder is recreated with mkdir.
// The hard floor is decided before this check, and a location that is
// itself a root (the home, repository, project configuration, scratch and
// temporary roots, or a declared rule's root) or contains one keeps its
// ordinary decision, because its existence may be what an owner relies on.
func (z *removalZones) holdsNothing(path string, target RemovalTarget) bool {
	if z.ctx.ReadDir == nil || z.ctx.Stat == nil || target.Glob || target.Unresolved != "" || path == "" {
		return false
	}
	roots := append([]string{z.home, z.repo, z.git, z.config, z.scratch}, z.temps...)
	for _, rule := range z.rules {
		roots = append(roots, rule.root)
	}
	for _, root := range roots {
		if z.within(root, path) {
			return false
		}
	}
	info, err := z.ctx.Stat(path)
	if err != nil || !info.IsDir() {
		return false
	}
	budget := emptyTreeBudget
	return z.onlyFolders(path, &budget)
}

func (z *removalZones) onlyFolders(dir string, budget *int) bool {
	entries, err := z.ctx.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		*budget--
		if *budget < 0 || entry.Type()&fs.ModeType != fs.ModeDir {
			return false
		}
		if !z.onlyFolders(filepath.Join(dir, entry.Name()), budget) {
			return false
		}
	}
	return true
}

// loosenCreated lets the session delete what it created. Only a floor-default
// ask or deny, or a declared ask an owner left to its confirmation, can be
// loosened, and only by the certainty its zone needs. A declared deny, the hard
// floor and anything unresolved or matched by a pattern are never loosened, and
// neither is a folder that holds a stricter declared location.
func (z *removalZones) loosenCreated(verdict *removalVerdict, target RemovalTarget, path string, recursive bool) {
	if z.ctx.Created == nil || target.Glob || target.Unresolved != "" {
		return
	}
	need := CertaintyNone
	switch verdict.zone {
	case "repository-tree", "home", "outside":
		need = NeedForFloorDefault
	case "declared":
		if verdict.action == ActionAsk {
			need = NeedForDeclaredAsk
		}
	}
	if need == CertaintyNone {
		return
	}
	if recursive {
		for _, rule := range z.rules {
			if rule.Action != ActionAllow && !z.same(rule.root, path) && z.within(rule.root, path) {
				return
			}
		}
	}
	if z.created == nil {
		evidence := z.ctx.Created()
		z.created = &evidence
	}
	vouch, ok := z.created.Vouch(CreationQuery{Path: path, Recursive: recursive})
	if !ok || vouch.Certainty < need {
		return
	}
	verdict.action, verdict.zone, verdict.source, verdict.provider = ActionAllow, "run-created", "created-by-run", ""
	verdict.reason = fmt.Sprintf("%s was created by this session (%s, %s certainty: %s)", path, vouch.Source, vouch.Certainty, vouch.Detail)
	verdict.vouch = &vouch
}

// targetPath resolves symlinks in the parent only: deleting a link removes the
// link, not what it points to. A trailing separator or a glob follows it.
func (z *removalZones) targetPath(target RemovalTarget) string {
	raw := strings.TrimSpace(target.Raw)
	if target.Glob || strings.HasSuffix(raw, "/") || strings.HasSuffix(raw, `\`) {
		return resolveExisting(target.Path)
	}
	parent := filepath.Dir(target.Path)
	if parent == target.Path {
		return target.Path
	}
	return filepath.Join(resolveExisting(parent), filepath.Base(target.Path))
}

// hardFloor is the protection no declaration overrides. contents marks a
// glob, which deletes what the directory holds rather than the directory; a
// non-recursive glob at the home or repository root reaches only its top-level
// files and is left to the defaults.
func (z *removalZones) hardFloor(path string, contents, recursive bool) (removalVerdict, bool) {
	deny := func(zone, clause string) (removalVerdict, bool) {
		return removalVerdict{action: ActionDeny, zone: zone, reason: clause, source: floorSource}, true
	}
	parent := filepath.Dir(path)
	wholeTree := !contents || recursive
	switch {
	case parent == path:
		return deny("filesystem-root", " is a filesystem root")
	case !contents && filepath.Dir(parent) == parent:
		return deny("system-directory", " sits directly under the filesystem root")
	case wholeTree && z.home != "" && z.within(z.home, path):
		return deny("home-root", " is the home directory or contains it")
	case wholeTree && z.repo != "" && z.within(z.repo, path):
		return deny("repository-root", " is the repository root or contains it")
	case z.git != "" && z.within(path, z.git):
		return deny("repository-history", " is inside the repository's .git history")
	}
	return removalVerdict{}, false
}

func (z *removalZones) floorDefault(path string, recursive, contents bool) (DecisionAction, string, string) {
	if z.repo != "" && z.within(path, z.repo) {
		switch {
		case z.config != "" && z.within(path, z.config):
			return ActionAsk, "project-config", fmt.Sprintf(" is repository configuration under %s; deleting it needs the operator's confirmation", z.config)
		case z.scratch != "" && z.within(path, z.scratch) && (contents || path != z.scratch):
			return ActionAllow, "scratch", " is in the repository's scratch directory"
		case recursive:
			return ActionAsk, "repository-tree", " is a directory tree in the repository; recursive deletion needs the operator's confirmation"
		case contents:
			return ActionAsk, "repository-pattern", " in the repository are matched by a pattern rather than named; deleting them needs the operator's confirmation"
		default:
			return ActionAllow, "repository-path", " is a single path in the repository"
		}
	}
	// Check every root before any containment: one temporary root can sit inside
	// another (a runtime home under /tmp), and must still not be deleted whole.
	for _, temp := range z.temps {
		if z.same(path, temp) {
			return ActionAsk, "temporary-root", " is a shared temporary directory; deleting it needs the operator's confirmation"
		}
	}
	for _, temp := range z.temps {
		if z.within(path, temp) {
			return ActionAllow, "temporary", " is in a temporary directory"
		}
	}
	if z.home != "" && z.within(path, z.home) {
		return ActionDeny, "home", " is in the home directory outside every location declared safe to delete; ask the operator to delete it"
	}
	return ActionDeny, "outside", " is outside the repository, the temporary directories, and every declared location; ask the operator to delete it"
}

func (z *removalZones) containingRule(path string) (resolvedRule, bool) {
	var best resolvedRule
	found := false
	for _, rule := range z.rules {
		if z.within(path, rule.root) && (!found || len(rule.root) > len(best.root)) {
			best, found = rule, true
		}
	}
	return best, found
}

// stricterNested lets a declaration inside a recursive target win when it is
// stricter: deleting a tree deletes every location in it.
func (z *removalZones) stricterNested(verdict *removalVerdict, path, subject string) {
	for _, rule := range z.rules {
		if z.same(rule.root, path) || !z.within(rule.root, path) || actionRank(rule.Action) <= actionRank(verdict.action) {
			continue
		}
		verdict.action, verdict.zone, verdict.source, verdict.provider = rule.Action, "declared-nested", rule.Source, rule.Provider
		verdict.reason = fmt.Sprintf("%s contains %s", subject, strings.TrimPrefix(ruleClause(rule, ""), " "))
	}
}

// ruleClause explains a declaration in the words the agent will read.
// hardFloorZones are the locations no grant can open, so a refusal there
// offers no approval route.
var hardFloorZones = map[string]bool{"filesystem-root": true, "system-directory": true, "home-root": true, "repository-root": true, "repository-history": true}

// approvalClause tells the agent how to ask the operator to approve the
// withheld deletions, instead of leaving it to hand the work back.
func approvalClause(command string, verdicts []removalVerdict) string {
	command = strings.TrimSpace(command)
	if command == "" {
		return ""
	}
	var args strings.Builder
	seen := map[string]bool{}
	for _, verdict := range verdicts {
		if verdict.target.Unresolved != "" {
			// A grant for a subset cannot review the whole operation.
			return ""
		}
		if verdict.action == ActionAllow || verdict.path == "" || hardFloorZones[verdict.zone] || seen[verdict.path] {
			continue
		}
		if verdict.target.Glob {
			// A pattern is not one location an operator can approve.
			return ""
		}
		seen[verdict.path] = true
		args.WriteString(" --path " + shellQuote(verdict.path))
	}
	if args.Len() == 0 {
		return ""
	}
	return "; to request the operator's approval, run: " + command + args.String() + ` --reason "<why>"`
}

func shellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r == '/' || r == '.' || r == '-' || r == '_' || r == '@' || r == '+' || r == ':' || r == ',' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

func ruleClause(rule resolvedRule, relation string) string {
	what := map[DecisionAction]string{
		ActionAllow: "declares safe to delete",
		ActionAsk:   "says needs its owner's confirmation before deletion",
		ActionDeny:  "protects",
	}[rule.Action]
	clause := fmt.Sprintf(" %s %s, which %s %s", relation, rule.root, rule.Source, what)
	if relation == "" {
		clause = fmt.Sprintf(" %s, which %s %s", rule.root, rule.Source, what)
	}
	if reason := strings.TrimSpace(rule.Reason); reason != "" {
		clause += " (" + reason + ")"
	}
	return clause
}

func (z *removalZones) same(a, b string) bool {
	if z.ctx.CaseInsensitive {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// within reports whether path is root or lies under it.
func (z *removalZones) within(path, root string) bool {
	if root == "" || path == "" {
		return false
	}
	if z.ctx.CaseInsensitive {
		path, root = strings.ToLower(path), strings.ToLower(root)
	}
	if path == root {
		return true
	}
	if !strings.HasSuffix(root, string(filepath.Separator)) {
		root += string(filepath.Separator)
	}
	return strings.HasPrefix(path, root)
}

// resolveExisting resolves symlinks without requiring the path to exist, so a
// target that has not been created yet still resolves through its parents.
func resolveExisting(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	parent := filepath.Dir(path)
	if parent == path {
		return path
	}
	return filepath.Join(resolveExisting(parent), filepath.Base(path))
}

func actionRank(action DecisionAction) int {
	switch action {
	case ActionDeny:
		return 3
	case ActionAsk:
		return 2
	case ActionAllow:
		return 1
	}
	return 0
}

func actionSeverity(action DecisionAction) string {
	switch action {
	case ActionDeny:
		return "error"
	case ActionAsk:
		return "warning"
	}
	return "info"
}

// strayBeyondOnly returns the first file below path that no Only glob matches
// (or a note that the check could not finish), or "" when everything below it
// matches. The check is bounded, and what it cannot finish counts as a stray.
func (z *removalZones) strayBeyondOnly(rule resolvedRule, path string) string {
	budget := treeBudget
	stray := ""
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			stray = p + " (unreadable)"
			return fs.SkipAll
		}
		if budget--; budget < 0 {
			stray = "more than " + fmt.Sprint(treeBudget) + " entries"
			return fs.SkipAll
		}
		if d.IsDir() {
			return nil
		}
		for _, glob := range rule.Only {
			if ok, _ := filepath.Match(glob, d.Name()); ok {
				return nil
			}
		}
		stray = p
		return fs.SkipAll
	})
	return stray
}
