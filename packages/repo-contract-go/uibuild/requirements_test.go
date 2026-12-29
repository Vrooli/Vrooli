package uibuild

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestRequirementsFollowsSnapshotOnly(t *testing.T) {
	root := t.TempDir()
	write := func(name, raw string) {
		path := filepath.Join(root, "packages", name, ".vrooli")
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "package.json"), []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("app", `{"package":{"name":"app","lifecycle":{"requires":["other"],"build":[{"run":["pnpm","build","--runtime","--scenario","{scenario}"]}]}}}`)
	write("other", `{"package":{"name":"other"}}`)
	const prefix = "file:../../../packages/"
	deps := map[string]string{"app": prefix + "app"}
	order, err := Requirements(root, deps, map[string]string{"also": prefix + "other", "remote": "1.0.0"})
	if err != nil || !reflect.DeepEqual(order, []Package{{Name: "other"}, {Name: "app", Build: [][]string{{"pnpm", "build", "--runtime"}}}}) {
		t.Fatalf("order %v, err %v", order, err)
	}
	write("other", `{"package":{"name":"other","lifecycle":{"requires":["app"]}}}`)
	write("unsafe", `{"package":{"name":"unsafe","lifecycle":{"build":[{"run":["bash","-c","exit 1"]}]}}}`)
	write("unpinned", `{"package":{"name":"unpinned","lifecycle":{"build":[{"run":["pnpm","install"]}]}}}`)
	for _, name := range []string{"app", "unsafe", "unpinned", "unavailable", "../host", "--flag", "proto/gen/typescript"} {
		if _, err := Requirements(root, map[string]string{"dep": prefix + name}); err == nil {
			t.Errorf("accepted invalid dependency %s", name)
		}
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "packages", "external")); err != nil {
		t.Fatal(err)
	}
	write("external", `{"package":{"name":"external"}}`)
	if _, err := Requirements(root, map[string]string{"dep": prefix + "external"}); err == nil {
		t.Error("accepted package outside verified source")
	}
}
