//go:build !linux

package main

func currentBootID() (string, error) { return "unverified", nil }
