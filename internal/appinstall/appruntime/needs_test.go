package appruntime_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vrooli/vrooli/internal/appinstall"
	"github.com/vrooli/vrooli/internal/appinstall/appruntime"
	"github.com/vrooli/vrooli/packages/desktop-component/releasetest"
)

// What an app needs of a computer comes from its own manifest. One tool here is
// a download that Vrooli knows, and the others are packages of the system.
func TestWhatAnAppNeedsComesFromItsManifest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("VROOLI_HOME", filepath.Join(home, ".vrooli"))
	t.Setenv("PATH", t.TempDir())
	runtime := appruntime.New(vrooliFolder(t, releasetest.NewKey(t)), home, nil)
	tool := func(name string, required bool, when string) string {
		return fmt.Sprintf(`{"name":%q,"required":%t,"reason":"a test","when":[%q]}`, name, required, when)
	}
	screens := `"ui":{"role":"ui","build":{"kind":"pnpm_vite","dir":"ui"},"run":{"argv":["node","server.js"],"cwd":"ui"}}`
	for _, test := range []struct {
		name, parts, tools string
		want               []appinstall.Need
	}{
		{name: "nothing"},
		{name: "screens", parts: screens, want: []appinstall.Need{{Name: "Node", Brought: true, Required: true}}},
		{name: "screens that also say it", parts: screens, tools: tool("node", true, "develop"), want: []appinstall.Need{{Name: "Node", Brought: true, Required: true}}},
		{name: "a download", tools: tool("uv", true, "develop"), want: []appinstall.Need{{Name: "uv", Brought: true, Required: true}}},
		{name: "a package of the system", tools: tool("ffmpeg", true, "start"), want: []appinstall.Need{{Name: "ffmpeg", Required: true}}},
		{name: "optional with a download", tools: tool("uv", false, "start"), want: []appinstall.Need{{Name: "uv", Brought: true}}},
		{name: "something for a part of it", tools: tool("tmux", false, "develop"), want: []appinstall.Need{{Name: "tmux"}}},
		{name: "only to build it", tools: tool("java", true, "setup")},
	} {
		t.Run(test.name, func(t *testing.T) {
			manifest := fmt.Sprintf(`{"service":{"name":"tide-notes"},"components":{%s},"hostTools":[%s]}`, test.parts, test.tools)
			got, err := runtime.Missing(t.Context(), []byte(manifest))
			if err != nil {
				t.Fatal(err)
			}
			for i := range got {
				if !got[i].Brought || !got[i].Required {
					extra := got[i]
					extra.Brought, extra.Required = true, true
					if err := runtime.Provide(t.Context(), []byte(manifest), []appinstall.Need{extra}); !errors.Is(err, appinstall.ErrPlanChanged) {
						t.Fatalf("a system or optional installation was accepted: %v", err)
					}
				}
				if (got[i].Bytes > 0) != got[i].Brought {
					t.Errorf("the size of %+v", got[i])
				}
				got[i].Bytes, got[i].For = 0, ""
			}
			if !slices.Equal(got, test.want) {
				t.Fatalf("needs %+v, want %+v", got, test.want)
			}
		})
	}
}
