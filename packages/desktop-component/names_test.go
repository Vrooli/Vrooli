package desktopcomponent

import "testing"

func TestPackageChecksNamesForTheTargetBeforeExtraction(t *testing.T) {
	windows := Entry{OS: "windows", Desktop: &DesktopLaunch{}}
	for _, name := range []string{"CON", "lpt1.log", "aux .txt", "file.", "has-space ", "volume:stream", "dir\\file", "../outside", "/outside", "a/../b", "missing/parent.txt", "control\t"} {
		if err := windows.packagePaths()(name, false); err == nil {
			t.Fatalf("accepted Windows name %q", name)
		}
	}
	paths := windows.packagePaths()
	for _, name := range []string{"assets/", "assets/caf\u00e9.txt", "assets/cafe\u0301.txt", "assets/Menu.htm"} {
		if err := paths(name, name == "assets/"); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"assets/Menu.htm", "assets/menu.HTM", "ASSETS/MENU.htm", "assets/Menu.htm/file", "ASSETS"} {
		if err := paths(name, false); err == nil {
			t.Fatalf("alias %q accepted", name)
		}
	}
	linux := Entry{OS: "linux"}.packagePaths()
	for _, name := range []string{"Menu", "menu"} {
		if err := linux(name, false); err != nil {
			t.Fatal(err)
		}
	}
}
