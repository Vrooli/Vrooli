package openemr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/vrooli/internal/capacity"
)

// withAdmission covers the exact data directory and Docker root used by a
// bounded owner operation. The request is atomic across both paths, and the
// lease remains live until every command has returned and the receipt is
// complete.
func (o *Owner) withAdmission(ctx context.Context, job string, operation func(context.Context) error) error {
	return o.withAdmissionPeak(ctx, job, 2<<30, 3<<30, operation)
}

func (o *Owner) withAdmissionPeak(ctx context.Context, job string, dataPeak, dockerPeak int64, operation func(context.Context) error) error {
	return o.withAdmissionExtra(ctx, job, dataPeak, dockerPeak, nil, operation)
}

func (o *Owner) withAdmissionExtra(ctx context.Context, job string, dataPeak, dockerPeak int64, extra []capacity.DiskJobPath, operation func(context.Context) error) error {
	if o.Admission == nil {
		return errors.New("openemr resource: host disk admission unavailable")
	}
	rootBytes, err := o.runner().Run(ctx, "info", "--format", "{{.DockerRootDir}}")
	if err != nil {
		return errors.Join(ErrDockerUnavailable, err)
	}
	root := strings.TrimSpace(string(rootBytes))
	if root == "" {
		return errors.New("openemr resource: Docker did not report its storage root")
	}
	dataPath := o.DataRoot
	for {
		if _, e := os.Stat(dataPath); e == nil {
			break
		} else if !os.IsNotExist(e) {
			return e
		}
		parent := filepath.Dir(dataPath)
		if parent == dataPath {
			return fmt.Errorf("no existing ancestor for OpenEMR data root %s", o.DataRoot)
		}
		dataPath = parent
	}
	paths := []capacity.DiskJobPath{
		{Path: dataPath, Role: "OpenEMR persistent instance and recovery data", PeakBytes: dataPeak},
		{Path: root, Role: "OpenEMR isolated container and volume growth", PeakBytes: dockerPeak, DockerRootDir: true},
	}
	paths = append(paths, extra...)
	job = fmt.Sprintf("%s-%d", job, time.Now().UTC().UnixNano())
	lease, err := o.Admission.ReserveJob(ctx, "resource:openemr", job, paths, diskFloorBytes)
	if err != nil {
		return fmt.Errorf("admit OpenEMR %s: %w", job, err)
	}
	opCtx, cancel := context.WithCancel(ctx)
	stop := make(chan struct{})
	hbDone := make(chan error, 1)
	go func() {
		t := time.NewTicker(5 * time.Minute)
		defer t.Stop()
		for {
			select {
			case <-stop:
				hbDone <- nil
				return
			case <-opCtx.Done():
				hbDone <- opCtx.Err()
				return
			case <-t.C:
				if e := lease.Heartbeat(opCtx); e != nil {
					cancel()
					hbDone <- e
					return
				}
			}
		}
	}()
	workErr := operation(opCtx)
	cancel()
	close(stop)
	heartbeatErr := <-hbDone
	completeErr := lease.Complete(context.Background())
	if errors.Is(heartbeatErr, context.Canceled) {
		heartbeatErr = nil
	}
	return errors.Join(workErr, heartbeatErr, completeErr)
}
