package transcriptmetrics

// WordPath retains one operation per normalized reference word. Insertions
// have no reference position and remain separate in the WER breakdown.
type WordPath []alignmentStep

func ReferencePath(reference, hypothesis string) WordPath {
	opts := DefaultNormalizeOptions()
	ref, hyp := Tokenize(reference, opts), Tokenize(hypothesis, opts)
	path := make(WordPath, len(ref))
	n, m := beforeExactSuffix(ref, hyp)
	walkAlignmentBack(ref, hyp, n, m, func(step alignmentStep, i, _ int) {
		if i >= 0 {
			path[i] = step
		}
	})
	return path
}

// WordOverlap partitions reference positions according to exact matches.
// Long omissions are a diagnostic subset of the baseline's deletions.
type WordOverlap struct {
	Both         int      `json:"both_match"`
	BaselineOnly int      `json:"baseline_only"`
	RouteOnly    int      `json:"route_only"`
	Neither      int      `json:"neither_matches"`
	Edge         Omission `json:"edge_omissions"`
	Interior     Omission `json:"interior_omissions"`
}

type Omission struct {
	Runs    int `json:"runs"`
	Words   int `json:"words"`
	Matched int `json:"matched_by_route"`
}

// Add expects paths over the same reference, checked by the cohort owner.
// Count each maximal run of three or more deleted words once. A fully
// omitted utterance touches both ends but is still one edge run.
func (w *WordOverlap) Add(base, route WordPath) {
	for i, step := range base {
		switch {
		case step == stepMatch && route[i] == stepMatch:
			w.Both++
		case step == stepMatch:
			w.BaselineOnly++
		case route[i] == stepMatch:
			w.RouteOnly++
		default:
			w.Neither++
		}
	}
	for i := 0; i < len(base); {
		if base[i] != stepDeletion {
			i++
			continue
		}
		start, matched := i, 0
		for i < len(base) && base[i] == stepDeletion {
			if route[i] == stepMatch {
				matched++
			}
			i++
		}
		if i-start < 3 {
			continue
		}
		part := &w.Interior
		if start == 0 || i == len(base) {
			part = &w.Edge
		}
		part.Runs++
		part.Words += i - start
		part.Matched += matched
	}
}
