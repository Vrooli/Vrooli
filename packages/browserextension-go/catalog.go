package browserextension

// First-party Vrooli scenario extensions that a managed browser run may use by
// default. Third-party extensions and extensions installed in a person's own
// Chrome remain opt-in. Each exact ID is paired with the complete permission
// set the extension manifest declares; Device Control rejects anything outside
// that allowlist.
//
// The catalog entries are generated from each scenario's real extension
// manifest and vrooli-extension.json by `go generate ./...` in this package.
// Edit those source files, then regenerate; never hand-edit the allowlist.
//
//go:generate go run ./cmd/cataloggen
const SecretsManagerExtensionID = "glkbmfelkldgpbiogkcbagnifkiedgkb"

type ExtensionInterface struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

type BuiltInExtension struct {
	Popup           bool                `json:"popup"`
	BuildID         string              `json:"-"`
	ArtifactSHA256  string              `json:"-"`
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Description     string              `json:"description,omitempty"`
	Version         string              `json:"version,omitempty"`
	Scenario        string              `json:"scenario,omitempty"`
	Permissions     []string            `json:"permissions"`
	HostPermissions []string            `json:"host_permissions"`
	Icon            string              `json:"-"`
	Interface       *ExtensionInterface `json:"-"`
}

// InHouseExtensionPermissions returns a detached map of exact extension IDs to
// the permissions and host patterns approved for each first-party extension.
func InHouseExtensionPermissions() map[string][]string {
	permissions := make(map[string][]string, len(InHouseExtensions))
	for _, extension := range InHouseExtensions {
		values := make([]string, 0, len(extension.Permissions)+len(extension.HostPermissions))
		values = append(values, extension.Permissions...)
		values = append(values, extension.HostPermissions...)
		permissions[extension.ID] = values
	}
	return permissions
}

// InHouseExtensionIDs returns the ordered first-party extension allowlist.
func InHouseExtensionIDs() []string {
	ids := make([]string, 0, len(InHouseExtensions))
	for _, extension := range InHouseExtensions {
		ids = append(ids, extension.ID)
	}
	return ids
}
