//go:build !linux

package platform

// These operations are not implemented by the non-Linux containment adapters.
func scopeOccupancy(ScopeRef) (Occupancy, error) { return Occupancy{}, ErrUnsupported }

func scopeChildren(ScopeRef) ([]ScopeRef, error) { return nil, ErrUnsupported }

func adoptIntoScope(AdoptSpec) (ScopeRef, string, error) {
	return ScopeRef{Kind: ScopeKindNone}, MethodNone, ErrUnsupported
}

func sliceCgroupPath(string) (string, error) { return "", ErrUnsupported }

func stopScope(ScopeRef) error { return ErrUnsupported }
