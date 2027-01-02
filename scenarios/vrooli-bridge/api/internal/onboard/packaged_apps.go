package onboard

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// A computer set up for rent has nothing to build with and is small. The apps
// its preset names are therefore sent finished, as the packages the app library
// installs, which a start runs as they are.

// AppPackager makes those packages on the control plane.
type AppPackager interface {
	// Ready says why the app cannot be packaged here, or nothing.
	Ready(ctx context.Context, app string) error
	// Package makes it for the given computer. done removes the file.
	Package(ctx context.Context, app string, target NodePlatform) (archive string, done func(), err error)
}

// vrooliPackager uses the installed vrooli. A CLI run from the tree would act on
// this computer's live records with code nobody has activated.
type vrooliPackager struct {
	root string
}

// NewAppPackager packages the apps of the checkout at root.
func NewAppPackager(root string) AppPackager { return vrooliPackager{root: root} }

func (p vrooliPackager) command(ctx context.Context, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, "vrooli", args...)
	command.Dir = p.root
	// Programs without C libraries run on any computer of the same kind.
	command.Env = append(command.Environ(), "CGO_ENABLED=0")
	return command
}

func (p vrooliPackager) Ready(ctx context.Context, app string) error {
	if _, err := os.Stat(filepath.Join(p.root, "scenarios", app, "ui", "dist", "index.html")); err != nil {
		return fmt.Errorf("the screens of %s are not built here", app)
	}
	if err := p.command(ctx, "scenario", "package", "--help").Run(); err != nil {
		return fmt.Errorf("the vrooli installed here makes no app packages yet; update it first")
	}
	return nil
}

func (p vrooliPackager) Package(ctx context.Context, app string, target NodePlatform) (string, func(), error) {
	if target.OS != runtime.GOOS || target.Arch != runtime.GOARCH {
		return "", nil, fmt.Errorf("a package is made for %s/%s here, and that computer is %s/%s", runtime.GOOS, runtime.GOARCH, target.OS, target.Arch)
	}
	stage, err := os.MkdirTemp("", "vrooli-bridge-package-*")
	if err != nil {
		return "", nil, err
	}
	done := func() { _ = os.RemoveAll(stage) }
	if said, err := p.command(ctx, "scenario", "package", app, "--stage", stage).CombinedOutput(); err != nil {
		done()
		lines := strings.Split(strings.TrimSpace(string(said)), "\n")
		return "", nil, fmt.Errorf("package %s: %w: %s", app, err, lines[len(lines)-1])
	}
	return filepath.Join(stage, "component.tar.gz"), done, nil
}

// sendOnlyPackagedApps sends the apps to a computer that joined earlier and
// changes nothing else there.
func (s *service) sendOnlyPackagedApps(ctx context.Context, opID string, seq *uint64, conn Conn, in StartInput) {
	platform, err := s.driver.DetectPlatform(ctx, conn)
	if err != nil {
		s.finishFailed(ctx, opID, seq, FailurePrebuiltArtifacts, 0, "node platform detection failed: "+err.Error(), "")
		return
	}
	s.sendPackagedApps(ctx, opID, seq, conn, platform, trimField(in.CheckoutDir), in)
	s.finishPaired(ctx, opID, "", 0)
}

// sendPackagedApps puts the preset's apps on the computer that joined. One that
// does not arrive is said and leaves the computer joined.
func (s *service) sendPackagedApps(ctx context.Context, opID string, seq *uint64, conn Conn, platform NodePlatform, treeDir string, in StartInput) {
	for _, app := range presetPackages[strings.ToLower(trimField(in.SetupPreset))] {
		s.emit(ctx, opID, seq, StepPackagedApps, StepStatusStarted, "sending "+app+" as a finished package")
		if err := s.sendPackagedApp(ctx, conn, platform, app, treeDir, in.WorkingTree()); err != nil {
			s.emit(ctx, opID, seq, StepPackagedApps, StepStatusFailed, app+" did not arrive: "+err.Error())
			continue
		}
		s.emit(ctx, opID, seq, StepPackagedApps, StepStatusOK, app+" is there, built")
	}
}

func (s *service) sendPackagedApp(ctx context.Context, conn Conn, platform NodePlatform, app, treeDir string, shipsFiles bool) error {
	if s.packager == nil || !shipsFiles {
		return fmt.Errorf("this join ships no files to put it into")
	}
	archive, done, err := s.packager.Package(ctx, app, platform)
	if err != nil {
		return err
	}
	defer done()
	return s.driver.SendApp(ctx, conn, platform, app, archive, treeDir)
}

// packagesReady is what a try answers for the preset's apps.
func (s *service) packagesReady(ctx context.Context, in StartInput) error {
	for _, app := range presetPackages[strings.ToLower(trimField(in.SetupPreset))] {
		if s.packager == nil || !in.WorkingTree() {
			return fmt.Errorf("%s can only be sent with the files of this computer", app)
		}
		if err := s.packager.Ready(ctx, app); err != nil {
			return err
		}
	}
	return nil
}
