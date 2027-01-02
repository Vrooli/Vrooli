package managedservice

import "testing"

func TestOnlyListedCallsReachAProgram(t *testing.T) {
	watcher, _ := Get(ComputeWatcher)
	path := watcher.RPCService + "/Exchange"
	for _, c := range []struct {
		name, scenario, service, method, path, verb string
		allowed, claimed                            bool
	}{
		{"listed", "compute-manager", watcher.RPCService, "Exchange", path, "POST", true, true},
		{"other method", "compute-manager", watcher.RPCService, "Forget", watcher.RPCService + "/Forget", "POST", false, true},
		{"other path", "compute-manager", watcher.RPCService, "Exchange", "api/v1/anything", "POST", false, true},
		{"read verb", "compute-manager", watcher.RPCService, "Exchange", path, "GET", false, true},
		{"the scenario itself", "compute-manager", "vrooli.compute_manager.v1.watch.WatchService", "GetWatcher", "", "POST", false, false},
		{"unnamed", "", "", "", "", "", false, false},
	} {
		got, allowed, claimed := ForCall(c.scenario, c.service, c.method, c.path, c.verb)
		if allowed != c.allowed || claimed != c.claimed || (allowed && got.ID != ComputeWatcher) {
			t.Errorf("%s: %q allowed=%v claimed=%v", c.name, got.ID, allowed, claimed)
		}
	}
}

func TestOnlyListedProgramsAreFound(t *testing.T) {
	if s, ok := Get(""); !ok || s.ID != Desktop {
		t.Error("a request that names no service must mean the desktop companion")
	}
	if _, ok := Get("anything-else"); ok {
		t.Error("an unlisted program was found")
	}
}
