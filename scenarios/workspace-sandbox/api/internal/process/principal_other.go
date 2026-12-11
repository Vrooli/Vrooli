//go:build !linux

package process

func (*Tracker) ResolveSandboxPrincipal(int) (SandboxPrincipal, error) {
	return SandboxPrincipal{}, ErrSandboxPrincipalUnavailable
}
