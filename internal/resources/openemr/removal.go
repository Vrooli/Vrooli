package openemr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

func (o *Owner) Remove(ctx context.Context, id string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	var result Receipt
	err := o.withAdmission(ctx, "remove-"+id, func(opCtx context.Context) error {
		var removeErr error
		result, removeErr = o.remove(opCtx, id)
		return removeErr
	})
	return result, err
}

// remove runs the owner-verified teardown while the resource's persistent
// data and Docker storage paths are covered by one admission lease.
func (o *Owner) remove(ctx context.Context, id string) (Receipt, error) {
	if _, err := o.Stop(ctx, id); err != nil {
		return Receipt{}, err
	}
	network, db, app := o.names(id)
	for _, n := range []string{app, db} {
		c, ok, err := o.inspect(ctx, n)
		if err != nil {
			return Receipt{}, err
		}
		if !ok {
			continue
		}
		kind := "application"
		if n == db {
			kind = "database"
		}
		if !owns(c, id, kind) {
			return Receipt{}, ErrForeignObject
		}
		if _, err = o.runner().Run(ctx, "rm", n); err != nil {
			return Receipt{}, err
		}
	}
	out, err := o.runner().Run(ctx, "network", "inspect", network)
	if err == nil {
		var rows []struct {
			Labels map[string]string `json:"Labels"`
		}
		if json.Unmarshal(out, &rows) != nil || len(rows) == 0 || rows[0].Labels[labelResource] != "openemr" || rows[0].Labels[labelInstance] != id {
			return Receipt{}, ErrForeignObject
		}
		if _, err = o.runner().Run(ctx, "network", "rm", network); err != nil {
			return Receipt{}, err
		}
	} else if !dockerObjectMissing(err, "network") {
		// Only an explicit not-found response means the owned network is already
		// absent. A daemon/permission/transport error must not be reported as a
		// successful cleanup because the network state is unknown.
		return Receipt{}, fmt.Errorf("inspect OpenEMR network before removal: %w", err)
	}
	p, _ := o.paths(id)
	if err := rejectSymlinkPath(p.Root); err != nil {
		return Receipt{}, err
	}
	// MariaDB's entrypoint may map its mysql UID to an unprivileged host UID.
	// The instance parent is mode 0700 and Remove has verified every Docker
	// object above, so briefly make this one private tree traversable by the
	// resource owner immediately before deleting it.
	if _, err := os.Stat(p.Root); err == nil {
		_, err = o.runner().Run(ctx, "run", "--rm", "--network", "none", "--user", "0", "--mount", "type=bind,src="+p.Root+",dst=/cleanup", "--entrypoint", "/bin/sh", o.Images.Database, "-c", "chmod -R a+rwX /cleanup")
		if err != nil {
			return Receipt{}, fmt.Errorf("prepare private instance tree for owner removal: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, err
	}
	if err = os.RemoveAll(p.Root); err != nil {
		return Receipt{}, err
	}
	if err = os.Remove(p.Secret); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, err
	}
	if err = rejectSymlinkPath(p.LegacySecret); err != nil {
		return Receipt{}, err
	}
	if err = os.Remove(p.LegacySecret); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Receipt{}, err
	}
	for _, path := range []string{p.Root, p.Secret, p.LegacySecret} {
		if _, err = o.lstatPath(path); err == nil {
			return Receipt{InstanceID: id, Status: "cleanup_unverified", Details: "owned containers and network removal attempted; host data and secret absence could not be confirmed"}, fmt.Errorf("OpenEMR cleanup incomplete: %s still exists", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return Receipt{InstanceID: id, Status: "cleanup_unverified", Details: "owned containers and network removal attempted; host data and secret absence could not be confirmed"}, fmt.Errorf("verify OpenEMR cleanup at %s: %w", path, err)
		}
	}
	return Receipt{InstanceID: id, Status: "removed", Details: "owned containers, network, synthetic instance data and OpenEMR login secret removed; Kopia recovery material retained while its external repository may exist"}, nil
}

func dockerObjectMissing(err error, kind string) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "no such "+kind) || strings.Contains(msg, kind+" not found")
}
