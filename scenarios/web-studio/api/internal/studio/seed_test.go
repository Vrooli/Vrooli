package studio

import (
	"path/filepath"
	"testing"
)

func TestSeedDeviceMotionAsOneWork(t *testing.T) {
	t.Log("[REQ:WS-P1-002]")
	s, ctx := newTestStudio(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("WEB_STUDIO_REPO_ROOT", t.TempDir())
	root := filepath.Join(home, ".vrooli/work/device-control-motion")
	for _, name := range []string{"start-a-living-hero.html", "start-b-playable-hero.html", "example-a-you-first.html", "example-b-watch-first.html"} {
		writeFixture(t, filepath.Join(root, "mockups"), name, name)
	}
	for _, dir := range []string{"cap-home", "cap-example"} {
		writeFixture(t, filepath.Join(root, dir, "page"), "desktop-light.html", dir)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.Seed(ctx); err != nil {
			t.Fatal(err)
		}
		ids, works, err := s.loadWorks(ctx)
		if err != nil || len(ids) != 1 {
			t.Fatalf("expected one motion redesign, got %v, err %v", ids, err)
		}
		w := works[ids[0]]
		if w.PrimaryLabel != "playable-hero" || len(w.Versions) != 6 {
			t.Fatalf("entry %q, %d versions", w.PrimaryLabel, len(w.Versions))
		}
	}
}
