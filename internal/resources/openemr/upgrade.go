package openemr

import (
	"context"
	"errors"
	"fmt"
)

// Upgrade changes only the owned application image. It preserves the database
// and site volumes and requires a verified snapshot before touching the source.
func (o *Owner) Upgrade(ctx context.Context, id, to string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "upgrade-"+id, func(opCtx context.Context) error { var e error; result, e = o.upgrade(opCtx, id, to); return e })
	return result, err
}

func (o *Owner) upgrade(ctx context.Context, id, to string) (Receipt, error) {
	if to != "8.5.0" {
		return Receipt{}, fmt.Errorf("only the pinned 8.5.0 target is supported")
	}
	before, err := o.Status(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	if before.Web != "healthy" {
		return Receipt{}, fmt.Errorf("refusing upgrade: instance %s is not healthy", id)
	}
	preUpgrade, err := o.snapshot(ctx, id)
	if err != nil {
		return Receipt{}, fmt.Errorf("refusing upgrade without verified pre-upgrade snapshot: %w", err)
	}
	_, _, app := o.names(id)
	c, ok, err := o.inspect(ctx, app)
	if err != nil {
		return Receipt{}, err
	}
	if !ok || !owns(c, id, "application") {
		return Receipt{}, ErrForeignObject
	}
	if c.Config.Image != o.Images.OpenEMR["8.4.1"] {
		return Receipt{}, fmt.Errorf("upgrade requires exact 8.4.1 source image; found %s", c.Config.Image)
	}
	if _, err = o.runner().Run(ctx, "stop", "--time", "15", app); err != nil {
		return Receipt{}, err
	}
	if _, err = o.runner().Run(ctx, "rm", app); err != nil {
		return Receipt{}, err
	}
	if err = o.ensureApp(ctx, app, "vrooli-openemr-"+id, id, to, o.Images.OpenEMR[to], mustPaths(o, id)); err != nil {
		return Receipt{}, o.rollbackUpgrade(ctx, id, preUpgrade.Snapshot, err)
	}
	result, err := o.waitReady(ctx, id, to)
	if err != nil {
		return Receipt{}, o.rollbackUpgrade(ctx, id, preUpgrade.Snapshot, err)
	}
	result.Details = "upgrade completed from pinned OpenEMR 8.4.1 to 8.5.0 after a hash-verified pre-upgrade snapshot"
	return result, nil
}

func (o *Owner) rollbackUpgrade(ctx context.Context, id, snapshot string, upgradeErr error) error {
	_, _, app := o.names(id)
	if c, ok, err := o.inspect(ctx, app); err != nil {
		return errors.Join(upgradeErr, err)
	} else if ok {
		if !owns(c, id, "application") {
			return errors.Join(upgradeErr, ErrForeignObject)
		}
		if c.State.Status == "running" {
			if _, err = o.runner().Run(ctx, "stop", "--time", "15", app); err != nil {
				return errors.Join(upgradeErr, err)
			}
		}
		if _, err = o.runner().Run(ctx, "rm", app); err != nil {
			return errors.Join(upgradeErr, err)
		}
	}
	if _, err := o.restore(ctx, id, snapshot); err != nil {
		return errors.Join(fmt.Errorf("OpenEMR upgrade failed: %w", upgradeErr), fmt.Errorf("pre-upgrade restore failed: %w", err))
	}
	return fmt.Errorf("OpenEMR upgrade failed and the pre-upgrade snapshot was restored: %w", upgradeErr)
}
func mustPaths(o *Owner, id string) paths { p, _ := o.paths(id); return p }
