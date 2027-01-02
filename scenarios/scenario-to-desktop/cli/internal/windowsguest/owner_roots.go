package windowsguest

import "fmt"

// OwnerPathObservation is the read-only observation of one approved path leaf.
// WindowsHost derives it from Lstat and file attributes without writing or
// changing anything; focused Linux tests drive the same portable validator.
type OwnerPathObservation struct {
	Exists       bool
	IsDir        bool
	Reparse      bool
	Hidden       bool
	ParentExists bool
	ParentHidden bool
}

// OwnerPathProbe reports one path observation and refuses any unsafe path
// component before returning.
type OwnerPathProbe interface {
	ObserveOwnerPath(path string) (OwnerPathObservation, error)
}

// OwnerRootPlan is the exact install-root plan for an owner laptop case:
// the verified existing source root and the single pinned future install root
// for the install application_executable.
type OwnerRootPlan struct {
	SourceRoot        string
	FutureInstallRoot string
	FutureAppPath     string
	OwnedTargets      []string
}

func rootContaining(targets []string, path string) string {
	for _, target := range targets {
		if sameOrChildPath(target, path) {
			return target
		}
	}
	return ""
}

// OwnerInstallRootPlan resolves which owned root contains the verified source
// app and which single owned root is the pinned future install destination.
func OwnerInstallRootPlan(c ApprovedCase) (OwnerRootPlan, error) {
	if c.HostKind != HostKindOwnerLaptop || c.ExistingMachine == nil {
		return OwnerRootPlan{}, fmt.Errorf("owner install root plan requires an owner_laptop case")
	}
	future, err := OwnerInstallApplicationTarget(c)
	if err != nil {
		return OwnerRootPlan{}, err
	}
	m := c.ExistingMachine
	sourceRoot := rootContaining(m.OwnedTargets, m.SourceApp.Path)
	if sourceRoot == "" {
		return OwnerRootPlan{}, fmt.Errorf("existing verified source app is not inside an approved owned target root")
	}
	futureRoot := rootContaining(m.OwnedTargets, future.Path)
	if futureRoot == "" {
		return OwnerRootPlan{}, fmt.Errorf("pinned install application_executable is not inside an approved owned target root")
	}
	if samePath(sourceRoot, futureRoot) || overlapPaths(sourceRoot, futureRoot) {
		return OwnerRootPlan{}, fmt.Errorf("future install root must differ from the existing verified source root")
	}
	if samePath(futureRoot, future.Path) {
		return OwnerRootPlan{}, fmt.Errorf("future install root must be a destination directory, not the executable path")
	}
	return OwnerRootPlan{
		SourceRoot: sourceRoot, FutureInstallRoot: futureRoot,
		FutureAppPath: future.Path, OwnedTargets: append([]string(nil), m.OwnedTargets...),
	}, nil
}

func observeOwnerPath(probe OwnerPathProbe, path, label string) (OwnerPathObservation, error) {
	obs, err := probe.ObserveOwnerPath(path)
	if err != nil {
		return OwnerPathObservation{}, fmt.Errorf("%s protection refused: %w", label, err)
	}
	if obs.Reparse {
		return OwnerPathObservation{}, fmt.Errorf("%s cannot be a reparse point or symlink", label)
	}
	if obs.Hidden {
		return OwnerPathObservation{}, fmt.Errorf("%s cannot be hidden", label)
	}
	return obs, nil
}

// OwnerPhaseHost is the optional phase-aware extension of Host. Host adapters
// that track owner roots implement it so preflight and completion can use the
// same portable root validator with the correct lifecycle phase.
type OwnerPhaseHost interface {
	CheckOwnerHostPhase(c ApprovedCase, phase OwnerRootPhase) error
}

func checkOwnerHostPhase(c ApprovedCase, host Host, phase OwnerRootPhase) error {
	if c.HostKind != HostKindOwnerLaptop {
		return host.CheckHost(c)
	}
	if phased, ok := host.(OwnerPhaseHost); ok {
		return phased.CheckOwnerHostPhase(c, phase)
	}
	if phase == OwnerRootPhasePreflight {
		return host.CheckHost(c)
	}
	return fmt.Errorf("host adapter does not support phase-aware owner root completion checks")
}

// OwnerRootPhase distinguishes preflight (source must exist and no retirement
// exception is allowed) from verified install completion / later proof
// verification after a separately performed retirement.
type OwnerRootPhase string

const (
	OwnerRootPhasePreflight  OwnerRootPhase = "preflight"
	OwnerRootPhaseCompletion OwnerRootPhase = "completion"
)

// OwnerRetirementEligible reports whether this is the specific all-users prior
// owned root -> distinct current-user replacement scope change whose old root
// may be retired after install completion. Same-root cases and non-all-users
// baselines are never eligible.
func OwnerRetirementEligible(c ApprovedCase, plan OwnerRootPlan) bool {
	if c.HostKind != HostKindOwnerLaptop || c.ExistingMachine == nil || !c.ExistingMachine.PriorAllUsersInstall {
		return false
	}
	if samePath(plan.SourceRoot, plan.FutureInstallRoot) || overlapPaths(plan.SourceRoot, plan.FutureInstallRoot) {
		return false
	}
	directSourceRoot := false
	for _, target := range c.ExistingMachine.OwnedTargets {
		if samePath(target, plan.SourceRoot) {
			directSourceRoot = true
			break
		}
	}
	if !directSourceRoot || !sameOrChildPath(plan.SourceRoot, c.ExistingMachine.SourceApp.Path) {
		return false
	}
	if len(c.ExistingMachine.OwnedRegistrationProbes) == 0 {
		return false
	}
	return true
}

