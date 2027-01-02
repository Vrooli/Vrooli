package control

import (
	"context"
	"errors"
	"sync"
	"time"
)

const (
	androidEmulatorBootTimeout         = 140 * time.Second
	androidEmulatorBootReceiptLifetime = 10 * time.Minute
	maxAndroidEmulatorBootReceipts     = 64
)

type AndroidEmulatorBootReceipt struct {
	State  string        `json:"state"`
	Target *DeviceTarget `json:"target,omitempty"`
	Code   string        `json:"code,omitempty"`
}

type androidEmulatorBootKey struct {
	owner, profile string
}

type androidEmulatorBootOperation struct {
	receipt AndroidEmulatorBootReceipt
	expires time.Time
}

type androidEmulatorBootOperations struct {
	mu   sync.Mutex
	jobs map[androidEmulatorBootKey]androidEmulatorBootOperation
}

func (jobs *androidEmulatorBootOperations) active() int {
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	count := 0
	for _, job := range jobs.jobs {
		if job.receipt.State == "starting" {
			count++
		}
	}
	return count
}

func (s *Service) AndroidEmulatorBootStatus(owner, profile string) (AndroidEmulatorBootReceipt, bool) {
	key := androidEmulatorBootKey{owner, profile}
	jobs := &s.androidEmulatorBoots
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	job, found := jobs.jobs[key]
	if !found || (!job.expires.IsZero() && !time.Now().Before(job.expires)) {
		return AndroidEmulatorBootReceipt{}, false
	}
	return job.receipt, true
}

// BeginAndroidEmulatorBoot admits a bounded operation which survives the
// requesting browser. The lifecycle inventory holds ordinary replacement
// until the boot and any provider cleanup finish.
func (s *Service) BeginAndroidEmulatorBoot(ctx context.Context, owner, profile string, start func(context.Context, string) (AndroidEmulatorBoot, error)) (AndroidEmulatorBootReceipt, error) {
	if !androidProfileID.MatchString(profile) {
		return AndroidEmulatorBootReceipt{}, ErrAndroidEmulatorUnknown
	}
	if err := ctx.Err(); err != nil {
		return AndroidEmulatorBootReceipt{}, err
	}
	key := androidEmulatorBootKey{owner, profile}
	jobs := &s.androidEmulatorBoots
	jobs.mu.Lock()
	defer jobs.mu.Unlock()
	if current := jobs.jobs[key]; current.receipt.State == "starting" {
		return current.receipt, nil
	}
	if jobs.jobs == nil {
		jobs.jobs = make(map[androidEmulatorBootKey]androidEmulatorBootOperation)
	}
	now := time.Now()
	for key, job := range jobs.jobs {
		if !job.expires.IsZero() && !now.Before(job.expires) {
			delete(jobs.jobs, key)
		}
	}
	if _, replacing := jobs.jobs[key]; !replacing && len(jobs.jobs) >= maxAndroidEmulatorBootReceipts {
		return AndroidEmulatorBootReceipt{}, ErrAndroidEmulatorBusy
	}
	receipt := AndroidEmulatorBootReceipt{State: "starting"}
	jobs.jobs[key] = androidEmulatorBootOperation{receipt: receipt}
	go func() {
		bootCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), androidEmulatorBootTimeout)
		defer cancel()
		target, err := s.StartAndroidEmulator(bootCtx, owner, profile, start)
		result := AndroidEmulatorBootReceipt{State: "ready", Target: &target}
		if err != nil {
			code := "emulator_unavailable"
			switch {
			case errors.Is(err, ErrAndroidEmulatorUnknown):
				code = "unknown_emulator"
			case errors.Is(err, ErrAndroidEmulatorBusy):
				code = "emulator_busy"
			}
			result = AndroidEmulatorBootReceipt{State: "failed", Code: code}
		}
		jobs.mu.Lock()
		jobs.jobs[key] = androidEmulatorBootOperation{receipt: result, expires: time.Now().Add(androidEmulatorBootReceiptLifetime)}
		jobs.mu.Unlock()
	}()
	return receipt, nil
}
