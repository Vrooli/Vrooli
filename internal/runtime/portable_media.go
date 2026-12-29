package runtime

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/vrooli/vrooli/internal/hostreq"
	"github.com/vrooli/vrooli/internal/hostreqkit"
	"github.com/vrooli/vrooli/internal/hostreqspec"
	"github.com/vrooli/vrooli/internal/tools/ffmpeg"
)

func applyPortableMediaRequirements(ctx context.Context, opts Options, resolution hostreq.Resolution) (hostreq.Resolution, []hostreqkit.ItemStatus, error) {
	if len(resolution.Tools) == 0 {
		return resolution, nil, nil
	}
	declarations := make([]hostreqspec.Declaration, 0, len(resolution.Tools))
	for _, requirement := range resolution.Tools {
		if requirement.Kind != hostreqspec.KindTool || !hasScenarioProvenance(requirement.Provenance) {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(requirement.Name))
		if name != portableMediaFFmpeg && name != portableMediaFFprobe {
			continue
		}
		declarations = append(declarations, hostreqspec.Declaration{
			Name: requirement.Name, Required: requirement.Required, When: requirement.When,
			Environments: requirement.Environments, Platforms: requirement.Platforms, Manual: requirement.Manual,
		})
	}
	if len(declarations) == 0 {
		return resolution, nil, nil
	}
	whens := []string{}
	if strings.TrimSpace(opts.When) != "" {
		whens = []string{opts.When}
	}
	goos, goarch := portableMediaPlatform()
	media, err := ResolvePortableMedia(ctx, PortableMediaRequest{
		Home: opts.Home, OS: goos, Arch: goarch, Environment: opts.Environment,
		When: whens, Declarations: declarations, SystemTool: SystemToolLookup(nil),
	})
	if err != nil {
		return resolution, nil, err
	}
	satisfied := media.SatisfiedTools()
	if len(satisfied) == 0 {
		return resolution, nil, nil
	}
	kept := make([]hostreqspec.ResolvedRequirement, 0, len(resolution.Tools))
	statuses := make([]hostreqkit.ItemStatus, 0, len(satisfied))
	for _, requirement := range resolution.Tools {
		name := strings.ToLower(strings.TrimSpace(requirement.Name))
		if requirement.Kind == hostreqspec.KindTool && slices.Contains(satisfied, name) {
			status := hostreqkit.BaseStatus(requirement)
			status.Command = name
			status.Installed = true
			status.SupportClass = hostreqkit.SupportSupported
			status.ExecutionState = hostreqkit.ExecutionAlreadyPresent
			status.InstallSupported = false
			if slices.Contains(media.PortableTools, name) {
				status.Notes = append(status.Notes, fmt.Sprintf("satisfied by verified portable Windows FFmpeg pair at %s", media.Root))
				status.Evidence = map[string]any{
					"portable_media_profile": media.ProfileID,
					"portable_media_root":    media.Root,
					"portable_media_tree":    media.TreeSHA256,
				}
			} else {
				status.Notes = append(status.Notes, "satisfied by the explicitly configured system tool")
			}
			statuses = append(statuses, status)
			continue
		}
		kept = append(kept, requirement)
	}
	resolution.Tools = kept
	return resolution, statuses, nil
}

func hasScenarioProvenance(provenance []hostreqspec.Provenance) bool {
	for _, item := range provenance {
		if strings.EqualFold(strings.TrimSpace(item.Kind), "scenario") {
			return true
		}
	}
	return false
}

const (
	portableMediaFFmpeg  = "ffmpeg"
	portableMediaFFprobe = "ffprobe"
)

// PortableMediaRequest asks whether one app's explicit generic ffmpeg/ffprobe
// declarations are satisfied by an explicit host system tool or by the
// operator-installed, verified portable Windows pair.
type PortableMediaRequest struct {
	Home         string
	OS           string
	Arch         string
	Environment  string
	When         []string
	Declarations []hostreqspec.Declaration
	// SystemTool reports whether a generic command is already configured as a
	// host system tool. When true, the portable pair is never allowed to shadow
	// that explicit tool.
	SystemTool func(name string) bool
}

