package components

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// PropSurfaceStatus says how far the compiler got reading a component's props.
type PropSurfaceStatus string

const (
	// PropSurfaceResolved: the props type was read. A resolved surface with no
	// fields is a component that genuinely takes no props of its own.
	PropSurfaceResolved PropSurfaceStatus = "resolved"
	// PropSurfacePartial: the props type was read but some props resolve to
	// any, unknown, or an unresolved import; they are named in Underived.
	PropSurfacePartial PropSurfaceStatus = "partial"
	// PropSurfaceUnderived: the component or its props type could not be found,
	// so nothing is known about what it can render.
	PropSurfaceUnderived PropSurfaceStatus = "underived"
	// PropSurfaceNotComponent: the asset exports a hook or helper, not a component.
	PropSurfaceNotComponent PropSurfaceStatus = "not-component"
	// PropSurfaceMissing: the version directory vanished (a draft published or
	// deleted) while the batch ran; there is nothing to measure.
	PropSurfaceMissing PropSurfaceStatus = "missing"
)

// PropUsage names where a prop's value goes inside the component body.
const (
	PropUsageChild            = "child"             // rendered as a JSX child
	PropUsageDelegated        = "delegated"         // handed to a component whose source the compiler cannot reach: unknown
	PropUsageSpread           = "spread"            // spread onto a DOM element
	PropUsageAttribute        = "attribute"         // set as a DOM attribute (aria-label, title, id, ...)
	PropUsageContentAttribute = "content-attribute" // set as value, defaultValue or placeholder
	PropUsageLogic            = "logic"             // read for control flow or computation only
)

// PropField is one public prop the compiler read off a component's props type.
type PropField struct {
	Path     string         `json:"path"`
	Kind     StoryFieldKind `json:"kind"`
	Required bool           `json:"required"`
	Label    string         `json:"label,omitempty"`
	Default  string         `json:"default,omitempty"`
	Options  []string       `json:"options,omitempty"`
	// OpenSet says an enum's options are a vocabulary the component accepts, not
	// a closed set of designs it draws: "open-string" (the type also takes any
	// string), "css-keywords" (a CSS property's value space) or "registry-key"
	// (the keys of an exported registry, such as icon names). Coverage then
	// asks for one rendered option, not each.
	OpenSet    string   `json:"openSet,omitempty"`
	Renderable bool     `json:"renderable,omitempty"`
	Usage      []string `json:"usage,omitempty"`
	// Item is the element type of an array prop; Nested the fields of an
	// object-valued prop.
	Item   *PropItem   `json:"item,omitempty"`
	Nested []PropField `json:"nested,omitempty"`
}

// PropItem describes the elements of an array prop.
type PropItem struct {
	Kind StoryFieldKind `json:"kind"`
	// Unresolved is set when the element type resolves to any or unknown.
	Unresolved string          `json:"unresolved,omitempty"`
	Options    []string        `json:"options,omitempty"`
	Fields     []PropField     `json:"fields,omitempty"`
	Underived  []UnderivedProp `json:"underived,omitempty"`
}

// UnderivedProp is a prop whose type the compiler could not resolve.
type UnderivedProp struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// PropSurface is the public prop surface of one version directory's component.
type PropSurface struct {
	Dir       string            `json:"dir"`
	Asset     string            `json:"asset"`
	Status    PropSurfaceStatus `json:"status"`
	Reason    string            `json:"reason,omitempty"`
	Component string            `json:"component,omitempty"`
	File      string            `json:"file,omitempty"`
	Fields    []PropField       `json:"fields"`
	Underived []UnderivedProp   `json:"underived"`
	// Accepted is every prop name the component takes, own and inherited from DOM
	// attribute types; Open says it also takes arbitrary keys.
	Accepted []string `json:"accepted,omitempty"`
	Open     bool     `json:"open,omitempty"`
	// Dependencies are the library source files outside the version's own that
	// its props can resolve through; a cached surface is valid only while they
	// and their assets' manifests are unchanged.
	Dependencies []string `json:"dependencies,omitempty"`
}

// Accepts reports whether a story arg of this name reaches a prop of the
// component. `data-*` attributes pass through any element.
func (s PropSurface) Accepts(name string) bool {
	return s.Open || strings.HasPrefix(name, "data-") || slices.Contains(s.Accepted, name)
}

// InheritsDisabled reports a component that takes the HTML `disabled` attribute
// without declaring a prop of its own for it (a button, input or select that
// extends its element's attribute type). The component spreads it onto the
// element, so a disabled state exists even though the prop is not an authored
// field.
func (s PropSurface) InheritsDisabled() bool {
	if s.Open || !slices.Contains(s.Accepted, "disabled") {
		return false
	}
	_, own := s.Field("disabled")
	return !own
}

