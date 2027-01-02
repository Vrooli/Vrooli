package prose

// WritingReceipt contains only recorded model calls and routing decisions.
// Neither a role nor a catalog entry is proof that a model ran.
type WritingReceipt struct {
	ID            string        `json:"id"`
	Status        string        `json:"status"`
	LocalOnly     bool          `json:"localOnly"`
	RequestedRole string        `json:"requestedRole"`
	RevisionOf    string        `json:"revisionOf,omitempty"`
	Version       int           `json:"version,omitempty"`
	Steps         []WritingStep `json:"steps"`
}

func (r Run) Receipt() WritingReceipt {
	role := r.Request.Model
	if role == "" {
		role = "write.default"
	}
	return WritingReceipt{ID: r.ID, Status: r.Status, LocalOnly: r.Request.LocalOnly, RequestedRole: role, RevisionOf: r.Request.RevisionOf, Version: r.Request.Version, Steps: append([]WritingStep{}, r.Steps...)}
}
