package ops

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/google/uuid"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"

	"image-tools/internal/diskpolicy"
	"image-tools/internal/video"
)

// Ingest and render both own a single temporary directory and disk lease.
// A failed storage write can leave bytes outside this directory. Leave its
// receipt for reconciliation, even when the local work files were removed.
type clipWork struct {
	ctx     context.Context
	cancel  context.CancelFunc
	stopped <-chan struct{}
	lease   sharedcapacity.DiskJobLease
	dir     string
	pending bool
	logger  *log.Logger
}

func (h videoJobs) workspace(ctx context.Context, root, owner, job string, size int64) (*clipWork, error) {
	if h.disk == nil {
		return nil, errors.New("video disk admission is unavailable")
	}
	attempt := uuid.NewString()
	id, kind := attempt, "ingest"
	if job != "" {
		id, kind = job+"/attempt/"+attempt, "edit"
	}
	lease, err := h.disk.ReserveDiskJob(ctx, diskpolicy.Request("image-tools:"+owner, id,
		[]sharedcapacity.DiskJobPath{{Path: root, Role: "video-media", PeakBytes: size}}))
	if err != nil {
		return nil, err
	}
	w := &clipWork{logger: h.logger, lease: lease}
	w.ctx, w.cancel, w.stopped = maintainDiskLease(ctx, lease, importLinkHeartbeatInterval)
	// The attempt ID connects leftover scratch to its disk receipt.
	w.dir, err = os.MkdirTemp(root, ".video-"+kind+"-"+attempt+"-")
	if err != nil {
		return nil, errors.Join(err, w.close(false))
	}
	return w, nil
}

func (w *clipWork) close(published bool) error {
	w.cancel()
	<-w.stopped
	if w.dir != "" {
		if err := os.RemoveAll(w.dir); err != nil {
			return fmt.Errorf("remove video scratch: %w", err)
		}
	}
	if w.pending {
		return nil
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(w.ctx), 10*time.Second)
	defer cancel()
	_, err := w.lease.Complete(cleanup)
	if err != nil {
		w.logger.Printf("video: finalize disk receipt %s: %v", w.lease.Reservation().JobID, err)
		if published {
			return nil
		}
	}
	return err
}

func (p *clipCommand) scratchBytes() (int64, error) {
	budget := p.mediaBudget() + maxClipReferenceBytes
	switch {
	case p.OCR != nil:
		// The report, its publication copy and the input raster may coexist.
		return budget + 3*videoOCRReportLimit + p.OCR.ScratchBytes(), nil
	case p.Analyze != nil:
		return budget + (64 << 10), nil
	}
	var native int64
	var err error
	if p.Generate != nil {
		native, err = p.Generate.ScratchBytes()
	} else if p.operation == video.AnimateOperation && p.Conditioned.HasNativeSettings() {
		native, err = p.Conditioned.GenerationRequest().ScratchBytes()
	}
	return budget + 2*videoOutputBudget + native, err
}

func (h videoJobs) renderWork(ctx context.Context, job string, p *clipCommand) (*clipWork, error) {
	size, err := p.scratchBytes()
	if err != nil {
		return nil, err
	}
	root, err := h.store.ReservationRoot(ctx)
	if err != nil {
		return nil, err
	}
	boot, known := currentVideoBootIdentity()
	if known {
		if _, err := recoverPreviousBootVideoScratch(root, boot); err != nil {
			h.logger.Printf("video: previous-boot scratch recovery: %v", err)
		}
	}
	w, err := h.workspace(ctx, root, p.operation, job, size)
	if err != nil {
		return nil, err
	}
	if known {
		if err := markVideoScratch(w.dir, boot); err != nil {
			return nil, errors.Join(fmt.Errorf("mark video scratch owner: %w", err), w.close(false))
		}
	}
	return w, nil
}
