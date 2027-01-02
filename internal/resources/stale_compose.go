package resources

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/vrooli/vrooli/internal/artifactlock"
	deployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func (c *Controller) pruneStaleCompose(m ResourceManifest, apply bool) (ArtifactRetentionPlan, error) {
	plan := ArtifactRetentionPlan{Resource: m.Name, StaleCompose: true, Applied: apply}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	cache, keys, err := c.composeRetentionTarget(ctx, m)
	if err != nil || len(keys) == 0 {
		return plan, err
	}
	unlock, err := acquireComposeCacheOwnerLock(ctx, cache.lockRoot)
	if err != nil {
		return plan, err
	}
	defer unlock()
	return cache.sweepStale(ctx, keys, time.Now().Add(-72*time.Hour), plan)
}

func (cache composeStepCache) sweepStale(ctx context.Context, keys []deployment.ArtifactCacheKey, before time.Time, plan ArtifactRetentionPlan) (ArtifactRetentionPlan, error) {
	entries, err := os.ReadDir(cache.root)
	if os.IsNotExist(err) {
		return plan, nil
	}
	if err != nil {
		return plan, err
	}
	real, err := filepath.EvalSymlinks(cache.root)
	if err != nil || real != cache.root {
		return plan, os.ErrInvalid
	}
	root, err := os.Stat(cache.root)
	if err != nil {
		return plan, err
	}
	device, _, _ := artifactFileIdentity(root)
	uses := map[artifactInode]*artifactFileUse{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(cache.root, entry.Name())
		key, ok := deployment.StaleComposeKey(path, keys, before)
		if !ok {
			continue
		}
		err := func() error {
			unlock, err := artifactlock.AcquireWithPathContext(ctx, "compose-"+key.SourceIdentity, func(string) (string, error) { return filepath.Join(cache.lockRoot, key.SourceIdentity+".lock"), nil })
			if err != nil {
				return err
			}
			defer unlock()
			if fresh, ok := deployment.StaleComposeKey(path, keys, before); !ok || fresh != key {
				return os.ErrInvalid
			}
			// A recently edited descendant, a mount crossing or an unreadable
			// subtree disqualifies the entire entry. Never follow payload links.
			local := map[artifactInode]*artifactFileUse{}
			held := false
			err = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if ctx.Err() != nil {
					return ctx.Err()
				}
				info, err := d.Info()
				if err != nil {
					return err
				}
				id, links, size := artifactFileIdentity(info)
				if id.dev != device.dev || !info.ModTime().Before(before) || !(info.IsDir() || info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0) {
					held = true
					return fs.SkipAll
				}
				if info.Mode().IsRegular() && id != (artifactInode{}) {
					noteArtifactFileUse(local, id, links, size)
				}
				return nil
			})
			if err != nil || held {
				return err
			}
			// Age and a valid manifest do not prove that nobody repurposed
			// this directory. Verify the actual payload under both locks.
			if _, valid, inspectErr := deployment.InspectCachedArtifacts(ctx, cache.root, key); inspectErr != nil || !valid {
				return inspectErr
			}
			for id, use := range local {
				if prior := uses[id]; prior != nil {
					prior.found += use.found
				} else {
					uses[id] = use
				}
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if plan.Applied {
				if err := os.RemoveAll(path); err != nil {
					return err
				}
			}
			plan.StalePaths = append(plan.StalePaths, path)
			return nil
		}()
		if err != nil {
			return plan, err
		}
	}
	plan.ReclaimableBytes = reclaimableArtifactBytes(uses)
	if plan.Applied {
		plan.RemovedBytes = plan.ReclaimableBytes
	}
	return plan, nil
}
