package buildrepair

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

var writeChecksumAppend = func(file *os.File, data []byte) (int, error) { return file.Write(data) }

var (
	missingPackagePattern = regexp.MustCompile(`missing go\.sum entry for module providing package ([^\s;]+) \(imported by ([^\s)]+)\)`)
	missingGoModPattern   = regexp.MustCompile(`missing go\.sum entry for go\.mod file`)
	goSuggestionPattern   = regexp.MustCompile(`(?:^|[;\n])\s*to add(?: it)?:\s*go\s+(mod\s+download|get)\s+([^\s;]+)`)
	lookPathGo            = exec.LookPath
)

type checksumTarget struct {
	module  string
	version string
}

type downloadResult struct {
	Path     string `json:"Path"`
	Version  string `json:"Version"`
	Error    string `json:"Error"`
	Sum      string `json:"Sum"`
	GoModSum string `json:"GoModSum"`
}

func parseChecksumTarget(moduleDir, diagnostic string) (checksumTarget, error) {
	matches := goSuggestionPattern.FindAllStringSubmatch(diagnostic, -1)
	if len(matches) != 1 {
		return checksumTarget{}, errors.New("Go did not provide exactly one supported checksum suggestion")
	}
	form, suggestion := strings.Join(strings.Fields(matches[0][1]), " "), matches[0][2]
	goModPath := filepath.Join(moduleDir, "go.mod")
	data, err := os.ReadFile(goModPath)
	if err != nil {
		return checksumTarget{}, fmt.Errorf("read target go.mod: %w", err)
	}
	parsed, err := modfile.Parse(goModPath, data, nil)
	if err != nil {
		return checksumTarget{}, fmt.Errorf("parse target go.mod: %w", err)
	}
	if missingGoModPattern.MatchString(diagnostic) && form == "mod download" {
		return exactRequiredModule(parsed, suggestion)
	}
	packageMatches := missingPackagePattern.FindAllStringSubmatch(diagnostic, -1)
	if len(packageMatches) != 1 {
		return checksumTarget{}, errors.New("Go diagnostic did not identify exactly one package with a missing checksum")
	}
	if form == "mod download" {
		return exactRequiredModule(parsed, suggestion)
	}
	if form != "get" {
		return checksumTarget{}, errors.New("unsupported Go checksum suggestion")
	}
	if suggestion != packageMatches[0][2] {
		return checksumTarget{}, errors.New("Go's go get suggestion does not match the reported importer")
	}
	return moduleForPackage(parsed, packageMatches[0][1])
}

func exactRequiredModule(parsed *modfile.File, suggestion string) (checksumTarget, error) {
	path, version, hasVersion := strings.Cut(suggestion, "@")
	if path == "" || strings.Contains(path, "@") {
		return checksumTarget{}, errors.New("Go checksum suggestion has an invalid module target")
	}
	var found string
	for _, req := range parsed.Require {
		if req.Mod.Path == path {
			found = req.Mod.Version
			break
		}
	}
	if found == "" {
		return checksumTarget{}, fmt.Errorf("suggested module %s is not already required by this go.mod", path)
	}
	if hasVersion && version != found {
		return checksumTarget{}, fmt.Errorf("suggested version %s for %s differs from pinned go.mod version %s", version, path, found)
	}
	if isReplaced(parsed, path) {
		return checksumTarget{}, fmt.Errorf("module %s is replaced; refusing checksum mutation", path)
	}
	return checksumTarget{module: path, version: found}, nil
}

func moduleForPackage(parsed *modfile.File, importPath string) (checksumTarget, error) {
	best := -1
	var candidates []module.Version
	for _, req := range parsed.Require {
		path := req.Mod.Path
		if importPath != path && !strings.HasPrefix(importPath, path+"/") {
			continue
		}
		if len(path) > best {
			best, candidates = len(path), candidates[:0]
		}
		if len(path) == best {
			candidates = append(candidates, req.Mod)
		}
	}
	if len(candidates) != 1 {
		return checksumTarget{}, fmt.Errorf("package %s does not map to one pinned go.mod requirement", importPath)
	}
	selected := candidates[0]
	if isReplaced(parsed, selected.Path) {
		return checksumTarget{}, fmt.Errorf("module %s is replaced; refusing checksum mutation", selected.Path)
	}
	return checksumTarget{module: selected.Path, version: selected.Version}, nil
}

