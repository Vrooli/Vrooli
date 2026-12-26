//go:build rehearsal && linux

package rehearsal

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/platform-go/nodestate"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	destinationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations"
	destinationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations/destinations_v1connect"
	"google.golang.org/protobuf/types/known/durationpb"
)

// startKeeper adds Data Backup Manager, with one folder that takes backups.
func (t *town) startKeeper() {
	t.Helper()
	if _, err := os.Stat(box + "/kopia"); err != nil {
		t.skip("keeping an ended rental's files", "kopia is not installed on this computer")
		t.SkipNow()
	}
	home := t.home("home")
	check(t, os.MkdirAll(home+"/bin", 0o700))
	check(t, os.Symlink(bin+"/resource-kopia", home+"/bin/resource-kopia"))
	check(t, os.Symlink(box+"/kopia", home+"/bin/kopia"))
	port := freePort(t)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	p := t.start("Data Backup Manager", filepath.Join(home, "keeper"), append(t.common("home", port), t.packaged()...), bin+"/data-backup-manager-api")
	t.healthy(p, base)
	t.publish("home", "data-backup-manager", p.cmd.Process.Pid, map[string]int{"api": port})
	place := must[string](t)(os.MkdirTemp(box+"/drive", "backups-"))
	_, err := destinationsconnect.NewDestinationsServiceClient(http.DefaultClient, base, t.signedIn()).CreateDestination(t.Context(), connect.NewRequest(&destinationsv1.CreateDestinationRequest{
		Name: "backup-drive", BackendKind: destinationsv1.BackendKind_BACKEND_KIND_FILESYSTEM, Location: place, CapBytes: 1 << 30, AcknowledgeUnrepairableFilesystem: true}))
	check(t, err)
}

// files is the folder of a joined server that comes home with it.
func (t *town) files(server string) string {
	t.Helper()
	t.install.mu.Lock()
	home := t.home(t.install.disk[server])
	t.install.mu.Unlock()
	return filepath.Join(nodestate.DefaultStateDir(runtime.GOOS, home, func(string) string { return "" }), "files")
}

// joined waits until a rented computer answers, and gives its address.
func (p person) joined(id string) string {
	p.Helper()
	at := ""
	p.until("the rented computer to answer", 90*time.Second, func() bool {
		p.install.deleted()
		p.install.mu.Lock()
		defer p.install.mu.Unlock()
		at = ""
		for host := range p.install.on {
			at = host
		}
		return at != "" && p.computer(id).GetNodeId() != "" && p.computer(id).GetReading().GetAt().IsValid()
	})
	return at
}

// What was on a rental is kept when it ends, and is on the computer that
// brings it back.
func TestKeptFilesComeBack(real *testing.T) { // [REQ:COMPUTEM-P0-006]
	p := ready(real)
	p.startMonitor()
	p.startKeeper()
	p.install.works.Store(true)
	id := p.rented(small, "Graphics box", 2*time.Hour)
	first := p.joined(id)
	awkward(p, p.files(first))
	want := tree(p, p.files(first))

	p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_EndNow{EndNow: &rentalv1.EndNow{CopyFiles: true}}})
	r := p.receipt(id, 3*time.Minute)
	if r.GetFiles().GetState() != "copied" || !r.GetCanBringBack() {
		p.Fatalf("it is gone, and its files are %v, bring back: %v", r.GetFiles(), r.GetCanBringBack())
	}
	p.agree()

	back := p.do(&rentalv1.Change{ComputerId: id, Action: &rentalv1.Change_BringBack{BringBack: &rentalv1.BringBack{Duration: durationpb.New(time.Hour)}}}).GetComputerId()
	second := p.joined(back)
	for _, old := range must[[]*rentalv1.Receipt](p)(p.ended()) {
		if old.GetRentalId() == r.GetRentalId() && old.GetCanBringBack() {
			p.Error("a receipt brings it back a second time")
		}
	}
	if second == first {
		p.Fatalf("it is still the old server, %s", first)
	}
	p.until("its files to be back", 3*time.Minute, func() bool { return len(tree(p, p.files(second))) >= len(want) })
	p.until("the copy to be done", time.Minute, func() bool { return p.computer(back).GetState() == computersv1.ComputerState_COMPUTER_STATE_ON })
	p.same("what came back", want, tree(p, p.files(second)))
	p.do(endNow(back))
	p.receipt(back, time.Minute)
	p.agree()
}
