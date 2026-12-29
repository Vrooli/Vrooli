//go:build !linux

package livedata

// OpenFiles cannot tell here. Finder goes by the files SQLite keeps beside an
// open database instead.
func OpenFiles() ([]string, error) { return nil, ErrCannotTell }