func isReplaced(parsed *modfile.File, path string) bool {
	for _, replacement := range parsed.Replace {
		if replacement.Old.Path == path {
			return true
		}
	}
	return false
}

func targetChecksumLine(path, version, sum string) string {
	return path + " " + version + " " + sum
}

func checksumSums(path, version string, result downloadResult) map[string]bool {
	var allowed = map[string]bool{}
	escaped, err := module.EscapePath(path)
	if err != nil {
		return nil
	}
	escapedVersion, err := module.EscapeVersion(version)
	if err != nil {
		return nil
	}
	if result.Sum != "" {
		allowed[targetChecksumLine(escaped, escapedVersion, result.Sum)] = true
	}
	if result.GoModSum != "" {
		allowed[targetChecksumLine(escaped, escapedVersion+"/go.mod", result.GoModSum)] = true
	}
	return allowed
}

func checksumLines(data []byte) map[string]bool {
	lines := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			lines[line] = true
		}
	}
	return lines
}

func onlyTargetAdditions(before, after []byte, allowed map[string]bool) ([]string, bool) {
	oldLines, newLines := checksumLineCounts(before), checksumLineCounts(after)
	var additions []string
	for line, count := range oldLines {
		if newLines[line] < count {
			return nil, false
		}
	}
	for line, count := range newLines {
		for i := oldLines[line]; i < count; i++ {
			if !allowed[line] {
				return nil, false
			}
			additions = append(additions, line)
		}
	}
	sort.Strings(additions)
	return additions, len(additions) > 0
}

func recoverMissingChecksum(ctx context.Context, _ string, moduleDir, diagnostic, goCommand string, environment []string) (bool, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return false, fmt.Errorf("resolve failed Go module directory: %w", err)
	}
	goModPath, sumPath := filepath.Join(moduleDir, "go.mod"), filepath.Join(moduleDir, "go.sum")
	modBefore, err := os.ReadFile(goModPath)
	if err != nil {
		return false, fmt.Errorf("read target go.mod: %w", err)
	}
	target, err := parseChecksumTarget(moduleDir, diagnostic)
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(goCommand) == "" {
		goCommand, err = lookPathGo("go")
		if err != nil {
			return false, fmt.Errorf("locate Go for targeted checksum recovery: %w", err)
		}
	}
	unlock, err := acquireChecksumLock(ctx, sumPath)
	if err != nil {
		return false, err
	}
	defer unlock()
	currentMod, err := os.ReadFile(goModPath)
	if err != nil || !bytes.Equal(currentMod, modBefore) {
		return false, errors.Join(errors.New("go.mod changed while checksum recovery waited for its lock"), err)
	}
	sumBefore, err := readOptionalFile(sumPath)
	if err != nil {
		return false, err
	}
	scratch, err := stageModfile(moduleDir, modBefore, sumBefore)
	if err != nil {
		return false, err
	}
	defer os.Remove(scratch.modPath)
	defer os.Remove(scratch.sumPath)
	result, scratchSum, err := downloadChecksum(ctx, goCommand, moduleDir, scratch.modPath, target, environment)
	if err != nil {
		return false, err
	}
	if result.Path != target.module || result.Version != target.version || result.Error != "" {
		return false, fmt.Errorf("Go returned checksum evidence for unexpected module/version %s@%s: %s", result.Path, result.Version, result.Error)
	}
	allowed := checksumSums(target.module, target.version, result)
	if len(allowed) == 0 {
		return false, errors.New("Go did not return a checksum for the requested module version")
	}
	additions, safe := onlyTargetAdditions(sumBefore, scratchSum, allowed)
	if !safe {
		return false, errors.New("targeted Go download produced non-additive or unrelated go.sum changes")
	}
	currentMod, err = os.ReadFile(goModPath)
	if err != nil || !bytes.Equal(currentMod, modBefore) {
		return false, errors.Join(errors.New("go.mod changed during targeted checksum recovery"), err)
	}
	currentSum, err := readOptionalFile(sumPath)
	if err != nil || !containsAllChecksumLines(currentSum, sumBefore) {
		return false, errors.Join(errors.New("go.sum removed or changed existing checksum lines during recovery"), err)
	}
	changed, err := appendVerifiedChecksumLines(sumPath, currentSum, additions)
	if err != nil {
		return changed, fmt.Errorf("publish verified checksum lines: %w", err)
	}
	verified, err := os.ReadFile(sumPath)
	if err != nil {
		return true, fmt.Errorf("read back checksum file: %w", err)
	}
	for line := range allowed {
		if scratchSumHas(scratchSum, line) && !scratchSumHas(verified, line) {
			return true, fmt.Errorf("published go.sum is missing verified checksum line %q", line)
		}
	}
	return true, nil
}

