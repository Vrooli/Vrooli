package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"path/filepath"
	"runtime"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/device-control/verification/assets"
)

// The independent release signer reviews these measurements and the files
// named by Evidence. Do not fetch advisory feeds on an isolated worker.
type securityReview struct {
	CheckedAt  time.Time `json:"checked_at"`
	Database   time.Time `json:"vulndb_at"`
	Evidence   string    `json:"evidence_sha256"`
	Worker     string    `json:"worker_sha256"`
	Client     string    `json:"client_sha256"`
	Runtime    string    `json:"runtime_sha256"`
	Chrome     string    `json:"chrome"`
	Testing    string    `json:"chrome_for_testing"`
	Node       string    `json:"node"`
	Go         string    `json:"go"`
	Playwright string    `json:"playwright"`
	Axe        string    `json:"axe"`
}

func (s securityReview) validate(now, until time.Time, worker string) error {
	if s.CheckedAt.After(now) || until.Before(now) || s.CheckedAt.Add(24*time.Hour).Before(until) ||
		s.Database.After(s.CheckedAt) || s.Database.Add(72*time.Hour).Before(until) {
		return errors.New("fresh security and vulnerability evidence required for the entire lease")
	}
	if !contract.ValidOwner(s.Evidence) || !contract.ValidOwner(s.Client) || s.Worker != worker ||
		s.Runtime != assets.Pin || s.Chrome != assets.BrowserVersion || s.Testing != s.Chrome ||
		s.Node != assets.NodeVersion || s.Go != assets.Toolchain() || s.Playwright != assets.DriverVersion || s.Axe != assets.AxeVersion {
		return errors.New("worker, client, browser, advisory or interpreter approval does not match this release")
	}
	return nil
}

func workerDigest(root string) (string, error) {
	if runtime.Version() != assets.Toolchain() {
		return "", errors.New("worker requires the reviewed Go patch release")
	}
	return fileDigest(filepath.Join(root, executable))
}

func fileDigest(path string) (string, error) {
	f, err := file(path, 256<<20)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err = io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func checkSecurity(root, path string) error {
	raw, err := read(path)
	if err != nil {
		return err
	}
	var security securityReview
	if err := decode(raw, &security); err != nil {
		return err
	}
	digest, err := workerDigest(root)
	if err != nil {
		return err
	}
	now := time.Now()
	return security.validate(now, now.Add(contract.MaxWorkerLease), digest)
}
