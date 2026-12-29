package process

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"testing"

	platform "github.com/vrooli/platform-go"
)

// Every process that was found by a number, a port or a record is ended through
// this file. Inside a test program it refuses each one that the test did not
// start: a test that forgets to replace one of its parts would otherwise end
// what the person at this computer is using.

// ErrNotStartedByTest is that refusal.
var ErrNotStartedByTest = errors.New("a test may only stop what it started itself: give it a stand-in for this step, or start a process of its own")

// Stop asks one process to end, or ends it when force is set.
func Stop(pid int, force bool) error {
	return ifMine(pid, func() error { return platform.KillProcess(pid, force) })
}

// Signal sends one process a signal of the caller's choice.
func Signal(pid int, signal os.Signal) error {
	return ifMine(pid, func() error { return platform.SignalPIDWithSignal(pid, signal) })
}

// StopGroup asks every process of a group to end, or ends them when force is set.
func StopGroup(groupID int, force bool) error {
	if testing.Testing() {
		members, err := groupMembers(groupID)
		if err != nil {
			return err
		}
		for _, pid := range members {
			if err := MayStop(pid); err != nil {
				return err
			}
		}
	}
	return platform.SignalProcessGroup(groupID, force)
}

// ifMine also leaves out what names no single process: the system reads zero and
// below as "my whole group" and "everybody".
func ifMine(pid int, end func() error) error {
	if pid <= 0 {
		return nil
	}
	if err := MayStop(pid); err != nil {
		return err
	}
	return end()
}

// startedByTest names the test program in the environment of what it starts, so
// that a process whose own parent has ended is still known as the test's. A test
// program that another one started keeps the name it was given.
const startedByTest = "VROOLI_STARTED_BY_TEST"

func init() {
	if testing.Testing() && os.Getenv(startedByTest) == "" {
		_ = os.Setenv(startedByTest, strconv.Itoa(os.Getpid()))
	}
}

// MayStop refuses, inside a test program, a process that the test did not start.
// Outside of tests every process may be stopped.
func MayStop(pid int) error {
	if !testing.Testing() || !platform.IsPIDRunning(pid) {
		return nil
	}
	self := os.Getpid()
	if pid != self {
		processes, err := Activities(context.Background())
		if err != nil {
			return fmt.Errorf("find out who started process %d: %w", pid, err)
		}
		if Owner(processes, map[int]string{self: "test"}, pid) != "" {
			return nil
		}
		if environment, err := platform.ReadProcessEnvironment(pid); err == nil && environment[startedByTest] == os.Getenv(startedByTest) {
			return nil
		}
	}
	return fmt.Errorf("process %d: %w", pid, ErrNotStartedByTest)
}

func groupMembers(groupID int) ([]int, error) {
	processes, err := Activities(context.Background())
	if err != nil {
		return nil, fmt.Errorf("find out who is in group %d: %w", groupID, err)
	}
	members := []int{groupID}
	for pid := range processes {
		if group, err := platform.ProcessGroupID(pid); err == nil && group == groupID && pid != groupID {
			members = append(members, pid)
		}
	}
	return members, nil
}

// Collect lets a started command live on by itself and takes note of its end. A
// starter that ends first leaves that to the system; one that lives on, like the
// supervisor, would otherwise keep every ended service as a dead child.
func Collect(command *exec.Cmd) { go func() { _ = command.Wait() }() }
