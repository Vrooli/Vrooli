package process

import (
	"errors"
	"slices"
	"testing"

	platform "github.com/vrooli/platform-go"
)

func TestDescendantGroupsRespectsOwnership(t *testing.T) {
	tree := map[int][]platform.GroupMember{
		10: {{PID: 20, PGID: 10}, {PID: 21, PGID: 21}, {PID: 22}, {PID: 23, PGID: 99}, {PID: 20, PGID: 10}},
		20: {{PID: 30, PGID: 30}, {PID: 31, PGID: 10}},
		21: {{PID: 40, PGID: 21}},
	}
	for _, tc := range []struct {
		name         string
		bounded      bool
		pids, groups []int
	}{
		{"owned descendant groups", false, []int{20, 21, 30, 31, 40}, []int{21, 30}},
		{"preserve detached branches", true, []int{20, 31}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := treeRoot{PID: 10, PGID: 10, GroupOnly: tc.bounded}
			visited := map[int]bool{}
			members, err := descendantGroups([]treeRoot{root, root}, func(pid int) ([]platform.GroupMember, error) {
				if visited[pid] || pid == 22 || pid == 23 || (tc.bounded && (pid == 21 || pid == 30)) {
					t.Fatalf("unexpected traversal of pid %d", pid)
				}
				visited[pid] = true
				return tree[pid], nil
			})
			var pids, groups []int
			for _, member := range members {
				pids = append(pids, member.PID)
				if member.PID == member.PGID {
					groups = append(groups, member.PGID)
				}
			}
			if err != nil || !slices.Equal(pids, tc.pids) || !slices.Equal(groups, tc.groups) {
				t.Fatalf("pids=%v groups=%v error=%v", pids, groups, err)
			}
		})
	}
}

func TestDescendantGroupsRejectsPartialObservation(t *testing.T) {
	denied := errors.New("permission denied")
	members, err := descendantGroups([]treeRoot{{PID: 10, PGID: 10}}, func(pid int) ([]platform.GroupMember, error) {
		if pid == 10 {
			return []platform.GroupMember{{PID: 20, PGID: 20}}, nil
		}
		return nil, denied
	})
	if !errors.Is(err, denied) || len(members) != 0 {
		t.Fatalf("partial targets escaped: members=%v error=%v", members, err)
	}
}
