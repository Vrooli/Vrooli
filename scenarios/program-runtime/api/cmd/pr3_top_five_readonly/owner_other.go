//go:build !linux

package main

import "fmt"

func findLiveOwner() (liveOwner, error) {
	return liveOwner{}, fmt.Errorf("live program-runtime owner discovery is supported only on Linux")
}
