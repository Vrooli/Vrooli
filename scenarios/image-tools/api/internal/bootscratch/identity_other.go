//go:build !linux

package bootscratch

func CurrentIdentity() (Identity, bool) { return Identity{}, false }
