package evidence

// Candidate describes whether a model can take this step now. It does not
// grant access, authorize a payment or replace final admission. The owner of
// each check supplies its result. Unknown downloads remain visible for setup.
type Candidate struct {
	History
	Clash, Online, Private, Allowed, Room, Here, OverBudget bool
}

// Why uses the precedence in core/Steps.lean. A model that cannot use the
// supplied inputs should not, for instance, lead anyone to download weights.
func (m Candidate) Why() string {
	switch {
	case m.Clash:
		return "clash"
	case m.Online && m.Private:
		return "staysHome"
	case m.Online && !m.Allowed:
		return "notAllowed"
	case !m.Room:
		return "tooBig"
	case !m.Here:
		return "getIt"
	case m.OverBudget:
		return "askFirst"
	default:
		return "ok"
	}
}

// Better compares (wins+1)/(tries+2) exactly, keeping the original order
// on a tie. A run history has a bounded window, so the products fit in int.
func (m Candidate) Better(other Candidate) bool {
	if m.Why() != "ok" {
		return false
	}
	if other.Why() != "ok" {
		return true
	}
	// Repeated execution failures take precedence over past preferences.
	if m.unreliable() != other.unreliable() {
		return !m.unreliable()
	}
	a, b := (m.Wins+1)*(other.Picks+2), (other.Wins+1)*(m.Picks+2)
	if a != b {
		return a > b
	}
	ar, _ := m.Rank()
	br, _ := other.Rank()
	return ar > br
}

func (h History) unreliable() bool { return h.failures >= 3 && h.failures > h.successes }