// PortableMediaResolution is the scoped result for one app. BinDir is set only
// when both executables were verified from one portable root and should be
// exposed to that app's own process environment.
type PortableMediaResolution struct {
	ProfileID           string
	Root                string
	TreeSHA256          string
	BinDir              string
	FFmpegPath          string
	FFprobePath         string
	SystemTools         []string
	PortableTools       []string
	RequiredUnsatisfied []string
}

// SatisfiedTools returns declared generic media commands that should be
// treated as already satisfied by this consumer. Portable tools are satisfied
// from the scoped verified pair; a system tool is only synthesized here when no
// native host requirement handler exists (otherwise the normal handler keeps
// its existing version, manual and inspection behavior).
func (r PortableMediaResolution) SatisfiedTools() []string {
	out := append([]string(nil), r.PortableTools...)
	for _, name := range r.SystemTools {
		if hasHandler, err := HasHandler(hostreqspec.KindTool, name); err == nil && hasHandler {
			continue
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// UsesPortable reports whether this app's environment may receive the verified
// portable bin directory.
func (r PortableMediaResolution) UsesPortable() bool {
	return len(r.PortableTools) > 0 && strings.TrimSpace(r.BinDir) != ""
}

var (
	portableMediaLookup   = ffmpeg.Lookup
	portableMediaPlatform = func() (string, string) { return runtime.GOOS, runtime.GOARCH }
)

// ResolvePortableMedia resolves only declarations of the generic ffmpeg or
// ffprobe tools on the supported portable platform. It never installs, repairs
// or falls back to PATH. An explicit system tool wins; drift/unmanaged roots
// fail required resolution instead of being trusted.
func ResolvePortableMedia(ctx context.Context, req PortableMediaRequest) (PortableMediaResolution, error) {
	if ctx == nil {
		return PortableMediaResolution{}, errors.New("portable media resolution context is nil")
	}
	if err := ctx.Err(); err != nil {
		return PortableMediaResolution{}, err
	}
	if !ffmpeg.SupportedPlatform(req.OS, req.Arch) {
		return PortableMediaResolution{}, nil
	}
	candidates, required := portableMediaDeclarations(req.Declarations, req.When, req.Environment)
	if len(candidates) == 0 {
		return PortableMediaResolution{}, nil
	}

	system := make([]string, 0, len(candidates))
	missing := make([]string, 0, len(candidates))
	for _, name := range candidates {
		if req.SystemTool != nil && req.SystemTool(name) {
			system = append(system, name)
			continue
		}
		missing = append(missing, name)
	}
	if len(system) > 0 {
		// Exposing the portable bin directory would also shadow a sibling
		// command, so an explicit system tool prevents portable use for this
		// app's declaration set; the missing sibling follows normal host
		// requirement handling.
		return PortableMediaResolution{
			SystemTools:         system,
			RequiredUnsatisfied: requiredNames(missing, required),
		}, nil
	}

	home := strings.TrimSpace(req.Home)
	if home == "" {
		return PortableMediaResolution{}, errors.New("portable media resolution home is required")
	}
	lookup, err := portableMediaLookup(ctx, home)
	if err != nil {
		if errors.Is(err, ffmpeg.ErrNotInstalled) {
			return PortableMediaResolution{RequiredUnsatisfied: requiredNames(missing, required)}, nil
		}
		if (errors.Is(err, ffmpeg.ErrDrift) || errors.Is(err, ffmpeg.ErrUnmanaged)) && len(requiredNames(missing, required)) == 0 {
			return PortableMediaResolution{}, nil
		}
		return PortableMediaResolution{}, fmt.Errorf("portable Windows FFmpeg is not usable for declared %s: %w", strings.Join(missing, ", "), err)
	}
	resolved, err := validatePortableMediaLookup(lookup)
	if err != nil {
		return PortableMediaResolution{}, fmt.Errorf("portable Windows FFmpeg lookup for declared %s: %w", strings.Join(missing, ", "), err)
	}
	resolved.PortableTools = append([]string(nil), missing...)
	return resolved, nil
}

func portableMediaDeclarations(declarations []hostreqspec.Declaration, whens []string, environment string) ([]string, map[string]bool) {
	required := make(map[string]bool)
	env := hostreqspec.NormalizeEnvironment(environment)
	for _, declaration := range declarations {
		if declaration.Manual {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(declaration.Name))
		if name != portableMediaFFmpeg && name != portableMediaFFprobe {
			continue
		}
		if len(declaration.Platforms) > 0 && !hostreqspec.ContainsPlatform(declaration.Platforms, string(hostreqspec.PlatformWindows)) {
			continue
		}
		if len(declaration.Environments) > 0 && !containsFoldString(declaration.Environments, env) {
			continue
		}
		if len(declaration.When) > 0 && len(whens) > 0 && !matchesAnyWhen(declaration.When, whens) {
			continue
		}
		if existing, ok := required[name]; !ok || declaration.Required {
			required[name] = existing || declaration.Required
		}
	}
	names := make([]string, 0, len(required))
	for name := range required {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, required
}

func matchesAnyWhen(declared, whens []string) bool {
	for _, want := range whens {
		for _, candidate := range declared {
			if strings.EqualFold(strings.TrimSpace(candidate), strings.TrimSpace(want)) {
				return true
			}
		}
	}
	return false
}

func containsFoldString(values []string, target string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), strings.TrimSpace(target)) {
			return true
		}
	}
	return false
}

func requiredNames(names []string, required map[string]bool) []string {
	out := make([]string, 0, len(names))
	for _, name := range names {
		if required[name] {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func validatePortableMediaLookup(lookup ffmpeg.LookupResult) (PortableMediaResolution, error) {
	if lookup.ProfileID != ffmpeg.ProfileID || lookup.Version != ffmpeg.Version || lookup.TreeSHA256 != ffmpeg.TreeSHA256 {
		return PortableMediaResolution{}, errors.New("lookup identity does not match the pinned FFmpeg portable profile")
	}
	root := filepath.Clean(strings.TrimSpace(lookup.Root))
	ffmpegPath := filepath.Clean(strings.TrimSpace(lookup.FFmpegPath))
	ffprobePath := filepath.Clean(strings.TrimSpace(lookup.FFprobePath))
	if !filepath.IsAbs(root) || !filepath.IsAbs(ffmpegPath) || !filepath.IsAbs(ffprobePath) {
		return PortableMediaResolution{}, errors.New("lookup paths are not absolute")
	}
	binDir := filepath.Dir(ffmpegPath)
	if filepath.Dir(ffprobePath) != binDir {
		return PortableMediaResolution{}, errors.New("ffmpeg and ffprobe do not come from the same bin directory")
	}
	if filepath.Clean(binDir) != filepath.Join(root, "payload", "bin") {
		return PortableMediaResolution{}, errors.New("ffmpeg paths do not belong to the verified portable root")
	}
	if filepath.Base(ffmpegPath) != filepath.Base(filepath.FromSlash(ffmpeg.FFmpegPath)) ||
		filepath.Base(ffprobePath) != filepath.Base(filepath.FromSlash(ffmpeg.FFprobePath)) {
		return PortableMediaResolution{}, errors.New("lookup executables do not match the pinned pair")
	}
	return PortableMediaResolution{
		ProfileID:   lookup.ProfileID,
		Root:        root,
		TreeSHA256:  lookup.TreeSHA256,
		BinDir:      binDir,
		FFmpegPath:  ffmpegPath,
		FFprobePath: ffprobePath,
	}, nil
}

// SystemToolLookup builds the explicit-system-tool check for an app. A manifest
// PATH override is respected as configured; otherwise the host process PATH is
// checked through the same lookup seam as host requirement inspection.
func SystemToolLookup(manifestEnvironment map[string]string) func(name string) bool {
	pathValue, hasPath := "", false
	for key, value := range manifestEnvironment {
		if strings.EqualFold(strings.TrimSpace(key), "PATH") {
			pathValue, hasPath = value, true
			break
		}
	}
	if hasPath {
		dirs := filepath.SplitList(pathValue)
		return func(name string) bool {
			return commandInDirs(dirs, name)
		}
	}
	return func(name string) bool {
		_, err := hostreqkit.LookPathFn(strings.TrimSpace(name))
		return err == nil
	}
}

func commandInDirs(dirs []string, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	candidates := []string{name, name + ".exe", name + ".cmd", name + ".bat", name + ".com"}
	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		for _, candidate := range candidates {
			info, err := os.Stat(filepath.Join(dir, candidate))
			if err == nil && !info.IsDir() {
				return true
			}
		}
	}
	return false
}