// ValidateOwnerHostRoots is the preflight portable owner_laptop root
// validator shared by WindowsHost and focused tests. It allows exactly one
// missing owned root: the future install destination directly pinned by the
// install application executable, which must differ from the existing verified
// source root. Every other owned root, the source root and all protected
// sentinels must remain present, non-reparse and non-hidden; the missing
// destination's parent must already exist and be non-hidden. Failed preflight
// never applies a retirement exception before the first install.
func ValidateOwnerHostRoots(c ApprovedCase, probe OwnerPathProbe) error {
	return ValidateOwnerHostRootsForPhase(c, probe, OwnerRootPhasePreflight)
}

// ValidateOwnerHostRootsForPhase validates owner roots for an explicit
// lifecycle phase. Completion allows the absent retired old source root only
// for the eligible all-users prior -> distinct current-user replacement, while
// requiring the exact installed future root/executable to exist and refusing
// completion if the old source binary is still present. Unrelated missing
// owned roots remain refused and no path is created or synthesized.
func ValidateOwnerHostRootsForPhase(c ApprovedCase, probe OwnerPathProbe, phase OwnerRootPhase) error {
	if probe == nil {
		return fmt.Errorf("owner path probe is required")
	}
	plan, err := OwnerInstallRootPlan(c)
	if err != nil {
		return err
	}
	if phase != OwnerRootPhasePreflight && phase != OwnerRootPhaseCompletion {
		return fmt.Errorf("unsupported owner root phase %q", phase)
	}
	eligibleRetirement := phase == OwnerRootPhaseCompletion && OwnerRetirementEligible(c, plan)
	for _, target := range plan.OwnedTargets {
		obs, err := observeOwnerPath(probe, target, "approved Vrooli-owned target")
		if err != nil {
			return fmt.Errorf("%s: %w", target, err)
		}
		if phase == OwnerRootPhasePreflight && samePath(target, plan.FutureInstallRoot) && !obs.Exists {
			if !obs.ParentExists || obs.ParentHidden {
				return fmt.Errorf("future install root parent must already exist and be non-hidden: %s", target)
			}
			continue
		}
		if eligibleRetirement && samePath(target, plan.SourceRoot) && !obs.Exists {
			continue
		}
		if !obs.Exists {
			if samePath(target, plan.SourceRoot) {
				return fmt.Errorf("existing verified source root must already exist on the owner machine: %s", target)
			}
			return fmt.Errorf("approved Vrooli-owned target must already exist on the owner machine: %s", target)
		}
		if !obs.IsDir {
			return fmt.Errorf("approved Vrooli-owned target root must be a directory: %s", target)
		}
	}
	sourceObs, err := observeOwnerPath(probe, plan.SourceRoot, "existing verified source root")
	if err != nil {
		return err
	}
	if phase == OwnerRootPhasePreflight {
		if !sourceObs.Exists || !sourceObs.IsDir {
			return fmt.Errorf("existing verified source root must already exist as a directory: %s", plan.SourceRoot)
		}
	} else if eligibleRetirement {
		sourceAppObs, err := observeOwnerPath(probe, c.ExistingMachine.SourceApp.Path, "retired source application executable")
		if err != nil {
			return err
		}
		if sourceAppObs.Exists {
			return fmt.Errorf("old source application binary is still present; retire the approved all-users prior application before completion: %s", c.ExistingMachine.SourceApp.Path)
		}
		if sourceObs.Exists && !sourceObs.IsDir {
			return fmt.Errorf("retired source root cannot be a non-directory file: %s", plan.SourceRoot)
		}
	} else if !sourceObs.Exists || !sourceObs.IsDir {
		return fmt.Errorf("existing verified source root must exist at completion for a non-retirement transition: %s", plan.SourceRoot)
	}
	futureObs, err := observeOwnerPath(probe, plan.FutureAppPath, "pinned future application executable")
	if err != nil {
		return err
	}
	if phase == OwnerRootPhaseCompletion {
		if !futureObs.Exists || futureObs.IsDir {
			return fmt.Errorf("pinned installed application executable must exist as a file at completion: %s", plan.FutureAppPath)
		}
	} else if futureObs.Exists && futureObs.IsDir {
		return fmt.Errorf("pinned future application executable cannot be a directory: %s", plan.FutureAppPath)
	}
	m := c.ExistingMachine
	for _, path := range preservationPaths(c) {
		if _, err := observeOwnerPath(probe, path, "protected sentinel"); err != nil {
			return err
		}
	}
	for _, path := range m.AppProfilePaths {
		obs, err := observeOwnerPath(probe, path, "app-owned test profile")
		if err != nil {
			return err
		}
		if phase == OwnerRootPhaseCompletion && !obs.Exists {
			// The app-owned profile may be created by the install; no unchanged
			// sentinel requirement is imposed on it.
			continue
		}
	}
	protectedPaths := []string{
		c.Installer.Path, c.RollbackImage.Path,
		m.RecoverableBaseline.Path, c.LabRoot, c.DataRoot,
	}
	if !eligibleRetirement {
		protectedPaths = append(protectedPaths, m.SourceApp.Path)
	}
	for _, target := range m.OwnedWindowTargets {
		if samePath(target.Path, plan.FutureAppPath) {
			continue
		}
		protectedPaths = append(protectedPaths, target.Path)
	}
	for _, path := range protectedPaths {
		if _, err := observeOwnerPath(probe, path, "approved path"); err != nil {
			return err
		}
	}
	return nil
}
