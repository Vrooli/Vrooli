//go:build linux

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func goalCodexProcess(id string) bool {
	processes, _ := discoverAgentProcesses()
	for _, p := range processes {
		if p.SessionID != id {
			continue
		}
		dir := filepath.Join("/proc", strconv.Itoa(p.PID))
		if procExecutableName(dir) != "codex" {
			continue
		}
		// A background Codex process must never qualify an unrelated node REPL.
		// After the parenthesized comm, stat fields 5 and 8 are pgrp and tpgid.
		stat, err := os.ReadFile(filepath.Join(dir, "stat"))
		if err != nil {
			continue
		}
		fields := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
		if len(fields) > 5 && fields[2] == fields[5] {
			return true
		}
	}
	return false
}
