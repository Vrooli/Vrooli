package hyperframes

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/vrooli/vrooli/packages/capacity"
)

// InvocationAdmission describes this invocation, including exact-output reuse.
// The immutable render bundle remains the receipt of the original rendering.
type InvocationAdmission struct {
	OwnerID      string                    `json:"owner_id"`
	RAMBytes     int64                     `json:"ram_bytes"`
	CPUMilli     int64                     `json:"cpu_milli"`
	Verdict      string                    `json:"verdict"`
	Reason       string                    `json:"reason,omitempty"`
	Release      string                    `json:"release"`
	DiskJob      *capacity.DiskJobReceipt  `json:"disk_job,omitempty"`
	DiskHeadroom *capacity.DiskJobHeadroom `json:"disk_headroom,omitempty"`
}

type renderBroker interface {
	Admit(context.Context, capacity.Work) (capacity.RenewableLease, capacity.Verdict, error)
	ReserveDiskJob(context.Context, capacity.DiskJobRequest) (capacity.DiskJobLease, error)
	AttachDiskJobLease(context.Context, capacity.DiskJobCredential) (capacity.DiskJobLease, error)
	Close() error
}

type renderBrokerFactory func(context.Context) (renderBroker, error)

func newRenderBroker(ctx context.Context) (renderBroker, error) {
	return capacity.NewBroker(ctx, "")
}

// renewalMaintainer keeps a lease renewed while work runs. Production uses
// capacity.Maintain; tests shorten the cadence.
type renewalMaintainer func(context.Context, capacity.RenewableLease) *capacity.Scope

// renderLease renews the render's RAM/CPU claim and, once attached, its disk
// job lease, under one heartbeat.
type renderLease struct {
	capacity.RenewableLease
	admission *InvocationAdmission
	mu        sync.Mutex
	disk      capacity.DiskJobLease
}

// attachDisk starts renewing disk. The heartbeat goroutine then owns
// admission.DiskJob until the scope's renewal is stopped.
func (l *renderLease) attachDisk(disk capacity.DiskJobLease) {
	l.mu.Lock()
	l.disk = disk
	l.mu.Unlock()
}

func (l *renderLease) Heartbeat(ctx context.Context) error {
	err := l.RenewableLease.Heartbeat(ctx)
	l.mu.Lock()
	disk := l.disk
	l.mu.Unlock()
	if err != nil || disk == nil {
		return err
	}
	err = disk.Heartbeat(ctx)
	reservation := disk.Reservation()
	l.admission.DiskJob = &reservation
	return err
}

var errOwnedCleanup = errors.New("owned render cleanup is unverified")

func withRenderAdmission(ctx context.Context, memoryMiB int, factory renderBrokerFactory, maintain renewalMaintainer, work func(context.Context) (Receipt, error)) (result Receipt, resultErr error) {
	return withRenderAdmissionAndDisk(ctx, memoryMiB, factory, maintain, nil, "", work)
}

func withRenderAdmissionAndDisk(ctx context.Context, memoryMiB int, factory renderBrokerFactory, maintain renewalMaintainer, diskPaths []capacity.DiskJobPath, diskLeaseFile string, work func(context.Context) (Receipt, error)) (result Receipt, resultErr error) {
	a := &InvocationAdmission{RAMBytes: int64(memoryMiB) << 20, CPUMilli: 2000, Verdict: "unavailable", Release: "not_acquired"}
	defer func() { result.Admission = a }()
	if memoryMiB < 1024 || memoryMiB > 16384 || maintain == nil {
		return result, errors.New("invalid render admission budget")
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return result, err
	}
	a.OwnerID = "hyperframes:" + hex.EncodeToString(nonce[:])
	b, err := factory(ctx)
	if err != nil {
		return result, fmt.Errorf("render capacity unavailable: %w", err)
	}
	if b == nil {
		return result, errors.New("render capacity broker is nil")
	}
	defer func() { resultErr = errors.Join(resultErr, b.Close()) }()
	lease, v, err := b.Admit(ctx, capacity.Work{OwnerID: a.OwnerID, Demand: capacity.Demand{RAMBytes: a.RAMBytes, CPUMilli: a.CPUMilli}})
	a.Verdict, a.Reason = v.Kind, v.Reason
	if err != nil {
		return result, fmt.Errorf("render capacity acquisition: %w", err)
	}
	if lease == nil {
		return result, fmt.Errorf("render capacity %s: %s; retry when capacity is available", v.Kind, v.Reason)
	}
	a.Release = "pending"
	renewal := &renderLease{RenewableLease: lease, admission: a}
	scope := maintain(ctx, renewal)
	var diskLease capacity.DiskJobLease
	ownsDiskLease := false
	// One ordered cleanup: stop renewing, complete the disk job this
	// invocation owns, then release the RAM/CPU claim. Unverified owned
	// cleanup retains both until they expire.
	defer func() {
		scope.StopRenew()
		retain := errors.Is(resultErr, errOwnedCleanup)
		if ownsDiskLease && !retain {
			completeCtx, completeCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer completeCancel()
			if completed, completeErr := diskLease.Complete(completeCtx); completeErr != nil {
				resultErr = errors.Join(resultErr, fmt.Errorf("complete render disk admission: %w", completeErr))
			} else {
				a.DiskJob = &completed
			}
		}
		if retain {
			a.Release = "retained_until_expiry_cleanup_unverified"
			return
		}
		if e := scope.Release(context.WithoutCancel(ctx)); e != nil {
			a.Release = "failed"
			resultErr = errors.Join(resultErr, fmt.Errorf("release render capacity: %w", e))
		} else {
			a.Release = "released"
		}
	}()
	if diskLeaseFile != "" {
		credential, credentialErr := readDiskJobCredential(ctx, diskLeaseFile)
		if credentialErr != nil {
			return result, fmt.Errorf("read parent disk lease: %w", credentialErr)
		}
		diskLease, err = b.AttachDiskJobLease(ctx, credential)
		if err != nil {
			return result, fmt.Errorf("attach parent disk lease: %w", err)
		}
	} else if len(diskPaths) > 0 {
		diskLease, err = b.ReserveDiskJob(ctx, capacity.DiskJobRequest{
			OwnerID: a.OwnerID, JobID: a.OwnerID + ":render", Paths: diskPaths,
		})
		if err != nil {
			return result, fmt.Errorf("render disk admission: %w", err)
		}
		ownsDiskLease = true
	}
	if (diskLeaseFile != "" || len(diskPaths) > 0) && diskLease == nil {
		return result, errors.New("capacity broker returned no disk job lease")
	}
	if diskLease != nil {
		reservation := diskLease.Reservation()
		a.DiskJob = &reservation
		if len(diskPaths) > 0 {
			updated, extendErr := diskLease.Extend(ctx, diskPaths)
			if extendErr != nil {
				return result, fmt.Errorf("extend render disk admission before writes: %w", extendErr)
			}
			a.DiskJob = &updated
		}
		headroom, observeErr := diskLease.Observe(ctx)
		if observeErr != nil {
			return result, fmt.Errorf("observe render disk lease: %w", observeErr)
		}
		a.DiskHeadroom = &headroom
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	renewal.attachDisk(diskLease)
	result, resultErr = work(scope.Context())
	scope.StopRenew()
	resultErr = errors.Join(resultErr, ctx.Err(), scope.Lost())
	return result, resultErr
}
