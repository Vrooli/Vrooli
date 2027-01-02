package transcriptmetrics

// FilterFloor returns the minimum possible word edits after freely removing
// hypothesis words. Each reference word outside an exact ordered match costs
// at least one edit. Keeping just a longest common subsequence attains that
// bound. Matching words need not have been spoken by the intended speaker.
func FilterFloor(reference, hypothesis string) int {
	a := Tokenize(reference, DefaultNormalizeOptions())
	b := Tokenize(hypothesis, DefaultNormalizeOptions())
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	n := len(a)
	if len(a) < len(b) {
		a, b = b, a
	}
	if len(b) == 0 {
		return n
	}
	// One row suffices because only the length is needed.
	row := make([]int, len(b)+1)
	for _, word := range a {
		diagonal := 0
		for j, other := range b {
			prev := row[j+1]
			if word == other {
				row[j+1] = diagonal + 1
			} else {
				row[j+1] = max(prev, row[j])
			}
			diagonal = prev
		}
	}
	return n - row[len(b)]
}
