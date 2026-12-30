// Package windowsguest owns portable Windows guest orchestration for private
// native lifecycle recordings. It validates an approved case, enforces
// per-action human consent, records an append-only receipt/event contract and
// supports reboot-safe resume. It never installs software, injects input,
// dismisses security prompts or uploads recordings.
package windowsguest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/vrooli/api-core/windowsevidence"
)

const (
	CaseSchema            = "windows-lifecycle-case/v1"
	StateSchema           = "windows-lifecycle-state/v1"
	EventSchema           = "windows-lifecycle-event/v1"
	LabSchema             = "windows-lifecycle-lab/v1"
	GuestTarget           = "windows-x64"
	RecorderToolID        = "vrooli-windows-lifecycle-recorder"
	HostKindDisposableLab = "disposable_lab"
	HostKindOwnerLaptop   = "owner_laptop"
	ExistingMachineScope  = "vrooli_owned_only"
	WindowTargetsSchema   = "owned-window-targets/v1"
	MaxCaseBytes          = 64 << 10
	MaxEventBytes         = 4 << 20
	maxWitnesses          = 8
	maxActions            = 5
	maxPathBytes          = 260
	maxConsentScopes      = 8
)

var (
	idPattern              = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,63}$`)
	digestPattern          = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
	rolePattern            = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)
	winAbsolutePath        = regexp.MustCompile(`^[A-Za-z]:\\[A-Za-z0-9 _.-]+(?:\\[A-Za-z0-9 _.-]+)*$`)
	registryPattern        = regexp.MustCompile(`^HKCU\\Software\\[A-Za-z0-9 _.-]+(?:\\[A-Za-z0-9 _.-]+)*$`)
	machineRegistryPattern = regexp.MustCompile(`^HKLM\\Software\\[A-Za-z0-9 _.-]+(?:\\[A-Za-z0-9 _.-]+)*$`)
)

// RequiredConsents is the per-action human consent contract. Every scope is a
// separate interactive decision; none can be inferred or answered by tooling.
var RequiredConsents = map[string][]string{
	"install":   {"install", "license", "privileges", "filming", "trust"},
	"expansion": {"install", "license", "filming", "trust"},
	"update":    {"install", "license", "privileges", "filming", "trust"},
	"restore":   {"install", "license", "privileges", "filming", "trust"},
	"removal":   {"removal", "filming", "trust"},
}

// SupportedPrerequisites is the exact closed prerequisite vocabulary for a
// disposable clean lab. Owner laptops use OwnerLaptopPrerequisites instead.
var SupportedPrerequisites = []string{
	"clean_disposable_lab", "isolated_synthetic_data", "owner_capture",
	"owner_install", "owner_license", "owner_removal", "rollback_identity",
}

// OwnerLaptopPrerequisites is the exact closed prerequisite vocabulary for an
// existing owner laptop: the existing owner prerequisites without the false
// clean_disposable_lab assertion. Human per-action consents are unchanged.
var OwnerLaptopPrerequisites = []string{
	"isolated_synthetic_data", "owner_capture",
	"owner_install", "owner_license", "owner_removal", "rollback_identity",
}

var lifecycleKinds = map[string]bool{
	"install": true, "expansion": true, "update": true, "restore": true, "removal": true,
}

// FileIdentity binds an approved artifact to its exact bytes on the guest.
type FileIdentity struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// ApprovedAction is one recorder phase explicitly approved by the case.
type ApprovedAction struct {
	Kind      string   `json:"kind"`
	Witnesses []string `json:"witnesses"`
}

// ExistingMachine declares the exact Vrooli-owned scope on an owner's
// non-empty personal Windows laptop. It never turns the device into a
// disposable lab: outside-scope personal paths, profiles and registration are
// baselined and required to remain unchanged.
type ExistingMachine struct {
	Scope                   string         `json:"scope"`
	SourceApp               FileIdentity   `json:"source_app"`
	PriorInstallerDigest    string         `json:"prior_installer_digest"`
	RecoverableBaseline     FileIdentity   `json:"recoverable_baseline"`
	OwnedTargets            []string       `json:"owned_targets"`
	OwnedWindowTargets      []FileIdentity `json:"owned_window_targets"`
	AppProfilePaths         []string       `json:"app_profile_paths,omitempty"`
	ProfilePaths            []string       `json:"profile_paths"`
	PreservedPaths          []string       `json:"preserved_paths"`
	PreservedRegistration   []string       `json:"preserved_registration_probes"`
	OwnedRegistrationProbes []string       `json:"owned_registration_probes,omitempty"`
	PriorAllUsersInstall    bool           `json:"prior_all_users_install,omitempty"`
}

// ApprovedCase is the immutable approved input for one private qualification.
type ApprovedCase struct {
	SchemaVersion       string           `json:"schema_version"`
	HostKind            string           `json:"host_kind"`
	Scenario            string           `json:"scenario"`
	RunID               string           `json:"run_id"`
	SyntheticProfile    string           `json:"synthetic_profile"`
	Target              string           `json:"target"`
	ReleaseID           string           `json:"release_id"`
	ReleaseVersion      string           `json:"release_version"`
	PriorVersion        string           `json:"prior_version,omitempty"`
	Subject             string           `json:"subject"`
	Prerequisites       []string         `json:"prerequisites"`
	Installer           FileIdentity     `json:"installer"`
	RollbackImage       FileIdentity     `json:"rollback_image"`
	LabRoot             string           `json:"lab_root"`
	DataRoot            string           `json:"data_root"`
	PersonalInstallPath []string         `json:"personal_install_paths"`
	AssociationProbes   []string         `json:"association_probes"`
	ExistingMachine     *ExistingMachine `json:"existing_machine,omitempty"`
	Actions             []ApprovedAction `json:"actions"`
}

// LoadCase reads bounded strict JSON and validates the approved contract.
func LoadCase(path string) (ApprovedCase, []byte, string, error) {
	raw, err := readBoundedRegular(path, MaxCaseBytes)
	if err != nil {
		return ApprovedCase{}, nil, "", fmt.Errorf("read approved case: %w", err)
	}
	value, err := DecodeCase(raw)
	if err != nil {
		return ApprovedCase{}, nil, "", err
	}
	return value, raw, digestBytes(raw), nil
}

// DecodeCase strictly parses case JSON with unknown, duplicate, ambiguous and
// trailing fields refused by the shared evidence strict decoder.
func DecodeCase(raw []byte) (ApprovedCase, error) {
	var value ApprovedCase
	if err := windowsevidence.DecodeStrictJSONLimit(raw, MaxCaseBytes, &value); err != nil {
		return ApprovedCase{}, fmt.Errorf("decode approved case: %w", err)
	}
	if err := ValidateCase(value); err != nil {
		return ApprovedCase{}, err
	}
	return value, nil
}

// ValidateCase checks every static rule before the guest touches any artifact.
func ValidateCase(c ApprovedCase) error {
	if c.SchemaVersion != CaseSchema {
		return fmt.Errorf("case schema_version must be %q", CaseSchema)
	}
	if c.HostKind != HostKindDisposableLab && c.HostKind != HostKindOwnerLaptop {
		return fmt.Errorf("case host_kind must be %q or %q", HostKindDisposableLab, HostKindOwnerLaptop)
	}
	if !idPattern.MatchString(c.Scenario) || !idPattern.MatchString(c.RunID) || !idPattern.MatchString(c.SyntheticProfile) {
		return fmt.Errorf("scenario, run_id and synthetic_profile must be lowercase identifiers")
	}
	if c.Target != GuestTarget {
		return fmt.Errorf("case target must be %q", GuestTarget)
	}
	if !idPattern.MatchString(c.Subject) {
		return fmt.Errorf("case subject must be an explicit lowercase identifier")
	}
	if err := validatePrerequisites(c.Prerequisites, c.HostKind); err != nil {
		return err
	}
	if !isSyntheticProfile(c.SyntheticProfile) {
		return fmt.Errorf("synthetic_profile must identify a private synthetic lab profile")
	}
	if len(c.ReleaseID) < 2 || len(c.ReleaseID) > 64 || len(c.ReleaseVersion) < 1 || len(c.ReleaseVersion) > 32 ||
		strings.ContainsAny(c.ReleaseID+c.ReleaseVersion, "\x00\r\n/\\") {
		return fmt.Errorf("release_id or release_version is invalid")
	}
	if err := validateFileIdentity("installer", c.Installer); err != nil {
		return err
	}
	if err := validateFileIdentity("rollback_image", c.RollbackImage); err != nil {
		return err
	}
	if samePath(c.Installer.Path, c.RollbackImage.Path) || c.Installer.SHA256 == c.RollbackImage.SHA256 {
		return fmt.Errorf("installer and rollback_image must be distinct identities")
	}
	if err := validateWindowsPath("lab_root", c.LabRoot); err != nil {
		return err
	}
	if err := validateWindowsPath("data_root", c.DataRoot); err != nil {
		return err
	}
	if !sameOrChildPath(c.LabRoot, c.DataRoot) || strings.EqualFold(filepath.Clean(c.LabRoot), filepath.Clean(c.DataRoot)) {
		return fmt.Errorf("data_root must be a child of lab_root")
	}
	if len(c.PersonalInstallPath) > 16 {
		return fmt.Errorf("personal_install_paths is bounded to 16 entries")
	}
	for _, path := range c.PersonalInstallPath {
		if err := validateWindowsPath("personal_install_paths", path); err != nil {
			return err
		}
		if samePath(path, c.DataRoot) || sameOrChildPath(path, c.LabRoot) {
			return fmt.Errorf("personal_install_paths cannot overlap the disposable lab")
		}
	}
	if len(c.AssociationProbes) > 16 {
		return fmt.Errorf("association_probes is bounded to 16 entries")
	}
	for _, probe := range c.AssociationProbes {
		if !registryPattern.MatchString(probe) {
			if strings.HasPrefix(strings.ToUpper(probe), `HKLM\`) || strings.HasPrefix(strings.ToUpper(probe), `HKCR\`) {
				return fmt.Errorf("association probe must be per-user HKCU\\Software; machine-wide registry scopes are refused")
			}
			return fmt.Errorf("association probe must be an exact HKCU\\Software registry key")
		}
	}
	if len(c.Actions) == 0 || len(c.Actions) > maxActions {
		return fmt.Errorf("case must approve 1-%d lifecycle actions", maxActions)
	}
	seen := map[string]bool{}
	for index, action := range c.Actions {
		if !lifecycleKinds[action.Kind] || seen[action.Kind] {
			return fmt.Errorf("action %d has an invalid or duplicated kind", index)
		}
		seen[action.Kind] = true
		if index == 0 && action.Kind != "install" {
			return fmt.Errorf("install must be the first approved action")
		}
		if index > 0 && action.Kind == "install" {
			return fmt.Errorf("install may only appear once at the start")
		}
		if len(action.Witnesses) == 0 || len(action.Witnesses) > maxWitnesses {
			return fmt.Errorf("action %q must declare 1-%d witnesses", action.Kind, maxWitnesses)
		}
		for _, witness := range action.Witnesses {
			if err := validateWitness(witness, action.Kind, c); err != nil {
				return err
			}
		}
	}
	if !seen["install"] {
		return fmt.Errorf("an install action is required")
	}
	if seen["update"] {
		if c.PriorVersion == "" || c.PriorVersion == c.ReleaseVersion || strings.ContainsAny(c.PriorVersion, "\x00\r\n/\\") || len(c.PriorVersion) > 32 {
			return fmt.Errorf("update requires a distinct prior_version")
		}
	} else if c.PriorVersion != "" && c.PriorVersion == c.ReleaseVersion {
		return fmt.Errorf("prior_version must differ from release_version")
	}
	switch c.HostKind {
	case HostKindDisposableLab:
		if c.ExistingMachine != nil {
			return fmt.Errorf("disposable_lab case must not carry existing_machine scope")
		}
	case HostKindOwnerLaptop:
		if c.ExistingMachine == nil {
			return fmt.Errorf("owner_laptop case requires explicit existing_machine scope")
		}
		if err := validateExistingMachine(c, *c.ExistingMachine, seen); err != nil {
			return err
		}
	}
	return nil
}

func validateExistingMachine(c ApprovedCase, m ExistingMachine, seenActions map[string]bool) error {
	if m.Scope != ExistingMachineScope {
		return fmt.Errorf("existing_machine.scope must be %q", ExistingMachineScope)
	}
	if c.PriorVersion == "" || c.PriorVersion == c.ReleaseVersion || strings.ContainsAny(c.PriorVersion, "\x00\r\n/\\") || len(c.PriorVersion) > 32 {
		return fmt.Errorf("owner_laptop requires a declared distinct prior_version")
	}
	if err := validateFileIdentity("existing_machine.source_app", m.SourceApp); err != nil {
		return err
	}
	if !digestPattern.MatchString(m.PriorInstallerDigest) {
		return fmt.Errorf("existing_machine.prior_installer_digest must be sha256:<64 lowercase hex>")
	}
	if m.PriorInstallerDigest == c.Installer.SHA256 || m.PriorInstallerDigest == c.RollbackImage.SHA256 || m.PriorInstallerDigest == m.RecoverableBaseline.SHA256 {
		return fmt.Errorf("existing_machine.prior_installer_digest must differ from the approved installer, rollback image and baseline")
	}
	if err := validateFileIdentity("existing_machine.recoverable_baseline", m.RecoverableBaseline); err != nil {
		return err
	}
	if m.RecoverableBaseline.SHA256 == c.Installer.SHA256 || m.RecoverableBaseline.SHA256 == c.RollbackImage.SHA256 ||
		samePath(m.RecoverableBaseline.Path, c.Installer.Path) || samePath(m.RecoverableBaseline.Path, c.RollbackImage.Path) ||
		samePath(m.RecoverableBaseline.Path, m.SourceApp.Path) {
		return fmt.Errorf("existing_machine.recoverable_baseline must be distinct from the installer, rollback image and source app")
	}
	if len(m.OwnedTargets) == 0 || len(m.OwnedTargets) > 8 {
		return fmt.Errorf("existing_machine.owned_targets must list 1-8 exact Vrooli-owned paths")
	}
	for i, target := range m.OwnedTargets {
		if err := validateWindowsPath("existing_machine.owned_targets", target); err != nil {
			return err
		}
		if overlapPaths(target, c.Installer.Path) {
			return fmt.Errorf("existing_machine.owned_targets cannot include the installer file or its folder; installer capture uses the exact case.Installer identity only")
		}
		if sameOrChildPath(target, c.LabRoot) || sameOrChildPath(c.LabRoot, target) {
			return fmt.Errorf("owned target cannot overlap the evidence data root")
		}
		for j := 0; j < i; j++ {
			if overlapPaths(target, m.OwnedTargets[j]) {
				return fmt.Errorf("existing_machine.owned_targets must not overlap each other")
			}
		}
	}
	if !underAnyTarget(m.OwnedTargets, m.SourceApp.Path) {
		return fmt.Errorf("existing_machine.source_app must be an exact file inside an approved owned target")
	}
	if len(m.OwnedWindowTargets) == 0 || len(m.OwnedWindowTargets) > 16 {
		return fmt.Errorf("existing_machine.owned_window_targets must list 1-16 approved window targets")
	}
	seenWindowPaths := map[string]bool{}
	installerWindowFound := false
	for _, target := range m.OwnedWindowTargets {
		if err := validateFileIdentity("existing_machine.owned_window_targets", target); err != nil {
			return err
		}
		if !strings.HasSuffix(strings.ToLower(target.Path), ".exe") {
			return fmt.Errorf("existing_machine.owned_window_targets must name exact .exe executable files")
		}
		key := normalizeWindows(target.Path)
		if seenWindowPaths[key] {
			return fmt.Errorf("existing_machine.owned_window_targets cannot duplicate an approved executable path")
		}
		seenWindowPaths[key] = true
		if samePath(target.Path, c.Installer.Path) {
			if target.SHA256 != c.Installer.SHA256 || target.Bytes != c.Installer.Bytes {
				return fmt.Errorf("installer capture window must match the exact case.Installer path, digest and byte count")
			}
			if overlapsAny(c.PersonalInstallPath, target.Path) || overlapsAny(m.PreservedPaths, target.Path) || overlapsAny(m.ProfilePaths, target.Path) {
				return fmt.Errorf("installer capture window cannot overlap outside-scope personal or profile paths")
			}
			installerWindowFound = true
			continue
		}
		if !underAnyTarget(m.OwnedTargets, target.Path) {
			return fmt.Errorf("existing_machine.owned_window_targets must be inside an approved owned target or exactly match the case.Installer identity (arbitrary folders are refused)")
		}
		if target.SHA256 == c.Installer.SHA256 {
			return fmt.Errorf("application window target digest must differ from the approved installer identity")
		}
	}
	for name, values := range map[string][]string{
		"profile_paths": m.ProfilePaths, "preserved_paths": m.PreservedPaths,
		"preserved_registration_probes": m.PreservedRegistration,
		"owned_registration_probes":     m.OwnedRegistrationProbes,
	} {
		if len(values) > 16 {
			return fmt.Errorf("existing_machine.%s is bounded to 16 entries", name)
		}
	}
	for name, values := range map[string][]string{
		"profile_paths": m.ProfilePaths, "preserved_paths": m.PreservedPaths,
	} {
		for _, path := range values {
			if err := validateWindowsPath("existing_machine."+name, path); err != nil {
				return err
			}
			for _, target := range m.OwnedTargets {
				if overlapPaths(path, target) {
					return fmt.Errorf("existing_machine.%s cannot overlap an owned target", name)
				}
			}
			if overlapPaths(path, c.LabRoot) {
				return fmt.Errorf("existing_machine.%s cannot overlap the evidence data root", name)
			}
			for _, personal := range c.PersonalInstallPath {
				if overlapPaths(path, personal) {
					return fmt.Errorf("existing_machine.%s cannot overlap personal_install_paths", name)
				}
			}
		}
	}
	for _, personal := range c.PersonalInstallPath {
		for _, target := range m.OwnedTargets {
			if overlapPaths(personal, target) {
				return fmt.Errorf("personal_install_paths cannot overlap an owned target")
			}
		}
	}
	if len(m.AppProfilePaths) > 8 {
		return fmt.Errorf("existing_machine.app_profile_paths is bounded to 8 entries")
	}
	for _, path := range m.AppProfilePaths {
		if err := validateWindowsPath("existing_machine.app_profile_paths", path); err != nil {
			return err
		}
		for _, target := range m.OwnedTargets {
			if overlapPaths(path, target) {
				return fmt.Errorf("existing_machine.app_profile_paths cannot overlap an owned target")
			}
		}
		if overlapPaths(path, c.LabRoot) {
			return fmt.Errorf("existing_machine.app_profile_paths cannot overlap the evidence data root")
		}
		for _, other := range append(append(append([]string(nil), m.ProfilePaths...), m.PreservedPaths...), c.PersonalInstallPath...) {
			if overlapPaths(path, other) {
				return fmt.Errorf("existing_machine.app_profile_paths must stay disjoint from protected sentinels and personal paths")
			}
		}
		for _, identity := range []FileIdentity{c.Installer, c.RollbackImage, m.SourceApp, m.RecoverableBaseline} {
			if overlapPaths(path, identity.Path) {
				return fmt.Errorf("existing_machine.app_profile_paths cannot overlap approved artifacts or source app")
			}
		}
		for _, target := range m.OwnedWindowTargets {
			if overlapPaths(path, target.Path) {
				return fmt.Errorf("existing_machine.app_profile_paths cannot overlap approved window targets")
			}
		}
	}
	for _, probe := range m.PreservedRegistration {
		if !machineRegistryPattern.MatchString(probe) {
			return fmt.Errorf("existing_machine.preserved_registration_probes must be exact HKLM\\Software registry keys")
		}
	}
	for _, probe := range m.OwnedRegistrationProbes {
		if !machineRegistryPattern.MatchString(probe) {
			return fmt.Errorf("existing_machine.owned_registration_probes must be exact HKLM\\Software registry keys")
		}
	}
	if m.PriorAllUsersInstall && len(m.OwnedRegistrationProbes) == 0 {
		return fmt.Errorf("prior_all_users_install requires an explicit owned_registration_probes baseline")
	}
	if !seenActions["install"] {
		return fmt.Errorf("owner_laptop acceptance requires an approved install action")
	}
	return validateOwnerActions(c, m, installerWindowFound)
}

func overlapAnyPath(values []string, path string) bool {
	for _, value := range values {
		if overlapPaths(value, path) {
			return true
		}
	}
	return false
}

func overlapsAny(values []string, path string) bool { return overlapAnyPath(values, path) }

// OwnerInstallApplicationTarget returns the exact approved post-install
// application_executable identity pinned by the install action witness. The
// path is inside an owned target and may not exist before installation; its
// SHA-256 is the expected post-install hash.
func OwnerInstallApplicationTarget(c ApprovedCase) (FileIdentity, error) {
	if c.HostKind != HostKindOwnerLaptop || c.ExistingMachine == nil {
		return FileIdentity{}, fmt.Errorf("owner install application target requires an owner_laptop case")
	}
	var install *ApprovedAction
	for i := range c.Actions {
		if c.Actions[i].Kind == "install" {
			install = &c.Actions[i]
			break
		}
	}
	if install == nil {
		return FileIdentity{}, fmt.Errorf("owner_laptop case lacks an install action")
	}
	roles, err := actionWitnessRoles(*install)
	if err != nil {
		return FileIdentity{}, err
	}
	appPath := roles["application_executable"]
	if appPath == "" || appPath == "absent" {
		return FileIdentity{}, fmt.Errorf("owner_laptop install requires an application_executable=<path> witness")
	}
	if samePath(appPath, c.Installer.Path) {
		return FileIdentity{}, fmt.Errorf("install application_executable cannot be the installer executable")
	}
	for _, target := range c.ExistingMachine.OwnedWindowTargets {
		if !samePath(target.Path, appPath) {
			continue
		}
		if !underAnyTarget(c.ExistingMachine.OwnedTargets, target.Path) || target.SHA256 == c.Installer.SHA256 {
			return FileIdentity{}, fmt.Errorf("install application_executable target must be an approved owned-target application identity distinct from the installer")
		}
		if samePath(target.Path, c.ExistingMachine.SourceApp.Path) {
			return FileIdentity{}, fmt.Errorf("install application_executable target must be a new post-install path distinct from source_app")
		}
		sourceRoot := rootContaining(c.ExistingMachine.OwnedTargets, c.ExistingMachine.SourceApp.Path)
		targetRoot := rootContaining(c.ExistingMachine.OwnedTargets, target.Path)
		if sourceRoot == "" || targetRoot == "" || samePath(sourceRoot, targetRoot) || overlapPaths(sourceRoot, targetRoot) {
			return FileIdentity{}, fmt.Errorf("future install root must differ from the existing verified source root")
		}
		return target, nil
	}
	return FileIdentity{}, fmt.Errorf("install application_executable witness path must be pinned in existing_machine.owned_window_targets")
}

func actionWitnessRoles(action ApprovedAction) (map[string]string, error) {
	roles := map[string]string{}
	for _, witness := range action.Witnesses {
		role, target, ok := strings.Cut(witness, "=")
		if !ok || role == "" || target == "" {
			return nil, fmt.Errorf("witness %q must use role=path or role=absent", witness)
		}
		if _, duplicate := roles[role]; duplicate {
			return nil, fmt.Errorf("action %q duplicates witness role %q", action.Kind, role)
		}
		roles[role] = target
	}
	return roles, nil
}

func validateOwnerActions(c ApprovedCase, m ExistingMachine, installerWindowFound bool) error {
	for _, action := range c.Actions {
		roles, err := actionWitnessRoles(action)
		if err != nil {
			return err
		}
		allowed := ownerActionArtifactRoles[action.Kind]
		for role := range roles {
			if !allowed[role] {
				return fmt.Errorf("owner_laptop action %q does not allow witness role %q (cross-kind evidence refused)", action.Kind, role)
			}
		}
		for _, target := range roles {
			if target == "absent" {
				continue
			}
			if overlapsAny(c.PersonalInstallPath, target) || overlapsAny(m.PreservedPaths, target) {
				return fmt.Errorf("owner_laptop action %q witness cannot touch outside-scope personal paths", action.Kind)
			}
		}
		switch action.Kind {
		case "install", "update", "expansion", "restore":
			saved := roles["saved_work"]
			if saved == "" || saved == "absent" {
				return fmt.Errorf("owner_laptop %s action requires saved_work=<path> in an app-owned test profile", action.Kind)
			}
			if !underAnyTarget(m.AppProfilePaths, saved) {
				return fmt.Errorf("owner_laptop %s saved_work must be inside existing_machine.app_profile_paths (app-owned test profile)", action.Kind)
			}
		}
		switch action.Kind {
		case "install":
			appPath := roles["application_executable"]
			if appPath == "" || appPath == "absent" {
				return fmt.Errorf("owner_laptop install action requires application_executable=<path>")
			}
			if !installerWindowFound {
				return fmt.Errorf("owner_laptop install requires the exact case.Installer identity in owned_window_targets as the installer capture window")
			}
			if installerPath, ok := roles["installer"]; ok && (installerPath == "absent" || !samePath(installerPath, c.Installer.Path)) {
				return fmt.Errorf("owner_laptop install installer witness must equal the approved case.Installer path")
			}
			target, err := OwnerInstallApplicationTarget(c)
			if err != nil {
				return err
			}
			if !samePath(target.Path, appPath) {
				return fmt.Errorf("owner_laptop install application witness does not match the pinned post-install target")
			}
		case "update":
			if roles["update_artifact"] == "" || roles["update_artifact"] == "absent" {
				return fmt.Errorf("owner_laptop update action requires update_artifact=<path>")
			}
			if samePath(roles["update_artifact"], c.Installer.Path) {
				return fmt.Errorf("owner_laptop update_artifact must not reuse the install installer path")
			}
			appPath := roles["application_executable"]
			if appPath == "" || appPath == "absent" {
				return fmt.Errorf("owner_laptop update action requires application_executable=<path>")
			}
			found := false
			for _, target := range m.OwnedWindowTargets {
				if samePath(target.Path, appPath) && underAnyTarget(m.OwnedTargets, target.Path) && !samePath(target.Path, c.Installer.Path) {
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("owner_laptop update application_executable must match an approved owned-target window target")
			}
		case "restore":
			if roles["restore_source"] == "" || !samePath(roles["restore_source"], c.RollbackImage.Path) {
				return fmt.Errorf("owner_laptop restore_source must match the approved rollback image")
			}
		case "removal":
			if roles["application_executable"] != "absent" {
				return fmt.Errorf("owner_laptop removal requires application_executable=absent")
			}
			unrelated := roles["unrelated_data"]
			if unrelated == "" || unrelated == "absent" {
				return fmt.Errorf("owner_laptop removal requires an unrelated_data=<path> witness")
			}
			if samePath(unrelated, c.Installer.Path) || samePath(unrelated, c.RollbackImage.Path) ||
				overlapAnyPath(m.OwnedTargets, unrelated) || overlapsAny(c.PersonalInstallPath, unrelated) || overlapsAny(m.PreservedPaths, unrelated) {
				return fmt.Errorf("owner_laptop removal cannot claim the installer, owned targets or outside-scope personal data as unrelated_data")
			}
		}
	}
	return nil
}

func overlapPaths(a, b string) bool {
	return sameOrChildPath(a, b) || sameOrChildPath(b, a)
}

func underAnyTarget(targets []string, path string) bool {
	for _, target := range targets {
		if sameOrChildPath(target, path) {
			return true
		}
	}
	return false
}

// PreservedProbes returns the exact registry baseline that must remain
// unchanged on an owner host (per-user probes plus declared outside-scope
// machine registration). Disposable labs use only the per-user probes.
func PreservedProbes(c ApprovedCase) []string {
	probes := append([]string(nil), c.AssociationProbes...)
	if c.HostKind == HostKindOwnerLaptop && c.ExistingMachine != nil {
		probes = append(probes, c.ExistingMachine.PreservedRegistration...)
	}
	return probes
}

func validatePrerequisites(values []string, hostKind string) error {
	allowed := SupportedPrerequisites
	label := HostKindDisposableLab
	if hostKind == HostKindOwnerLaptop {
		allowed = OwnerLaptopPrerequisites
		label = HostKindOwnerLaptop
		if containsString(values, "clean_disposable_lab") {
			return fmt.Errorf("owner_laptop must not assert clean_disposable_lab; use the dedicated owner laptop prerequisites")
		}
	}
	if len(values) != len(allowed) {
		return fmt.Errorf("case prerequisites must list the exact supported owner prerequisites for %s", label)
	}
	seen := map[string]bool{}
	for _, value := range values {
		if !containsString(allowed, value) || seen[value] {
			return fmt.Errorf("unsupported, duplicated or missing approval prerequisite for %s", label)
		}
		seen[value] = true
	}
	for _, required := range allowed {
		if !seen[required] {
			return fmt.Errorf("missing approval prerequisite %q", required)
		}
	}
	return nil
}

func isSyntheticProfile(value string) bool {
	lower := strings.ToLower(value)
	for _, marker := range []string{"synthetic", "guest", "disposable", "lab"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func validateFileIdentity(name string, value FileIdentity) error {
	if err := validateWindowsPath(name+".path", value.Path); err != nil {
		return err
	}
	if !digestPattern.MatchString(value.SHA256) {
		return fmt.Errorf("%s.sha256 must be sha256:<64 lowercase hex>", name)
	}
	if value.Bytes <= 0 || value.Bytes > 16<<30 {
		return fmt.Errorf("%s.bytes must be a positive bounded size", name)
	}
	return nil
}

func validateWitness(value, kind string, c ApprovedCase) error {
	role, target, ok := strings.Cut(value, "=")
	if !ok || !rolePattern.MatchString(role) || target == "" {
		return fmt.Errorf("witness %q must use role=path or role=absent", value)
	}
	if target == "absent" {
		if kind != "removal" || role != "application_executable" {
			return fmt.Errorf("witness %q may only mark application_executable absent for removal", value)
		}
		return nil
	}
	if err := validateWindowsPath("witness", target); err != nil {
		return err
	}
	if kind == "restore" && role == "restore_source" && !samePath(target, c.RollbackImage.Path) {
		return fmt.Errorf("restore_source must name the approved rollback image")
	}
	return nil
}

func validateWindowsPath(name, value string) error {
	if value == "" || value != strings.TrimSpace(value) || len(value) > maxPathBytes ||
		strings.ContainsAny(value, "\x00\r\n") {
		return fmt.Errorf("%s is empty, unbounded or contains control characters", name)
	}
	if strings.Contains(value, ":") && len(value) > 2 && strings.Contains(value[2:], ":") {
		return fmt.Errorf("%s cannot contain alternate streams", name)
	}
	if !winAbsolutePath.MatchString(value) {
		return fmt.Errorf("%s must be an absolute Windows drive path without traversal", name)
	}
	lower := strings.ToLower(value)
	for _, forbidden := range []string{`\\.\`, `\\?\`, `\workspace\`, `\repos\`, `\.git\`} {
		if strings.Contains(lower, forbidden) {
			return fmt.Errorf("%s cannot reference host or workspace locations", name)
		}
	}
	parts := strings.Split(value[3:], `\`)
	for _, part := range parts {
		if part == ".." || part == "." {
			return fmt.Errorf("%s cannot contain path traversal", name)
		}
	}
	return nil
}

func normalizeWindows(value string) string {
	return strings.ToLower(strings.TrimRight(strings.ReplaceAll(value, "/", `\`), `\`))
}

func samePath(a, b string) bool { return normalizeWindows(a) == normalizeWindows(b) }

func sameOrChildPath(parent, child string) bool {
	p, c := normalizeWindows(parent), normalizeWindows(child)
	return c == p || strings.HasPrefix(c, p+`\`)
}

func digestBytes(raw []byte) string {
	sum := sha256.Sum256(raw)
	return "sha256:" + hex.EncodeToString(sum[:])
}

func readBoundedRegular(path string, max int64) ([]byte, error) {
	info, err := lstatRegular(path, max)
	if err != nil {
		return nil, err
	}
	_ = info
	return readRegular(path, max)
}

// Host is the guest boundary. Production uses Windows-safe implementations;
// focused Linux tests drive the same state machine with a fake host.
type Host interface {
	Platform() (string, string)
	// CheckHost verifies host-kind prerequisites: a clean approved disposable
	// lab marker for disposable_lab, or an existing non-reparse Vrooli-owned
	// target for owner_laptop. Elevated or non-interactive sessions must be
	// refused by callers.
	CheckHost(c ApprovedCase) error
	Interactive() (bool, error)
	Elevated() (bool, error)
	SecurityPromptVisible() (bool, error)
	FileIdentity(path string) (string, int64, error)
	PersonalInstallPresent(path string) (bool, error)
	DirectoryFootprint(root string) (int64, error)
	DiskFree(root string) (int64, error)
	Associations(probes []string) (string, error)
	// PathSetDigest hashes the observed identity/content of the declared paths
	// without following reparse points. Used for preservation baselines and
	// owned-target outcome evidence.
	PathSetDigest(paths []string) (string, error)
	RunRecorder(request RecorderRequest) error
}

// Prompter asks one human consent decision. It must never auto-answer.
type Prompter interface {
	Confirm(action, scope, prompt string) (bool, error)
}

// RecorderRequest is the exact reviewed recorder invocation.
type RecorderRequest struct {
	Recorder, FFmpeg, Ffprobe string
	OutputDir                 string
	HostKind                  string
	Scenario, ReleaseID       string
	ReleaseVersion, Profile   string
	PriorVersion              string
	GuestSubject              string
	GuestCaseDigest           string
	RunID, Kind, ReleasePath  string
	Witnesses                 []string
	OwnedWindowOnly           bool
	WindowIdentityPath        string
}

// Focused verification interfaces keep filesystem/media failures injectable.
type Runtime struct {
	Now         func() time.Time
	Host        Host
	Prompter    Prompter
	Recorder    string
	FFmpeg      string
	Ffprobe     string
	StateDir    string
	EvidenceDir string
	// StorageSampleInterval overrides the default 1s drive free-space cadence;
	// non-positive values use the default. Observation is bounded aggregate only.
	StorageSampleInterval time.Duration
	// OwnedWindowOnly restricts capture to verified application windows listed
	// in WindowIdentityPath; the recorder never runs desktop gdigrab in this mode.
	OwnedWindowOnly    bool
	WindowIdentityPath string
	VerifyRecording    func(c ApprovedCase, action ApprovedAction, receipt RecordingReceipt) error
	// OnActionComplete lets a focused test simulate power loss immediately
	// after the durable receipt for one action. Production leaves it nil.
	OnActionComplete func(kind string) error
}

type RecordingReceipt struct {
	Kind       string `json:"kind"`
	SHA256     string `json:"sha256"`
	Bytes      int64  `json:"bytes"`
	DurationMs int64  `json:"duration_ms"`
	Width      int    `json:"width"`
	Height     int    `json:"height"`
}
