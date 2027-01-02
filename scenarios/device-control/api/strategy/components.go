package strategy

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"
)

// Component identifiers for the host runtime artifacts a device transport
// shells out to. The names match hosttools.Tools(); a guard test keeps the
// declaration and the resolver on one list.
const (
	ComponentADB     = "adb"
	ComponentFFmpeg  = "ffmpeg"
	ComponentFFprobe = "ffprobe"
)

const (
	ComponentKindHostTool = "host-tool"
)

// ComponentHealthCheck describes the bounded probe that proves a resolved
// component actually runs. Command holds arguments passed to the resolved
// binary, never a shell string.
type ComponentHealthCheck struct {
	Command     []string `json:"command"`
	Description string   `json:"description"`
	TimeoutMS   int      `json:"timeout_ms,omitempty"`
}

// ComponentActions names the ActionSpecs that install, repair and verify one
// component. The specs live in the shared action catalog, so the UI and CLI
// read instructions from the same place as onboarding.
type ComponentActions struct {
	Install string `json:"install,omitempty"`
	Update  string `json:"update,omitempty"`
	Repair  string `json:"repair,omitempty"`
	Verify  string `json:"verify,omitempty"`
}

// ComponentArtifact declares one reviewed distribution artifact. The release
// stager pins the actual digest, size and file modes; an artifact with no
// SHA256 is explicitly unpinned and is never reported as verified. OS values
// follow substrate.HostOS (linux, macos, windows) and Arch is a GOARCH value.
// A single "any"/"any" artifact is the platform-agnostic fallback for a host
// package (the stager appends the platform executable suffix at stage time).
type ComponentArtifact struct {
	OS        string   `json:"os"`
	Arch      string   `json:"arch"`
	URL       string   `json:"url,omitempty"`
	SHA256    string   `json:"sha256,omitempty"`
	SizeBytes int64    `json:"size_bytes,omitempty"`
	Archive   string   `json:"archive,omitempty"`
	Files     []string `json:"files,omitempty"`
	License   string   `json:"license,omitempty"`
	Source    string   `json:"source"`
	Notes     string   `json:"notes,omitempty"`
}

// Pinned reports whether this artifact carries a verifiable digest.
func (a ComponentArtifact) Pinned() bool { return len(a.SHA256) == 64 }

// Component is the declared contract for one host component: what it is, why
// a transport needs it, the platform artifacts, the health probe and the
// guided actions. It is static data, never a live probe.
type Component struct {
	Name        string               `json:"name"`
	Title       string               `json:"title"`
	Kind        string               `json:"kind"`
	Reason      string               `json:"reason"`
	License     string               `json:"license"`
	Notice      string               `json:"notice,omitempty"`
	Artifacts   []ComponentArtifact  `json:"artifacts"`
	HealthCheck ComponentHealthCheck `json:"health_check"`
	Actions     ComponentActions     `json:"actions"`
	Notes       string               `json:"notes,omitempty"`
}

// ComponentRequirement declares that a transport needs a component. Required
// distinguishes a hard dependency from an optional enhancement (for example,
// ffmpeg only for recording or audio muxing).
type ComponentRequirement struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
	Reason   string `json:"reason,omitempty"`
}

// componentCatalogFile is the document shape of components.catalog.json. The
// schema names the files this package and the bundle host-tools stager both
// read; the notice is documentation, not behavior.
type componentCatalogFile struct {
	Schema     string      `json:"schema"`
	Notice     string      `json:"notice"`
	Components []Component `json:"components"`
}

// componentCatalogPath is the single declared source for the host components.
// The API's readiness read, the resolver guard and the desktop host-tools
// stager (bundle/stage-host-tools.mjs) all read this one file, so they cannot
// drift.
const componentCatalogPath = "components.catalog.json"

//go:embed components.catalog.json
var componentCatalogData []byte

var componentCatalog = mustLoadComponentCatalog()

func mustLoadComponentCatalog() []Component {
	var document componentCatalogFile
	if err := json.Unmarshal(componentCatalogData, &document); err != nil {
		panic("parse " + componentCatalogPath + ": " + err.Error())
	}
	if strings.TrimSpace(document.Schema) == "" {
		panic(componentCatalogPath + " has no schema")
	}
	if len(document.Components) == 0 {
		panic(componentCatalogPath + " declares no components")
	}
	return document.Components
}

// Components returns every declared host component in stable order.
func Components() []Component {
	out := make([]Component, len(componentCatalog))
	for i, component := range componentCatalog {
		copyOf := component
		copyOf.Artifacts = append([]ComponentArtifact(nil), component.Artifacts...)
		copyOf.HealthCheck.Command = append([]string(nil), component.HealthCheck.Command...)
		out[i] = copyOf
	}
	return out
}

// ComponentByName looks up one declared component.
func ComponentByName(name string) (Component, bool) {
	name = strings.TrimSpace(name)
	for _, component := range Components() {
		if component.Name == name {
			return component, true
		}
	}
	return Component{}, false
}

// HostToolComponentNames returns the host-tool component names in declared
// order. hosttools.Tools() is asserted equal to this list so the resolver and
// the component contract cannot drift.
func HostToolComponentNames() []string {
	out := make([]string, 0, len(componentCatalog))
	for _, component := range componentCatalog {
		if component.Kind == ComponentKindHostTool {
			out = append(out, component.Name)
		}
	}
	return out
}

// ComponentForHost selects the artifact matching one host OS and architecture.
// Exact OS/arch matches win over "any" wildcards; an unmatched host returns nil
// rather than guessing an incompatible binary.
func (c Component) ComponentForHost(hostOS, arch string) *ComponentArtifact {
	hostOS, arch = normalizeComponentToken(hostOS), normalizeComponentToken(arch)
	var wildcard *ComponentArtifact
	for i := range c.Artifacts {
		artifact := &c.Artifacts[i]
		artifactOS, artifactArch := normalizeComponentToken(artifact.OS), normalizeComponentToken(artifact.Arch)
		osMatch := artifactOS == "any" || artifactOS == hostOS
		archMatch := artifactArch == "any" || artifactArch == arch
		if !osMatch || !archMatch {
			continue
		}
		if artifactOS == hostOS && artifactArch == arch {
			copyOf := *artifact
			return &copyOf
		}
		if artifactOS == "any" && artifactArch == "any" && wildcard == nil {
			copyOf := *artifact
			wildcard = &copyOf
		}
	}
	return wildcard
}

// ValidateComponentRequirement checks that a transport's component requirement
// names a declared component. Called from profile validation so an unknown
// requirement fails conformance instead of silently resolving to a gap.
func ValidateComponentRequirement(requirement ComponentRequirement) string {
	name := strings.TrimSpace(requirement.Name)
	if _, ok := ComponentByName(name); !ok {
		return "unknown component " + name
	}
	if strings.TrimSpace(requirement.Reason) == "" {
		return "component requirement " + name + " has no reason"
	}
	return ""
}

// DeclaresComponent reports whether this transport requires the named component.
func (p Profile) DeclaresComponent(name string) bool {
	return slices.ContainsFunc(p.Components, func(requirement ComponentRequirement) bool {
		return requirement.Name == name
	})
}

func normalizeComponentToken(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}
