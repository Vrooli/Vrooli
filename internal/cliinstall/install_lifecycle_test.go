//go:build linux

package cliinstall

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
	internalcapacity "github.com/vrooli/vrooli/internal/capacity"
	testresource "github.com/vrooli/vrooli/internal/resources/resourcestest"
	publiccapacity "github.com/vrooli/vrooli/packages/capacity"
)

// SIGTERM and SIGHUP end an ordinary Go process without running any cleanup,
// which used to strand the admission claim (and leave the detached build
// compiling). The build must stop and release instead.
func TestCLIInstallAdmissionReleasesLeaseOnTerminationSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP} {
		t.Run(sig.String(), func(t *testing.T) {
			lease := &admissionTestLease{}
			withAdmissionFactory(t, func(context.Context) (cliAdmissionBroker, error) {
				return admissionTestBroker{lease: lease, verdict: publiccapacity.Verdict{Kind: internalcapacity.VerdictGrant}}, nil
			}, time.Hour)
			started := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				done <- withCLIInstallAdmission(context.Background(), "scenario-demo", func(workCtx context.Context) error {
					close(started)
					<-workCtx.Done()
					return workCtx.Err()
				})
			}()
			<-started
			if err := syscall.Kill(os.Getpid(), sig); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-done:
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("error = %v, want the build cancelled by the signal", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("build did not stop on the signal")
			}
			if got := lease.releases.Load(); got != 1 {
				t.Fatalf("lease releases = %d, want 1", got)
			}
		})
	}
}

// The owner identity carries the holder's PID and start token so the ledger can
// release the claim when the holder is killed before it can.
func TestCLIBuildOwnerIDBindsProcessIdentity(t *testing.T) {
	id, err := cliBuildOwnerID("resource-demo")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`^cli-install:pid-(\d+)-(\d+):resource-demo-[0-9a-f]{24}$`).FindStringSubmatch(id)
	if match == nil {
		t.Fatalf("owner id %q does not carry pid and start token", id)
	}
	if pid, _ := strconv.Atoi(match[1]); pid != os.Getpid() {
		t.Fatalf("owner id pid = %d, want %d", pid, os.Getpid())
	}
	if want, err := internalcapacity.ProcessStartIdentity(os.Getpid()); err != nil || match[2] != want {
		t.Fatalf("owner id start token = %s, want %s (%v)", match[2], want, err)
	}
}

type coalescingInstaller struct {
	t        *testing.T
	started  chan struct{}
	release  chan struct{}
	calls    atomic.Int32
	inflight atomic.Int32
	overlap  atomic.Bool
}

func (i *coalescingInstaller) Install(_ context.Context, item InstallableCLI, installDir string) error {
	if i.inflight.Add(1) > 1 {
		i.overlap.Store(true)
	}
	defer i.inflight.Add(-1)
	if i.calls.Add(1) == 1 {
		close(i.started)
	}
	<-i.release
	binary := filepath.Join(installDir, item.BinaryName)
	if err := os.MkdirAll(installDir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(binary, validNativeExecutableHeader(), 0o755); err != nil {
		return err
	}
	fingerprint, err := computeResourceCLIFingerprint(item)
	if err != nil {
		return err
	}
	writeInstallMetadataFixture(i.t, binary+".build.meta", InstallMetadata{Fingerprint: fingerprint})
	return nil
}

// Identical concurrent rebuilds of one CLI used to compile once per caller (three
// resource-codex builds at once). The first builds; the others wait and accept
// the binary it installed.
func TestConcurrentRefreshesOfOneCLIBuildItOnce(t *testing.T) {
	fixture := testkitgo.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	writeGoResourceCLIManifest(t, fixture.Root, "postgres")
	testresource.WriteResourceCLIGoMod(t, fixture.Root, "postgres", "resource-postgres/cli")
	manager := mustManager(t, fixture.Root, fixture.Home)
	installer := &coalescingInstaller{t: t, started: make(chan struct{}), release: make(chan struct{})}
	manager.Installer = installer
	item, err := manager.DiscoverResourceCLI("postgres")
	if err != nil {
		t.Fatal(err)
	}
	canonical := manager.InstalledBinaryPath(item)

	var wg sync.WaitGroup
	errs := make(chan error, 3)
	refresh := func() {
		defer wg.Done()
		errs <- manager.RefreshCLI(context.Background(), KindResource, "postgres", canonical)
	}
	wg.Add(1)
	go refresh()
	<-installer.started
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go refresh()
	}
	time.Sleep(300 * time.Millisecond) // let the others reach the lock
	close(installer.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := installer.calls.Load(); got != 1 {
		t.Fatalf("installer ran %d times for three identical refreshes, want 1", got)
	}
	if installer.overlap.Load() {
		t.Fatal("two builds of one CLI ran at the same time")
	}
}
