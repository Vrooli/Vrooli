package deployability

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vrooli/envkit-go"
	repocontract "github.com/vrooli/repo-contract-go"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/shell"
	"github.com/vrooli/vrooli/internal/tuning"
)

// ConformanceTarget binds an authored platform claim to the Go module that
// implements it. The manifest path is retained in every result so a compiler
// failure points at the claim an operator must repair.
type ConformanceTarget struct {
	ManifestPath string `json:"manifest_path"`
	OS           HostOS `json:"os"`
	Architecture string `json:"architecture"`
	CodeRoot     string `json:"code_root"`
}

type ConformanceFinding struct {
	ManifestPath string `json:"manifest_path"`
	OS           HostOS `json:"os"`
	Architecture string `json:"architecture"`
	CodeRoot     string `json:"code_root"`
	Rule         string `json:"rule,omitempty"`
	Message      string `json:"message"`
}

type ConformanceReport struct {
	Targets  []ConformanceTarget  `json:"targets"`
	Findings []ConformanceFinding `json:"findings"`
	Warnings []ConformanceFinding `json:"warnings,omitempty"`
}

type conformanceWarning struct{ message string }

func (w conformanceWarning) Error() string { return w.message }

const conformanceDiagnosticBytes = 8 << 10

var conformanceFailureMarkers = [...]string{
	"vet:", "undefined:", "unknown field", "cannot use ", "syntax error",
	"build constraints exclude all Go files", "no required module provides package",
	"import cycle", "redeclared in this block",
}

type conformanceOutput struct {
	mu       sync.Mutex
	head     []byte
	tail     [conformanceDiagnosticBytes]byte
	tailPos  int
	tailSize int
	total    int
	check    vetDiagnosticCheck
}

func (o *conformanceOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	input := p
	originalLen := len(p)
	o.total += originalLen
	if len(o.head) < conformanceDiagnosticBytes {
		n := min(len(p), conformanceDiagnosticBytes-len(o.head))
		o.head = append(o.head, p[:n]...)
	}
	for len(p) > 0 {
		n := min(len(p), len(o.tail)-o.tailPos)
		copy(o.tail[o.tailPos:o.tailPos+n], p[:n])
		o.tailPos = (o.tailPos + n) % len(o.tail)
		o.tailSize = min(len(o.tail), o.tailSize+n)
		p = p[n:]
	}
	o.check.write(input)
	return originalLen, nil
}

func (o *conformanceOutput) message() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	tail := make([]byte, o.tailSize)
	start := (o.tailPos - o.tailSize + len(o.tail)) % len(o.tail)
	n := copy(tail, o.tail[start:])
	copy(tail[n:], o.tail[:o.tailSize-n])
	if o.total <= 2*conformanceDiagnosticBytes {
		overlap := max(0, len(o.head)+o.tailSize-o.total)
		return strings.ToValidUTF8(strings.TrimSpace(string(o.head)+string(tail[overlap:])), "�")
	}
	head := strings.ToValidUTF8(strings.TrimSpace(string(o.head)), "�")
	marker := fmt.Sprintf("\n... diagnostic truncated; %d total bytes ...\n", o.total)
	return head + marker + strings.ToValidUTF8(strings.TrimSpace(string(tail)), "�")
}

func (o *conformanceOutput) isVetStyle() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.check.result()
}

type vetDiagnosticCheck struct {
	markers  []string
	matched  bool
	seenText bool
	carry    []byte
	space    []byte
}

func (c *vetDiagnosticCheck) write(data []byte) {
	for _, b := range data {
		c.space = append(c.space, b)
		for len(c.space) > 0 {
			if !utf8.FullRune(c.space) {
				break
			}
			r, size := utf8.DecodeRune(c.space)
			if r == utf8.RuneError && size == 1 || !unicode.IsSpace(r) {
				c.seenText = true
			}
			c.space = c.space[size:]
		}
	}
	combined := make([]byte, 0, len(c.carry)+len(data))
	combined = append(combined, c.carry...)
	combined = append(combined, data...)
	for _, marker := range c.markers {
		if bytes.Contains(combined, []byte(marker)) {
			c.matched = true
		}
	}
	keep := 0
	for _, marker := range c.markers {
		keep = max(keep, len(marker)-1)
	}
	if len(combined) > keep {
		combined = combined[len(combined)-keep:]
	}
	c.carry = append(c.carry[:0], combined...)
}

func (c *vetDiagnosticCheck) result() bool {
	if len(c.space) > 0 { // An incomplete UTF-8 sequence is not whitespace.
		c.seenText = true
	}
	return c.seenText && !c.matched
}

