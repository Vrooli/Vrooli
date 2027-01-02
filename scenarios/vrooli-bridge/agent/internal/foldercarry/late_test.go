package foldercarry

import (
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"

	"github.com/vrooli/api-core/folders"
)

// Told to let go in the moment it put the folder in place, the agent still says
// that it is there, before it says that it has let go.
func TestAFolderPutInPlaceIsReportedAlsoWhenItIsToLetGo(t *testing.T) {
	h := newHome(t)
	from := filepath.Join(t.TempDir(), "work")
	index, d := largeWork(t, from)
	source, err := folders.OpenSource(from, index, d)
	must(t, err)
	defer source.Close()
	h.source = source
	var cut atomic.Bool
	cut.Store(true)
	answers := h.server.Config.Handler
	h.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cut.Load() && strings.HasSuffix(r.URL.Path, "/report") {
			panic(http.ErrAbortHandler)
		}
		answers.ServeHTTP(w, r)
	})
	c := newComputer(t, h, "n", t.TempDir(), nil)
	c.Handle(&channelv1.FolderCommand{Action: take, TransferId: "t1", Path: "work", IfThere: "refuse", Description: d.ToProto()})
	eventually(t, "it is not in place", func() bool { j := c.job("t1"); return j != nil && j.snapshot().Done != "" })
	c.Handle(&channelv1.FolderCommand{Action: forget, TransferId: "t1"})
	eventually(t, "it did not let go", func() bool { return c.job("t1") == nil })
	cut.Store(false)
	h.wait("n", "that it let go", state(folders.ReportForgotten))
	var said []folders.ReportState
	for _, r := range h.said("n") {
		if r.State != folders.ReportMoving {
			said = append(said, r.State)
		}
	}
	if len(said) != 2 || said[0] != folders.ReportPlaced || said[1] != folders.ReportForgotten {
		t.Fatalf("it said %v", said)
	}
}
