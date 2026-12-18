//go:build !windows

package main

import "context"

func sharingPreferences() func() bool            { return func() bool { return false } }
func approveSession(context.Context, bool) error { return nil }