// DiscoverConformanceTargets finds every platform claim whose implementation
// is Go-backed. It intentionally discovers modules rather than maintaining a
// hand-written list of packages.
func DiscoverConformanceTargets(ctx context.Context, root string) ([]ConformanceTarget, error) {
	if ctx == nil {
		return nil, errors.New("conformance context is nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	contract, err := repocontract.LoadDefault(root)
	if err != nil {
		return nil, err
	}
	concrete, err := contract.EnumerateTargets(root)
	if err != nil {
		return nil, err
	}
	sort.SliceStable(concrete, func(i, j int) bool { return len(concrete[i].Root) > len(concrete[j].Root) })
	var targets []ConformanceTarget
	seenModules := map[string]struct{}{}
	for _, target := range concrete {
		if target.Kind == repocontract.TargetKindDocs || target.Kind == repocontract.TargetKindTeam {
			continue
		}
		targetRoot := filepath.Join(root, filepath.FromSlash(target.Root))
		if err := filepath.WalkDir(targetRoot, func(path string, entry os.DirEntry, walkErr error) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			if walkErr != nil {
				return walkErr
			}
			if entry.IsDir() && (entry.Name() == "node_modules" || entry.Name() == "vendor" || (path != targetRoot && strings.EqualFold(entry.Name(), "docs"))) {
				return filepath.SkipDir
			}
			if target.Kind == repocontract.TargetKindProject && path != targetRoot && entry.IsDir() {
				return filepath.SkipDir
			}
			if entry.IsDir() || entry.Name() != "go.mod" || isFixtureModule(path) {
				return nil
			}
			module := filepath.Dir(path)
			key := filepath.Clean(module)
			if _, ok := seenModules[key]; ok {
				return nil
			}
			seenModules[key] = struct{}{}
			for _, targetPlatform := range conformancePlatforms {
				targets = append(targets, ConformanceTarget{
					ManifestPath: conformanceManifest(root, target, module),
					OS:           HostOS(targetPlatform.hostOS),
					Architecture: targetPlatform.architecture,
					CodeRoot:     relativePath(root, module),
				})
			}
			return nil
		}); err != nil {
			return nil, err
		}
	}
	sort.Slice(targets, func(i, j int) bool { return targetKey(targets[i]) < targetKey(targets[j]) })
	return targets, nil
}

var conformancePlatforms = [...]struct{ hostOS, architecture string }{
	{hostOS: string(hostreqspec.PlatformLinux), architecture: "amd64"},
	{hostOS: string(hostreqspec.PlatformLinux), architecture: "arm64"},
	{hostOS: string(hostreqspec.PlatformMacOS), architecture: "amd64"},
	{hostOS: string(hostreqspec.PlatformMacOS), architecture: "arm64"},
	{hostOS: string(hostreqspec.PlatformWindows), architecture: "amd64"},
	{hostOS: string(hostreqspec.PlatformWindows), architecture: "arm64"},
}

// CheckRepository cross-compiles each discovered module/OS pair once and
// fans failures back out to every manifest making that claim.
func CheckRepository(ctx context.Context, root string, progress io.Writer) (ConformanceReport, error) {
	return checkRepository(ctx, root, "", progress)
}

// CheckRepositoryModule checks every platform cell for exactly one discovered
// module. The unfiltered CheckRepository remains the authoritative full gate.
func CheckRepositoryModule(ctx context.Context, root, module string, progress io.Writer) (ConformanceReport, error) {
	return checkRepository(ctx, root, module, progress)
}

func checkRepository(ctx context.Context, root, module string, progress io.Writer) (ConformanceReport, error) {
	if ctx == nil {
		return ConformanceReport{}, errors.New("conformance context is nil")
	}
	targets, err := DiscoverConformanceTargets(ctx, root)
	if err != nil {
		return ConformanceReport{}, err
	}
	if module != "" {
		targets, err = filterConformanceModule(targets, module)
		if err != nil {
			return ConformanceReport{}, err
		}
	}
	report := ConformanceReport{Targets: targets}
	type result struct {
		target ConformanceTarget
		err    error
	}
	jobs := make(chan ConformanceTarget)
	results := make(chan result, len(targets))
	workers := tuning.BuildWidth()
	if len(targets) < workers {
		workers = len(targets)
	}
	if workers == 0 {
		return report, nil
	}
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for target := range jobs {
				results <- result{target: target, err: crossCompile(ctx, filepath.Join(root, target.CodeRoot), target.OS, target.Architecture)}
			}
		}()
	}
	go func() {
		for _, target := range targets {
			select {
			case jobs <- target:
			case <-ctx.Done():
				close(jobs)
				return
			}
		}
		close(jobs)
	}()
	go func() {
		wg.Wait()
		close(results)
	}()
	modules := make(map[string]struct{})
	for _, target := range targets {
		modules[target.CodeRoot] = struct{}{}
	}
	if progress != nil {
		_, _ = fmt.Fprintf(progress, "conformance: checking %d modules across %d target cells\n", len(modules), len(targets))
	}
	startedAt := time.Now()
	var tick <-chan time.Time
	if progress != nil {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		tick = ticker.C
	}
	progressStep := max(1, (len(targets)+9)/10)
	completed := 0