// Field returns the top-level prop with the path.
func (s PropSurface) Field(path string) (PropField, bool) {
	for _, field := range s.Fields {
		if field.Path == path {
			return field, true
		}
	}
	return PropField{}, false
}

// Unread reports that the surface says nothing about what the component can
// render, which a gate must treat as a finding rather than as "no props".
// applyDefaults sets, on args, every top-level prop whose code default the
// compiler read and the story left out, so a render compares the way the
// component draws it. A default that does not fit the prop's kind is skipped.
func (s PropSurface) applyDefaults(args map[string]any) {
	for _, field := range s.Fields {
		if field.Default == "" {
			continue
		}
		if _, set := args[field.Path]; set {
			continue
		}
		switch field.Kind {
		case StoryFieldBoolean:
			if value, err := strconv.ParseBool(field.Default); err == nil {
				args[field.Path] = value
			}
		case StoryFieldNumber:
			if value, err := strconv.ParseFloat(field.Default, 64); err == nil {
				args[field.Path] = value
			}
		case StoryFieldEnum, StoryFieldText:
			args[field.Path] = field.Default
		}
	}
}

func (s PropSurface) Unread() bool { return s.Status == PropSurfaceUnderived }

// StoryFields projects the surface into the story contract's field vocabulary.
func (s PropSurface) StoryFields() []StoryField {
	fields := make([]StoryField, 0, len(s.Fields))
	for _, field := range s.Fields {
		fields = append(fields, field.StoryField())
	}
	return fields
}

// StoryField projects one prop into the story contract's field vocabulary.
func (f PropField) StoryField() StoryField {
	field := StoryField{Path: f.Path, Label: f.Label, Kind: f.Kind, Required: f.Required}
	if f.Default != "" {
		var value any = f.Default
		switch f.Kind {
		case StoryFieldBoolean:
			if parsed, err := strconv.ParseBool(f.Default); err == nil {
				value = parsed
			}
		case StoryFieldNumber:
			if parsed, err := strconv.ParseFloat(f.Default, 64); err == nil {
				value = parsed
			}
		case StoryFieldObject, StoryFieldArray, StoryFieldStructured:
			var parsed any
			if json.Unmarshal([]byte(f.Default), &parsed) == nil {
				value = parsed
			}
		}
		if raw, err := json.Marshal(value); err == nil {
			field.Default = raw
		}
	}
	for _, option := range f.Options {
		if raw, err := json.Marshal(option); err == nil {
			field.Options = append(field.Options, raw)
		}
	}
	return field
}

// ReachesText reports whether the prop can put text on screen: it is read as a
// JSX child (directly, or through another library component that renders it) or
// used as a form value or placeholder. A prop used only in aria-*, title, alt or
// ids does not, whatever its name says. A prop whose placement the compiler could
// not follow (read for logic, or handed to a component it cannot read) reaches
// text only when it is children or a ReactNode.
func (f PropField) ReachesText() bool {
	if f.Kind != StoryFieldText {
		return false
	}
	for _, usage := range f.Usage {
		switch usage {
		case PropUsageChild, PropUsageContentAttribute:
			return true
		}
	}
	return f.Renderable || f.Path == "children"
}

// RendersAsList reports whether the prop is an array the component places in
// the render, by mapping it into children or handing it to another component
// (including one the compiler cannot read, which exists to render it).
func (f PropField) RendersAsList() bool {
	if f.Kind != StoryFieldArray {
		return false
	}
	for _, usage := range f.Usage {
		if usage == PropUsageChild || usage == PropUsageDelegated {
			return true
		}
	}
	return false
}

const deriveToolRelative = "packages/react-component-library/tooling/derive-props.mjs"

// PropSurfaceDeriver reads prop surfaces with the TypeScript compiler. It runs
// one node process per batch of version directories and remembers each result
// by a digest of the directory's implementation files, so repeated gates and
// the indexer share one derivation.
type PropSurfaceDeriver struct {
	tool        string
	libraryRoot string
}

