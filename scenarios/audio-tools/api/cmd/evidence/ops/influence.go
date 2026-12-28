package ops

import "fmt"

// SpeechInfluence measures sensitivity to leaving out one original source
// and all of its variants. Background insertions use a different error unit.
type SpeechInfluence struct {
	Sources      int `json:"sources"`
	EditDelta    int `json:"edit_delta"`
	MinRemaining int `json:"min_remaining_delta"`
	MaxRemaining int `json:"max_remaining_delta"`
}

func (p cohort) speechInfluence(groups map[string]map[string]*SourceComparison) (map[string]SpeechInfluence, error) {
	seen := map[string]string{}
	for i, c := range p.Cases {
		if c.NoTarget {
			continue
		}
		if c.Source == "" {
			return nil, fmt.Errorf("source influence requires source_id for speech case %d", i)
		}
		if previous, ok := seen[c.Audio]; ok && previous != c.Source {
			return nil, fmt.Errorf("speech audio crosses source IDs at case %d", i)
		}
		seen[c.Audio] = c.Source
	}
	out := make(map[string]SpeechInfluence, len(p.Routes))
	for route := range p.Routes {
		var s SpeechInfluence
		var low, high int
		for _, routes := range groups {
			v := routes[route]
			if v.NoTarget {
				continue
			}
			if s.Sources == 0 {
				low, high = v.ErrorDelta, v.ErrorDelta
			}
			low = min(low, v.ErrorDelta)
			high = max(high, v.ErrorDelta)
			s.Sources++
			s.EditDelta += v.ErrorDelta
		}
		if s.Sources < 2 {
			return nil, fmt.Errorf("source influence requires at least two speech sources")
		}
		s.MinRemaining = s.EditDelta - high
		s.MaxRemaining = s.EditDelta - low
		out[route] = s
	}
	return out, nil
}