loop:
	for {
		select {
		case item, ok := <-results:
			if !ok {
				break loop
			}
			completed++
			if progress != nil && (completed%progressStep == 0 || completed == len(targets)) {
				_, _ = fmt.Fprintf(progress, "conformance: checked %d/%d target cells\n", completed, len(targets))
			}
			if item.err != nil {
				finding := ConformanceFinding{ManifestPath: item.target.ManifestPath, OS: item.target.OS, Architecture: item.target.Architecture, CodeRoot: item.target.CodeRoot, Message: item.err.Error()}
				var warning conformanceWarning
				if errors.As(item.err, &warning) {
					report.Warnings = append(report.Warnings, finding)
				} else {
					report.Findings = append(report.Findings, finding)
				}
			}
		case <-tick:
			_, _ = fmt.Fprintf(progress, "conformance: still running after %s; checked %d/%d target cells\n", time.Since(startedAt).Round(time.Second), completed, len(targets))
		}
	}
	if err := ctx.Err(); err != nil {
		return report, err
	}
	sort.Slice(report.Findings, func(i, j int) bool {
		return report.Findings[i].ManifestPath+string(report.Findings[i].OS) < report.Findings[j].ManifestPath+string(report.Findings[j].OS)
	})
	sort.Slice(report.Warnings, func(i, j int) bool {
		return report.Warnings[i].ManifestPath+string(report.Warnings[i].OS) < report.Warnings[j].ManifestPath+string(report.Warnings[j].OS)
	})
	return report, nil
}

func filterConformanceModule(targets []ConformanceTarget, module string) ([]ConformanceTarget, error) {
	raw := strings.TrimSpace(module)
	cleaned := filepath.Clean(raw)
	if raw == "" || filepath.IsAbs(cleaned) || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return nil, fmt.Errorf("conformance module must be a repository-relative module path")
	}
	want := filepath.ToSlash(cleaned)
	selected := make([]ConformanceTarget, 0, len(conformancePlatforms))
	for _, target := range targets {
		if filepath.ToSlash(filepath.Clean(target.CodeRoot)) == want {
			selected = append(selected, target)
		}
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("conformance module %q is not in the discovered target set", want)
	}
	return selected, nil
}

func conformanceManifest(root string, target repocontract.Target, module string) string {
	for _, marker := range []string{".vrooli/service.json", "resource.json", "tool.json", "safeguard.json", "manifest.json"} {
		candidate := filepath.Join(root, filepath.FromSlash(target.Root), filepath.FromSlash(marker))
		if _, err := os.Stat(candidate); err == nil {
			return relativePath(root, candidate)
		}
	}
	return relativePath(root, filepath.Join(module, "go.mod"))
}

func isFixtureModule(path string) bool {
	for dir := filepath.Dir(path); dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == "fixtures" {
			return true
		}
	}
	return false
}

func crossCompile(ctx context.Context, module string, hostOS HostOS, architecture string) error {
	arch := architecture
	goos := string(hostOS)
	if hostOS == HostOSMacOS {
		goos = string(hostreqspec.PlatformDarwin)
	}
	cmd := shell.NewCommandContext(ctx, "go", "vet", "./...")
	cmd.Dir = module
	cmd.Env = envkit.Toolchain(
		envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, envkit.Env{"GOWORK=off", "GOOS=" + goos, "GOARCH=" + arch}),
		envkit.ToolchainOptions{Width: 1},
	)
	out := &conformanceOutput{check: vetDiagnosticCheck{markers: conformanceFailureMarkers[:]}}
	cmd.Stdout = out
	cmd.Stderr = out
	err := cmd.Run()
	if err != nil {
		message := fmt.Sprintf("GOOS=%s GOARCH=%s: %v: %s", goos, arch, err, out.message())
		if out.isVetStyle() {
			return conformanceWarning{message: message}
		}
		return fmt.Errorf("%s", message)
	}
	return nil
}

func isVetStyleDiagnostic(output string) bool {
	check := vetDiagnosticCheck{markers: conformanceFailureMarkers[:]}
	check.write([]byte(output))
	return check.result()
}

func decodeJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("parse %s: %w", path, err)
	}
	return nil
}

func relativePath(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

func targetKey(t ConformanceTarget) string {
	return t.ManifestPath + "\x00" + string(t.OS) + "\x00" + t.Architecture + "\x00" + t.CodeRoot
}
