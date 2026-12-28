package transcriptmetrics

// Repetition compares the multiplicity of identical normalized word triples.
// Overlapping windows count. A changed word can affect several windows, so
// these numbers are diagnostic and must never be added to the edit distance.
type Repetition struct {
	ReferencePeak  int `json:"reference_peak"`
	HypothesisPeak int `json:"hypothesis_peak"`
	MissingCopies  int `json:"missing_copies"`
	ExtraCopies    int `json:"extra_copies"`
	// Largest change in repeated copies of any one triple. Unlike the
	// difference of peaks, this compares the same words on both sides.
	MaxExtraCopies   int `json:"max_extra_copies,omitempty"`
	MaxMissingCopies int `json:"max_missing_copies,omitempty"`
}

// CompareRepetition returns nil when neither text repeats a triple.
// It counts copies beyond the first occurrence of each distinct triple.
// Equal peak counts alone do not establish that the same phrase survived.
func CompareRepetition(reference, hypothesis string) *Repetition {
	counts := make(map[[3]string][2]int)
	var peaks [2]int
	for side, text := range []string{reference, hypothesis} {
		for _, key := range triples(text) {
			pair := counts[key]
			pair[side]++
			counts[key] = pair
			peaks[side] = max(peaks[side], pair[side])
		}
	}
	if max(peaks[0], peaks[1]) < 2 {
		return nil
	}
	r := &Repetition{ReferencePeak: peaks[0], HypothesisPeak: peaks[1]}
	for _, pair := range counts {
		delta := max(1, pair[1]) - max(1, pair[0])
		r.MaxExtraCopies = max(r.MaxExtraCopies, delta)
		r.MaxMissingCopies = max(r.MaxMissingCopies, -delta)
		r.ExtraCopies += max(0, delta)
		r.MissingCopies += max(0, -delta)
	}
	return r
}
