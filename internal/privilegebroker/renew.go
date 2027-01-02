package privilegebroker

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
)

// RenewalSession asks for the administrator password when it is first used.
type RenewalSession interface {
	SetupPrivilegeSession
	io.Closer
}

// Renewal makes the installed helper the same program as another vrooli.
type Renewal struct {
	Program string // the vrooli whose helper is wanted
	Root    string // the Vrooli folder it belongs to
	// Session is that program as administrator.
	Session func(context.Context) RenewalSession
	// Password asks for the administrator password.
	Password func(context.Context) error

	installed string // replaced only by tests
}

// Installed says whether this computer has a helper at all.
func (r Renewal) Installed() bool {
	_, err := os.Stat(r.helper())
	return err == nil
}

func (r Renewal) helper() string {
	if r.installed != "" {
		return r.installed
	}
	return installedBinary
}

// Needed is false on a computer without a helper: renewing never adds one.
func (r Renewal) Needed() (bool, error) {
	now, err := digestOf(r.helper())
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	want, err := digestOf(r.Program)
	return err == nil && now != want, err
}

// Ask asks for the administrator password and changes nothing. What takes a
// person's time is over then, and Run finds the answer still valid.
func (r Renewal) Ask(ctx context.Context) error {
	if err := r.Password(ctx); err != nil {
		return fmt.Errorf("renew Vrooli's administrator helper: %w", err)
	}
	return nil
}

// Run lets that program install its own helper, so that an older vrooli brings
// back the one it knows. The program running now leads: an older one builds
// itself anew as administrator, and what it then installs is not itself.
func (r Renewal) Run(ctx context.Context) error {
	session := r.Session(ctx)
	installer := DefaultInstallerForRepo(r.Program, r.Root)
	installer.SetupSession = session
	_, err := installer.InstallForSetup(ctx, "ask", nil, nil)
	if err = errors.Join(err, session.Close()); err != nil {
		return fmt.Errorf("renew Vrooli's administrator helper: %w", err)
	}
	if needed, err := r.Needed(); err != nil || needed {
		return errors.Join(errors.New("Vrooli's administrator helper was not renewed"), err)
	}
	return nil
}

func digestOf(path string) ([sha256.Size]byte, error) {
	var sum [sha256.Size]byte
	file, err := os.Open(path) // #nosec G304 -- one of the two programs above.
	if err != nil {
		return sum, err
	}
	defer file.Close()
	hash := sha256.New()
	_, err = io.Copy(hash, file)
	copy(sum[:], hash.Sum(nil))
	return sum, err
}
