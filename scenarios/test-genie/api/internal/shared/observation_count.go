package shared

// ObservationCountIfKnown returns the retained count or derives it from
// observations that remain before compaction. Nil count plus nil slice means unknown.
func ObservationCountIfKnown[T any](count *uint32, observations []T) (uint32, bool) {
	if count != nil {
		return *count, true
	}
	if observations != nil {
		return uint32(len(observations)), true
	}
	return 0, false
}
