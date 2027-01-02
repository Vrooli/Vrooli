package controlplane

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	nodestate "github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/appdata"
	"github.com/vrooli/vrooli/internal/operatorstate"
)

// Parcel is a whole copy of what an app keeps, on its way to another computer.
type Parcel = appdata.Parcel

// CarryRefusal is why an app's data was left as it is. Its text is written for a
// person.
type CarryRefusal = appdata.Refusal

// ErrAppBusy: another program is changing the app right now.
var ErrAppBusy = appdata.ErrBusy

const refuseRunning = CarryRefusal("This app has to be put away before what it keeps can be moved.")

// HandOver copies what an app keeps, to be carried to another computer. The app
// is put away first, and does not start while the copy is made. See
// appdata.Store.HandOver for the key and for done.
func (d *Door) HandOver(ctx context.Context, id, key string, done bool) (Parcel, error) {
	data, _, err := d.dataOf(ctx, id)
	if err != nil {
		return Parcel{}, err
	}
	return data.HandOver(ctx, key, done, func() error { return d.atRest(ctx, id) })
}

// TakeIn puts what came from another computer in its place. It never replaces
// what was made here, and takes only folders that a computer sent.
func (d *Door) TakeIn(ctx context.Context, id string, parcel Parcel, key string) error {
	data, appsRoot, err := d.dataOf(ctx, id)
	if err != nil {
		return err
	}
	arrivals := []string{
		appdata.ArrivedDir(appsRoot),
		// Vrooli Bridge puts folders there on a computer that joined.
		filepath.Join(nodestate.DefaultStateDir(runtime.GOOS, d.home, os.Getenv), "files"),
	}
	return data.TakeIn(ctx, parcel, key, arrivals, func() error { return d.atRest(ctx, id) })
}

// KeptBytes is how much each of these apps keeps: what HandOver would copy. It
// changes nothing, and a running app stays as it is and may still change the
// answer. An app that couldn't be read is missing, and the error names it.
func (d *Door) KeptBytes(ctx context.Context, ids ...string) (map[string]uint64, error) {
	h, err := d.look(ctx)
	if err != nil {
		return nil, err
	}
	root, err := d.appsRoot()
	if err != nil {
		return nil, err
	}
	sizes, failed := make(map[string]uint64, len(ids)), error(nil)
	for _, id := range ids {
		_, err := h.app(id)
		if err == nil {
			var kept appdata.Look
			if kept, err = appdata.Open(d.home, root, id).Look(ctx); err == nil {
				sizes[id] = kept.Bytes
				continue
			}
		}
		failed = errors.Join(failed, fmt.Errorf("%s: %w", id, err))
	}
	return sizes, failed
}

// ArrivedDir is where a parcel from another computer is put on this one.
func (d *Door) ArrivedDir() (string, error) {
	root, err := d.appsRoot()
	return appdata.ArrivedDir(root), err
}

// dataOf opens what an app keeps, after finishing what a cut-off change left.
func (d *Door) dataOf(ctx context.Context, id string) (appdata.Store, string, error) {
	h, err := d.look(ctx)
	if err != nil {
		return appdata.Store{}, "", err
	}
	app, err := h.app(id)
	if err != nil {
		return appdata.Store{}, "", err
	}
	if err := h.atRest(id); err != nil {
		return appdata.Store{}, "", err
	}
	if err := appdata.BeforeStart(ctx, d.root, d.home, id, app.Path); err != nil {
		return appdata.Store{}, "", err
	}
	root, err := d.appsRoot()
	return appdata.Open(d.home, root, id), root, err
}

func (d *Door) appsRoot() (string, error) {
	contract, err := repocontract.LoadDefault(d.root)
	if err != nil {
		return "", errors.Join(errors.New("the place for apps is not known"), err)
	}
	return contract.AppsRoot(d.home)
}

func (d *Door) atRest(ctx context.Context, id string) error {
	h, err := d.look(ctx)
	if err != nil {
		return err
	}
	return h.atRest(id)
}

// atRest is nil when the app does not run and nothing keeps it up.
func (h *house) atRest(id string) error {
	app, err := h.app(id)
	if err != nil {
		return err
	}
	if app.Locked() {
		return ErrLocked
	}
	if _, active := h.instances[id]; active || h.mode(app) == operatorstate.ModeAlwaysOn {
		return refuseRunning
	}
	return nil
}
