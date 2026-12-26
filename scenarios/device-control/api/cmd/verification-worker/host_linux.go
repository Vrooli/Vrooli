package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	health "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/health"
	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"google.golang.org/protobuf/encoding/protojson"
)

// The enrolled checkout deployment and the private worker run on the same
// machine. Never infer readiness from an address or from an HTTP 200.
type deploymentIdentity struct {
	Target        string `json:"target_sha256"`
	Deployment    string `json:"deployment_sha256"`
	Release       string `json:"release_sha256"`
	Configuration string `json:"configuration_sha256"`
}

type hostApproval struct {
	Host    hostEvidence `json:"host"`
	Notices noticeReview `json:"notices"`
}

type hostEvidence struct {
	Deployment deploymentIdentity `json:"checkout"`
	Image      string             `json:"image"`
	Kernel     string             `json:"kernel"`
	Boot       string             `json:"boot_sha256"`
	Packages   string             `json:"dpkg_sha256"`
	Trust      string             `json:"ca_sha256"`
	Bubblewrap string             `json:"bubblewrap_sha256"`
	Prlimit    string             `json:"prlimit_sha256"`
}

func (h hostEvidence) matches(r workloads.CapacityReview) bool {
	d := h.Deployment
	for _, digest := range []string{d.Target, d.Deployment, d.Release, d.Configuration, h.Boot, h.Packages, h.Trust, h.Bubblewrap, h.Prlimit} {
		if !contract.ValidOwner(digest) {
			return false
		}
	}
	return r.TargetSHA256 == d.Target && h.Image == workloads.Verification().Image && h.Kernel != ""
}

var errHealth = errors.New("current healthy observation of the reviewed Bridge deployment required")

func observe(path string, now time.Time) (deploymentIdentity, time.Time, error) {
	var empty deploymentIdentity
	var zero time.Time
	raw, err := read(path)
	var response health.GetHealthObservationResponse
	if err != nil || !filepath.IsAbs(path) || (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(raw, &response) != nil ||
		response.SchemaVersion != "1" {
		return empty, zero, errHealth
	}
	o := response.Observation
	if o == nil || o.ProducerRef != "scenario-to-cloud:health:v1" || o.Status != health.HealthStatus_HEALTH_STATUS_HEALTHY ||
		o.Freshness != health.Freshness_FRESHNESS_CURRENT || !o.ObservedAt.IsValid() || o.Partial || len(o.MissingDependencies) > 0 ||
		!strings.HasPrefix(o.TargetId, "machine:") || len(o.TargetId) == len("machine:") || o.DeploymentId == "" {
		return empty, zero, errHealth
	}
	observed := o.ObservedAt.AsTime()
	// Match Deployment Manager's default freshness window. Never renew a
	// sample by observing the file's mtime or the supervisor's wall clock.
	expires := observed.Add(workloads.CapacityFreshness)
	release, rok := strings.CutPrefix(o.ObservedReleaseDigest, "sha256:")
	config, cok := strings.CutPrefix(o.ObservedConfigurationDigest, "sha256:")
	if now.Before(observed) || !now.Before(expires) || !rok || !cok || !contract.ValidOwner(release) || !contract.ValidOwner(config) {
		return empty, zero, errHealth
	}
	return deploymentIdentity{Target: contract.Digest([]byte(o.TargetId)), Deployment: contract.Digest([]byte(o.DeploymentId)), Release: release, Configuration: config}, expires, nil
}

// Bind the operator's measurements to the current boot without copying
// machine identifiers, credentials, hostnames or package inventories.
func measure(d deploymentIdentity) (hostEvidence, error) {
	h := hostEvidence{Deployment: d}
	if err := checkLimits(); err != nil {
		return h, err
	}
	osInfo, err := os.ReadFile("/usr/lib/os-release")
	if err != nil {
		return h, err
	}
	values := map[string]string{}
	for line := range strings.SplitSeq(string(osInfo), "\n") {
		if key, value, ok := strings.Cut(line, "="); ok {
			values[key] = strings.Trim(value, "\"")
		}
	}
	h.Image = values["ID"] + "-" + values["VERSION_ID"]
	kernel, err := os.ReadFile("/proc/sys/kernel/osrelease")
	if err != nil || h.Image != workloads.Verification().Image {
		return h, errors.New("required worker image unavailable")
	}
	h.Kernel = strings.TrimSpace(string(kernel))
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil || len(boot) < 32 {
		return h, errors.New("missing boot identity")
	}
	h.Boot = contract.Digest(append([]byte(d.Target+"\x00"), boot...))
	for path, dst := range map[string]*string{
		"/usr/bin/bwrap": &h.Bubblewrap, "/usr/bin/prlimit": &h.Prlimit, "/var/lib/dpkg/status": &h.Packages,
		"/etc/ssl/certs/ca-certificates.crt": &h.Trust,
	} {
		digest, err := fileDigest(path)
		if err != nil {
			return h, err
		}
		*dst = digest
	}
	return h, nil
}

func inspectHost(path, results string) error {
	notices, err := reviewNotices(results)
	if err != nil {
		return err
	}
	d, _, err := observe(path, time.Now())
	if err != nil {
		return err
	}
	h, err := measure(d)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(hostApproval{Host: h, Notices: notices})
}

// Both observations come from the deployment supervisor through separate
// atomic files. The signed release pins the approved identities. Renewals
// attest liveness only and cannot change enrollment or extend the lease.
func supervise(ctx context.Context, cancel context.CancelFunc, healthPath, capacityPath string, l launch) error {
	approved := l.Host.Host
	lease := l.Review
	var lastHealth time.Time
	check := func() (time.Time, error) {
		now := time.Now()
		d, expires, err := observe(healthPath, now)
		if err != nil || d != approved.Deployment || expires.Before(lastHealth) {
			return time.Time{}, errHealth
		}
		raw, err := read(capacityPath)
		var current workloads.CapacityReview
		if err != nil || !filepath.IsAbs(capacityPath) || decode(raw, &current) != nil {
			return time.Time{}, errors.New("missing or unsafe live capacity review")
		}
		until := lease.LiveUntil(current, now)
		if until.IsZero() {
			return time.Time{}, errors.New("stale or changed rental, authority or enrollment")
		}
		lease = current
		lastHealth = expires
		if until.Before(expires) {
			expires = until
		}
		return expires, nil
	}
	expires, err := check()
	if err != nil {
		return err
	}
	actual, err := measure(approved.Deployment)
	if err != nil {
		return err
	}
	if actual != approved {
		return errors.New("worker boot or host dependencies changed")
	}
	if err := watchSupervisor(os.Stdin, cancel); err != nil {
		return err
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(min(time.Until(expires), 5*time.Second)):
			}
			var err error
			expires, err = check()
			if err != nil {
				_, _ = os.Stderr.WriteString("deployment health or rental eligibility lost, stopping verification\n")
				cancel()
				return
			}
		}
	}()
	return nil
}
