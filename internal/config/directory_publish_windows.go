package config

import "golang.org/x/sys/windows"

// PublishOwnedDirectory places a fully written and synced staging directory.
// The caller serializes publications and owns both parents. MoveFileEx has
// write-through semantics without requiring a writable directory handle.
// Do not replace an existing release or copy across volumes.
func PublishOwnedDirectory(staged, target string) error {
	from, err := windows.UTF16PtrFromString(staged)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_WRITE_THROUGH)
}
