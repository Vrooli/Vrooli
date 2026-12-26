//go:build !linux

package androidsdk

// Non-Linux hosts do not expose the Linux subreaper mechanism. The guest is
// still a session leader and its process tree is owned through the platform
// process-tree cleanup, so there are no adopted orphan children to drain here.
func ownGuestChildren() (func() error, error) {
	return func() error { return nil }, nil
}
