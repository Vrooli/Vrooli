package transcriptmetrics

import "slices"

// EditCounts is the substitution/insertion/deletion breakdown of one
// alignment.
type EditCounts struct {
	Substitutions int
	Insertions    int
	Deletions     int
}

// EditOperation is one step in the aligned reference/hypothesis token path.
type EditOperation struct {
	Kind            string
	ReferenceToken  string
	HypothesisToken string
	ReferenceIndex  int
	HypothesisIndex int
}

// Total is the raw edit distance S+I+D.
func (e EditCounts) Total() int { return e.Substitutions + e.Insertions + e.Deletions }

// WERResult is an alignment plus the sequence lengths needed to interpret it.
type WERResult struct {
	EditCounts
	RefWords int
	HypWords int
}

// Rate is (S+I+D)/N_ref. Empty reference and hypothesis is perfect; a
// non-empty hypothesis against an empty reference has rate 1.
func (w WERResult) Rate() float64 {
	if w.RefWords == 0 {
		if w.HypWords == 0 {
			return 0
		}
		return 1
	}
	return float64(w.Total()) / float64(w.RefWords)
}

// Align computes the minimum-edit alignment between two token sequences.
// Equal-cost paths break ties in substitution, deletion, insertion order.
func Align(ref, hyp []string) EditCounts {
	n, m := beforeExactSuffix(ref, hyp)
	return align(ref[:n], hyp[:m], nil)
}

// Exact trailing matches always take the zero-cost diagonal.
func beforeExactSuffix(ref, hyp []string) (int, int) {
	for len(ref) > 0 && len(hyp) > 0 && ref[len(ref)-1] == hyp[len(hyp)-1] {
		ref = ref[:len(ref)-1]
		hyp = hyp[:len(hyp)-1]
	}
	return len(ref), len(hyp)
}

type alignmentStep uint8

const (
	stepMatch alignmentStep = iota
	stepSubstitution
	stepDeletion
	stepInsertion
)

type alignmentScore struct {
	distance int
	matches  int
}

// align keeps two score rows, recording the chosen predecessors only when
// the caller requests the path. Distance and matches determine the final
// edit counts together with the two sequence lengths.
func align(ref, hyp []string, trace []byte) EditCounts {
	if len(ref) == 0 || len(hyp) == 0 {
		return EditCounts{Deletions: len(ref), Insertions: len(hyp)}
	}
	stride := len(hyp) + 1
	rows := make([]alignmentScore, 2*stride)
	previous, current := rows[:stride], rows[stride:]
	for j := range hyp {
		previous[j+1].distance = j + 1
	}
	for i, refToken := range ref {
		current[0] = alignmentScore{distance: i + 1}
		for j, hypToken := range hyp {
			if refToken == hypToken {
				score := previous[j]
				score.matches++
				current[j+1] = score
				continue
			}
			score, direction := chooseEdit(previous[j], previous[j+1], current[j])
			current[j+1] = score
			if trace != nil {
				// Matching cells stay zero. Each packed cell is written once.
				cell := i*len(hyp) + j
				trace[cell/4] |= byte(direction) << ((cell % 4) * 2)
			}
		}
		previous, current = current, previous
	}
	score := previous[len(hyp)]
	// A substitution consumes two unmatched tokens and costs one edit.
	// Insertions and deletions each consume one unmatched token per edit.
	substitutions := len(ref) + len(hyp) - 2*score.matches - score.distance
	return EditCounts{
		Substitutions: substitutions,
		Deletions:     len(ref) - score.matches - substitutions,
		Insertions:    len(hyp) - score.matches - substitutions,
	}
}

func chooseEdit(substitution, deletion, insertion alignmentScore) (alignmentScore, alignmentStep) {
	best, step := substitution, stepSubstitution
	if deletion.distance < best.distance {
		best, step = deletion, stepDeletion
	}
	if insertion.distance < best.distance {
		best, step = insertion, stepInsertion
	}
	best.distance++
	return best, step
}

