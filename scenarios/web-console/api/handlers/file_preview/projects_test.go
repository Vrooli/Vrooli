package file_preview

import (
	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/file_preview"
	"os"
	"path/filepath"
	"testing"
)

func TestProjectFolders(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, child := range []string{"app", ".private"} {
		if err := os.Mkdir(filepath.Join(home, child), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "notes"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	browse := func(path string) (*pb.ListProjectFoldersResponse, error) {
		r, e := new(connectHandler).ListProjectFolders(t.Context(), connect.NewRequest(&pb.ListProjectFoldersRequest{Path: path}))
		if e != nil {
			return nil, e
		}
		return r.Msg, nil
	}
	r, e := browse("")
	if e != nil || r.Parent != "" || len(r.Folders) != 1 || r.Folders[0] != "app" {
		t.Fatal(r, e)
	}
	child, e := browse(filepath.Join(home, "app"))
	if e != nil || child.Parent != home {
		t.Fatal(child, e)
	}
	if _, e := browse(filepath.Dir(home)); e == nil {
		t.Fatal("escaped home")
	}
	link := filepath.Join(home, "outside")
	if os.Symlink(filepath.Dir(home), link) == nil {
		if _, e := browse(link); e == nil {
			t.Fatal("followed outside link")
		}
	}
}
