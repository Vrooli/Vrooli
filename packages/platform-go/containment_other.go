//go:build !linux && !darwin && !windows

package platform

func containedCommand(ContainedSpec) (*Contained, error) { return nil, ErrUnsupported }

func containSelf(string, Containment) (ScopeRef, string, error) {
	return ScopeRef{Kind: ScopeKindNone}, MethodNone, ErrUnsupported
}

func freezeScope(ScopeRef) error { return ErrUnsupported }

func thawScope(ScopeRef) error { return ErrUnsupported }

func scopeFrozen(ScopeRef) (bool, error) { return false, ErrUnsupported }

func scopeProcesses(ScopeRef) ([]int, error) { return nil, ErrUnsupported }

// supportsContainment reports false: every entry point in this file returns
// ErrUnsupported, so a caller must read an uncontained session here as the
// platform's honest limit rather than as a defect.
func supportsContainment() bool { return false }
