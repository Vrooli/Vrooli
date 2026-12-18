package process

import (
	"errors"
	"fmt"

	platform "github.com/vrooli/platform-go"
)

// ErrOwnershipUnknown prevents lost or contradictory launch evidence from
// silently becoming permission to signal the current occupant of a PID.
var ErrOwnershipUnknown = errors.New("process ownership is unverified")

// TeardownTree snapshots group membership before a signal can orphan a child.
// A group is eligible for escalation only while an original member survives.
type TeardownTree struct {
	PIDs    []int
	members []treeMember
}

type treeMember struct {
	pid, group  int
	incarnation string
}

func observeMember(pid int) (treeMember, error) {
	id, err := Incarnation(pid)
	if err != nil {
		return treeMember{}, fmt.Errorf("%w for pid %d: %w", ErrOwnershipUnknown, pid, err)
	}
	group, err := platform.ProcessGroupID(pid)
	if err != nil || group <= 0 {
		return treeMember{}, fmt.Errorf("%w for pid %d: cannot determine group", ErrOwnershipUnknown, pid)
	}
	return treeMember{pid: pid, group: group, incarnation: id}, nil
}

// VerifyTeardownTree checks every supplied launch before returning any targets.
// Older records have no launch token. For those the original managed process
// identifier and group leader must still agree with the host.
func VerifyTeardownTree(records []Record, groupOnly func(Record) bool) (TeardownTree, error) {
	var tree TeardownTree
	if len(records) == 0 {
		return tree, nil
	}
	roots := make([]treeRoot, 0, len(records))
	seen := map[int]int{}
	for _, record := range records {
		member, err := observeMember(record.PID)
		if err != nil {
			return TeardownTree{}, err
		}
		if member.group != record.PID || (record.PGID != 0 && record.PGID != member.group) {
			return TeardownTree{}, fmt.Errorf("%w for pid %d: process group changed", ErrOwnershipUnknown, record.PID)
		}
		env, err := ReadEnvironment(record.PID)
		if err != nil {
			return TeardownTree{}, fmt.Errorf("%w for pid %d: %w", ErrOwnershipUnknown, record.PID, err)
		}
		if record.Generation != "" || record.Incarnation != "" {
			if member.incarnation != record.Incarnation || record.Generation == "" || env["VROOLI_COMPONENT_GENERATION"] != record.Generation {
				return TeardownTree{}, fmt.Errorf("%w for pid %d: launch identity unavailable or mismatched", ErrOwnershipUnknown, record.PID)
			}
		} else if record.ProcessID == "" || env["VROOLI_PROCESS_ID"] != record.ProcessID {
			return TeardownTree{}, fmt.Errorf("%w for pid %d: legacy process identifier unavailable or mismatched", ErrOwnershipUnknown, record.PID)
		}
		if index, ok := seen[record.PID]; ok {
			roots[index].GroupOnly = roots[index].GroupOnly || groupOnly(record)
			continue
		}
		seen[record.PID] = len(roots)
		roots = append(roots, treeRoot{PID: record.PID, PGID: member.group, GroupOnly: groupOnly(record)})
		tree.PIDs = append(tree.PIDs, record.PID)
		tree.members = append(tree.members, member)
	}
	lookup, err := platform.ProcessGroupChildren()
	if err != nil {
		return TeardownTree{}, err
	}
	if lookup == nil {
		return tree, nil
	}
	children, err := descendantGroups(roots, lookup)
	if err != nil {
		return TeardownTree{}, err
	}
	for _, child := range children {
		pid := child.PID
		member, err := observeMember(pid)
		if err != nil {
			if alive, checkErr := platform.ProcessAliveObserved(pid); checkErr == nil && !alive {
				continue
			}
			return TeardownTree{}, err
		}
		if child.PGID != member.group {
			return TeardownTree{}, fmt.Errorf("%w for pid %d: descendant left tracked groups", ErrOwnershipUnknown, pid)
		}
		tree.PIDs = append(tree.PIDs, pid)
		tree.members = append(tree.members, member)
	}
	return tree, nil
}

// LiveGroups revalidates the snapshot before each round of signals. A departed
// leader alone does not prove a group empty. A recycled PID never proves it live.
func (tree TeardownTree) LiveGroups() ([]int, error) {
	var groups []int
	seen := map[int]bool{}
	for _, original := range tree.members {
		alive, err := platform.ProcessAliveObserved(original.pid)
		if err != nil {
			return nil, fmt.Errorf("%w for pid %d: %w", ErrOwnershipUnknown, original.pid, err)
		}
		if !alive || !IsPIDRunning(original.pid) {
			continue
		}
		current, err := observeMember(original.pid)
		if err != nil {
			if alive, checkErr := platform.ProcessAliveObserved(original.pid); checkErr == nil && !alive {
				continue
			}
			return nil, err
		}
		if current != original {
			return nil, fmt.Errorf("%w for pid %d: process or group changed", ErrOwnershipUnknown, original.pid)
		}
		if !seen[current.group] {
			groups = append(groups, current.group)
			seen[current.group] = true
		}
	}
	return groups, nil
}
