package limit

import (
	"testing"
	"time"

	"github.com/vrooli/platform-go/nodestate"
)

func TestManagedLookLimitSurvivesLocalChanges(t *testing.T) {
	g := Guard{StateDir: t.TempDir(), ManagedConnection: true}
	for _, value := range []string{nodestate.LevelLook, nodestate.LevelOperate, nodestate.LevelFull} {
		if err := nodestate.LimitAccess(g.StateDir, value, "test", time.Now()); err != nil {
			t.Fatal(err)
		}
		if g.Level() != nodestate.LevelLook || g.Allows(Always(nodestate.LevelOperate)) == nil || g.Allows(Always(nodestate.LevelLook)) != nil {
			t.Fatalf("managed connection changed with local level %s", value)
		}
	}
}
