//go:build !linux

package engine

func processActivity(int) (activity, bool) { return activity{}, false }