// NewPropSurfaceDeriver locates the derivation tool from the repository root,
// falling back to the nearest ancestor of the working directory that has it
// (fixture trees in tests have no tooling of their own). libraryRoot is the
// library whose `@vrooli/react-component-library/*` imports the compiler
// resolves; empty uses the repository's own.
func NewPropSurfaceDeriver(repoRoot, libraryRoot string) (*PropSurfaceDeriver, error) {
	var hints []string
	if repoRoot != "" {
		hints = append(hints, repoRoot)
	}
	if wd, err := os.Getwd(); err == nil {
		hints = append(hints, wd)
	}
	for _, hint := range hints {
		for dir := filepath.Clean(hint); ; dir = filepath.Dir(dir) {
			tool := filepath.Join(dir, filepath.FromSlash(deriveToolRelative))
			if _, err := os.Stat(tool); err == nil {
				return &PropSurfaceDeriver{tool: tool, libraryRoot: libraryRoot}, nil
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
	}
	return nil, errors.New("prop surface tool derive-props.mjs not found; the compiler-backed prop derivation cannot run")
}

type cachedSurface struct {
	digest       string
	dependencies string
	surface      PropSurface
}

var (
	propSurfaceMu    sync.Mutex
	propSurfaceCache = map[string]cachedSurface{}
)

// Derive returns the surface of every version directory, keyed by absolute
// path. Directories whose implementation files are unchanged since the last
// derivation come from the cache; the rest are read in one compiler run.
func (d *PropSurfaceDeriver) Derive(ctx context.Context, versionDirs ...string) (map[string]PropSurface, error) {
	propSurfaceMu.Lock()
	defer propSurfaceMu.Unlock()
	result := make(map[string]PropSurface, len(versionDirs))
	// A tooling change can invalidate a prior result even for untouched assets.
	toolDigest := dependencyDigest([]string{d.tool})
	digests := make(map[string]string, len(versionDirs))
	var pending []string
	for _, dir := range versionDirs {
		abs, err := filepath.Abs(dir)
		if err != nil {
			return nil, err
		}
		digest, err := implementationDigest(abs, d.libraryRoot)
		if err != nil {
			return nil, err
		}
		digest += toolDigest
		digests[abs] = digest
		if cached, ok := propSurfaceCache[abs]; ok && cached.digest == digest && cached.dependencies == dependencyDigest(cached.surface.Dependencies) {
			result[abs] = cached.surface
			continue
		}
		pending = append(pending, abs)
	}
	if len(pending) == 0 {
		return result, nil
	}
	sort.Strings(pending)
	surfaces, err := d.run(ctx, pending)
	if err != nil {
		return nil, err
	}
	for _, surface := range surfaces {
		propSurfaceCache[surface.Dir] = cachedSurface{digest: digests[surface.Dir], dependencies: dependencyDigest(surface.Dependencies), surface: surface}
		result[surface.Dir] = surface
	}
	for _, abs := range pending {
		if _, ok := result[abs]; !ok {
			return nil, fmt.Errorf("derive props: no surface returned for %s", abs)
		}
	}
	return result, nil
}

func (d *PropSurfaceDeriver) run(ctx context.Context, dirs []string) ([]PropSurface, error) {
	args := []string{d.tool}
	if d.libraryRoot != "" {
		args = append(args, "--library-root", d.libraryRoot)
	}
	for _, dir := range dirs {
		args = append(args, "--version-dir", dir)
	}
	command := exec.CommandContext(ctx, "node", args...)
	var stderr strings.Builder
	command.Stderr = &stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("derive props with the TypeScript compiler: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var surfaces []PropSurface
	if err := json.Unmarshal(output, &surfaces); err != nil {
		return nil, fmt.Errorf("decode derived prop surfaces: %w", err)
	}
	return surfaces, nil
}

// dependencyDigest hashes the library files a surface was derived through, with
// the manifest of each one's asset: a publish moves the manifest's `latest`
// pointer, which changes which version a specifier resolves to without touching
// any file the surface already read. A file that has gone hashes as missing, so
// its removal is also a change.
func dependencyDigest(paths []string) string {
	hash := sha256.New()
	for _, path := range paths {
		hash.Write([]byte(path))
		data, err := os.ReadFile(path)
		if err != nil {
			hash.Write([]byte("\x00missing"))
			continue
		}
		hash.Write(data)
		manifest, _ := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(path))), "component.json"))
		hash.Write(manifest)
	}
	return hex.EncodeToString(hash.Sum(nil))
}

// implementationDigest hashes the files a surface is derived from and, because
// props can come from other library assets, the library root they resolve in.
func implementationDigest(versionDir, libraryRoot string) (string, error) {
	entries, err := os.ReadDir(versionDir)
	if err != nil {
		return "", err
	}
	hash := sha256.New()
	hash.Write([]byte(libraryRoot))
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !(strings.HasSuffix(name, ".ts") || strings.HasSuffix(name, ".tsx")) || strings.HasPrefix(name, "story") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(versionDir, name))
		if err != nil {
			return "", err
		}
		hash.Write([]byte(name))
		hash.Write(data)
	}
	// Props imported from other assets are keyed separately (dependencyDigest);
	// this is the directory's own files plus the manifest that names its entry.
	if manifest, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(versionDir)), "component.json")); err == nil {
		hash.Write(manifest)
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