// AlignOperations returns the deterministic alignment and its operation path.
func AlignOperations(ref, hyp []string) (EditCounts, []EditOperation) {
	if len(ref) == 0 && len(hyp) == 0 {
		return EditCounts{}, nil
	}
	n, m := beforeExactSuffix(ref, hyp)
	ops := make([]EditOperation, 0, max(len(ref), len(hyp)))
	counts := walkAlignmentBack(ref, hyp, n, m, func(direction alignmentStep, i, j int) {
		op := EditOperation{ReferenceIndex: i, HypothesisIndex: j}
		switch direction {
		case stepMatch:
			op.Kind = "match"
		case stepSubstitution:
			op.Kind = "substitution"
		case stepDeletion:
			op.Kind = "deletion"
		case stepInsertion:
			op.Kind = "insertion"
		}
		if i >= 0 {
			op.ReferenceToken = ref[i]
		}
		if j >= 0 {
			op.HypothesisToken = hyp[j]
		}
		ops = append(ops, op)
	})
	slices.Reverse(ops)
	return counts, ops
}

// ExactMatches returns the matched token indices, in order, from the same
// minimum-edit path as AlignOperations. It skips exact suffixes and leading
// tokens that occur once in each complete input. Repeated leading tokens stay
// in the alignment window because the canonical path may align them later.
func ExactMatches(ref, hyp []string) [][2]int {
	n, m := beforeExactSuffix(ref, hyp)
	prefix := uniqueSharedPrefix(ref, hyp, min(n, m))
	matches := make([][2]int, 0, min(len(ref), len(hyp)))
	walkAlignmentBack(ref[prefix:], hyp[prefix:], n-prefix, m-prefix, func(direction alignmentStep, i, j int) {
		if direction == stepMatch {
			matches = append(matches, [2]int{i + prefix, j + prefix})
		}
	})
	for i := prefix - 1; i >= 0; i-- {
		matches = append(matches, [2]int{i, i})
	}
	slices.Reverse(matches)
	return matches
}

func uniqueSharedPrefix(ref, hyp []string, limit int) int {
	if limit == 0 || ref[0] != hyp[0] {
		return 0
	}
	frequencies := make(map[string]uint32, len(ref)+len(hyp))
	for _, word := range ref {
		frequencies[word]++
	}
	for _, word := range hyp {
		frequencies[word]++
	}
	prefix := 0
	for prefix < limit && ref[prefix] == hyp[prefix] && frequencies[ref[prefix]] == 2 {
		prefix++
	}
	return prefix
}

// walkAlignmentBack visits the chosen path from last operation to first.
// n and m exclude the exact suffix, which needs no traceback allocation.
func walkAlignmentBack(ref, hyp []string, n, m int, visit func(alignmentStep, int, int)) EditCounts {
	trace := make([]byte, (n*m+3)/4)
	counts := align(ref[:n], hyp[:m], trace)
	for i, j := len(ref), len(hyp); i > 0 || j > 0; {
		var direction alignmentStep
		switch {
		case i > n:
			direction = stepMatch
		case i == 0:
			direction = stepInsertion
		case j == 0:
			direction = stepDeletion
		default:
			cell := (i-1)*m + j - 1
			direction = alignmentStep(trace[cell/4]>>((cell%4)*2)) & 3
		}
		switch direction {
		case stepMatch, stepSubstitution:
			i--
			j--
			visit(direction, i, j)
		case stepDeletion:
			i--
			visit(direction, i, -1)
		case stepInsertion:
			j--
			visit(direction, -1, j)
		}
	}
	return counts
}

// WER aligns tokenized reference and hypothesis sequences.
func WER(ref, hyp []string) WERResult {
	return WERResult{EditCounts: Align(ref, hyp), RefWords: len(ref), HypWords: len(hyp)}
}
