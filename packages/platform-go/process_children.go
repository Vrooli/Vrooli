package platform

// GroupMember identifies a process and its group in a native parent-child
// observation. Membership alone gives no authority to signal the group.
type GroupMember struct {
	PID, PGID int
}

// ProcessGroupChildren creates a lookup for one traversal. A nil lookup and
// nil error indicate containment via Jobs, where following numeric parent IDs
// across process exits would be unsafe. Other unsupported hosts return an error.
func ProcessGroupChildren() (func(int) ([]GroupMember, error), error) {
	return processGroupChildren()
}
