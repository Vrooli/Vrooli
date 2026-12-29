package privatepath

import "errors"

// Policy names the two explicit principals allowed in a native
// resource's private subtree. An empty policy means the current process only.
// It never means all users, all administrators, or all service accounts.
type Policy struct {
	OwnerPrincipal      string
	RuntimePrincipal    string
	RuntimeReadOnly     bool
	RuntimeTraverseOnly bool
	NoInherit           bool
}

// VerifyOwner checks object ownership separately from effective access. A
// read-only or traverse-only identity must not gain write access as owner.
func (p Policy) VerifyOwner(actual, owner, runtime, system string) error {
	if (p.RuntimeReadOnly || p.RuntimeTraverseOnly) && runtime != "" && runtime != owner && actual == runtime {
		return errors.New("read-only runtime principal must not own the private object")
	}
	if actual != owner && actual != runtime && actual != system {
		return errors.New("private path owner is outside its explicit principal policy")
	}
	return nil
}