type stagedModfile struct{ modPath, sumPath string }

func stageModfile(moduleDir string, mod, sum []byte) (stagedModfile, error) {
	file, err := os.CreateTemp(moduleDir, ".vrooli-checksum-*.mod")
	if err != nil {
		return stagedModfile{}, fmt.Errorf("stage temporary go.mod: %w", err)
	}
	path := file.Name()
	if _, err := file.Write(mod); err != nil {
		file.Close()
		os.Remove(path)
		return stagedModfile{}, err
	}
	if err := file.Close(); err != nil {
		os.Remove(path)
		return stagedModfile{}, err
	}
	sumPath := strings.TrimSuffix(path, ".mod") + ".sum"
	if err := os.WriteFile(sumPath, sum, 0o600); err != nil {
		os.Remove(path)
		return stagedModfile{}, fmt.Errorf("stage temporary go.sum: %w", err)
	}
	return stagedModfile{modPath: path, sumPath: sumPath}, nil
}

func downloadChecksum(ctx context.Context, goCommand, moduleDir, modfilePath string, target checksumTarget, environment []string) (downloadResult, []byte, error) {
	if len(environment) == 0 {
		environment = os.Environ()
	}
	args := append([]string(nil), environment...)
	args = setEnvironment(args, "GOFLAGS", strconv.Quote("-modfile="+modfilePath))
	args = setEnvironment(args, "GOWORK", "off")
	cmd := exec.CommandContext(ctx, goCommand, "mod", "download", "-json", target.module+"@"+target.version)
	cmd.Dir, cmd.Env = moduleDir, args
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return downloadResult{}, nil, fmt.Errorf("targeted go mod download %s@%s failed: %w: %s", target.module, target.version, err, strings.TrimSpace(stderr.String()))
	}
	var result downloadResult
	if err := json.Unmarshal(stdout.Bytes(), &result); err != nil {
		return downloadResult{}, nil, fmt.Errorf("decode targeted Go checksum response: %w", err)
	}
	sumPath := strings.TrimSuffix(modfilePath, ".mod") + ".sum"
	sum, err := readOptionalFile(sumPath)
	if err != nil {
		return downloadResult{}, nil, fmt.Errorf("read staged go.sum: %w", err)
	}
	return result, sum, nil
}

func mergeChecksumLines(before []byte, additions []string) ([]byte, error) {
	if len(additions) == 0 {
		return nil, errors.New("no checksum additions to publish")
	}
	lines := append([]string(nil), additions...)
	sort.Strings(lines)
	for _, line := range lines {
		if len(strings.Fields(line)) != 3 {
			return nil, fmt.Errorf("invalid checksum line %q", line)
		}
	}
	var out bytes.Buffer
	out.Write(before)
	if out.Len() > 0 && out.Bytes()[out.Len()-1] != '\n' {
		out.WriteByte('\n')
	}
	for _, line := range lines {
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.Bytes(), nil
}

func containsAllChecksumLines(current, original []byte) bool {
	counts := checksumLineCounts(current)
	for line, count := range checksumLineCounts(original) {
		if counts[line] < count {
			return false
		}
	}
	return true
}
