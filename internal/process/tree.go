package process

import (
	"fmt"

	platform "github.com/vrooli/platform-go"
)

// treeRoot describes an already tracked process. GroupOnly excludes branches
// that detached from this root's group, including their descendants.
type treeRoot struct {
	PID, PGID int
	GroupOnly bool
}

func descendantGroups(roots []treeRoot, children func(int) ([]platform.GroupMember, error)) ([]platform.GroupMember, error) {
	seen := make(map[int]bool, len(roots))
	queue := make([]treeRoot, 0, len(roots))
	for _, root := range roots {
		if root.PID <= 0 || seen[root.PID] {
			continue
		}
		seen[root.PID] = true
		queue = append(queue, root)
	}
	var descendants []platform.GroupMember
	for len(queue) != 0 {
		parent := queue[0]
		queue = queue[1:]
		members, err := children(parent.PID)
		if err != nil {
			return nil, fmt.Errorf("inspect children of pid %d: %w", parent.PID, err)
		}
		for _, child := range members {
			if child.PID <= 0 || seen[child.PID] || child.PGID <= 0 {
				continue
			}
			if parent.GroupOnly && child.PGID != parent.PGID {
				continue
			}
			// Joining an unrelated group does not confer authority to signal it.
			// Only follow inherited groups or groups led by the child itself.
			if child.PGID != parent.PGID && child.PGID != child.PID {
				continue
			}
			seen[child.PID] = true
			descendants = append(descendants, child)
			queue = append(queue, treeRoot{PID: child.PID, PGID: child.PGID, GroupOnly: parent.GroupOnly})
		}
	}
	return descendants, nil
}
