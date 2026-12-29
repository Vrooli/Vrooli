package deployments

import (
	"fmt"
	"strings"
	"time"

	"deployment-manager/releases"
)

// deployCheckLPBSReadiness calls LPBS's deploy-readiness endpoint to confirm
// the app registry, storage, and remote profile are configured.
func (o *Orchestrator) deployCheckLPBSReadiness(ds *deployState) {
	if cloudScenario := cloudManifestScenario(ds.req.CloudManifest); cloudScenario != "" && cloudScenario != "landing-page-business-suite" {
		step := o.startStep("Check LPBS upload readiness")
		step.Status = "skipped"
		step.Message = "LPBS upload readiness does not apply to cloud scenario " + cloudScenario
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}
	if o.lpbsClient == nil || o.lpbsConfigRepo == nil {
		if ds.req.ReleaseID != "" {
			step := o.startStep("Check LPBS upload readiness")
			o.failStep(&step, "LPBS readiness client is not configured for commercial publication")
			ds.response.Steps = append(ds.response.Steps, step)
			o.markReleaseFailed(ds, releases.StatusFailed)
		}
		return
	}
	step := o.startStep("Check LPBS upload readiness")
	cfg, err := o.lpbsConfigRepo.Get(ds.ctx, ds.req.ProfileID)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("load lpbs config: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		o.markReleaseFailed(ds, releases.StatusFailed)
		return
	}
	if cfg == nil || cfg.LPBSAppKey == "" {
		if ds.req.ReleaseID != "" {
			o.failStep(&step, "LPBS release configuration is missing app_key")
			ds.response.Steps = append(ds.response.Steps, step)
			o.markReleaseFailed(ds, releases.StatusFailed)
			return
		}
		step.Status = "skipped"
		step.Message = "no lpbs release config for profile; skipping readiness gate"
		ds.response.Steps = append(ds.response.Steps, step)
		return
	}
	result, err := o.lpbsClient.CheckDeployReadiness(ds.ctx, &LPBSReadinessRequest{
		AppKey:        cfg.LPBSAppKey,
		RemoteProfile: cfg.LPBSRemoteProfile,
		Channel:       effectiveChannel(ds.req.Channel, cfg.DefaultChannel),
	})
	if err != nil {
		o.failStep(&step, fmt.Sprintf("readiness call failed: %v", err))
		ds.response.Steps = append(ds.response.Steps, step)
		o.markReleaseFailed(ds, releases.StatusFailed)
		return
	}
	if result == nil {
		o.failStep(&step, "readiness call returned no response")
		ds.response.Steps = append(ds.response.Steps, step)
		o.markReleaseFailed(ds, releases.StatusFailed)
		return
	}
	if !result.Ready {
		msg := result.Error
		if msg == "" {
			msg = fmt.Sprintf("readiness gates pending: %d gate(s) not ready", len(result.Gates))
		}
		o.failStep(&step, msg)
		ds.response.Steps = append(ds.response.Steps, step)
		o.markReleaseFailed(ds, releases.StatusFailed)
		return
	}
	o.successStep(&step, "LPBS upload prerequisites satisfied")
	ds.response.Steps = append(ds.response.Steps, step)
}

// deployVerifyUpdateEndpoints calls LPBS's verify endpoint per platform
// after publish. On any mismatch the release is marked verify_failed.
func (o *Orchestrator) deployVerifyUpdateEndpoints(ds *deployState) {
	if ds.req.ReleaseID == "" {
		return
	}
	step := o.startStep("Verify update endpoints")
	if o.lpbsClient == nil || o.lpbsConfigRepo == nil {
		o.failStep(&step, "LPBS verification is not configured for commercial publication")
		ds.response.Status = "verify_failed"
		ds.response.Steps = append(ds.response.Steps, step)
		o.persistReleaseStatus(ds, releases.StatusVerifyFailed)
		return
	}
	cfg, err := o.lpbsConfigRepo.Get(ds.ctx, ds.req.ProfileID)
	if err != nil {
		o.failStep(&step, fmt.Sprintf("load LPBS verification config: %v", err))
		ds.response.Status = "verify_failed"
		ds.response.Steps = append(ds.response.Steps, step)
		o.persistReleaseStatus(ds, releases.StatusVerifyFailed)
		return
	}
	if cfg == nil || strings.TrimSpace(cfg.LPBSAppKey) == "" {
		o.failStep(&step, "LPBS verification configuration is missing app_key")
		ds.response.Status = "verify_failed"
		ds.response.Steps = append(ds.response.Steps, step)
		o.persistReleaseStatus(ds, releases.StatusVerifyFailed)
		return
	}
	channel := effectiveChannel(ds.req.Channel, cfg.DefaultChannel)
	version := ds.req.ReleaseVersion

	var evidence []releases.VerificationItem
	allMatch := exactPlatformSet(ds.req.Platforms, ds.response.PublishedVersions)
	if !allMatch {
		o.failStep(&step, fmt.Sprintf("published target set does not match requested target set (%s)", strings.Join(ds.req.Platforms, ",")))
		ds.response.Status = "verify_failed"
		ds.response.Steps = append(ds.response.Steps, step)
		if o.releasesRepo != nil {
			o.persistReleaseStatus(ds, releases.StatusVerifyFailed)
		}
		return
	}
	for _, pv := range ds.response.PublishedVersions {
		platform := pv.Platform
		expected := version
		if expected == "" {
			expected = pv.Version
		}
		item := releases.VerificationItem{
			Platform:        platform,
			Channel:         channel,
			ExpectedVersion: expected,
			CheckedAt:       time.Now().UTC(),
		}
		if pv.SHA512 == "" {
			item.Error = "published artifact has no sha512 identity"
			allMatch = false
		} else {
			result, verr := o.lpbsClient.Verify(ds.ctx, &LPBSVerifyRequest{
				AppKey:                       cfg.LPBSAppKey,
				Channel:                      channel,
				Platform:                     platform,
				ExpectedVersion:              expected,
				ExpectedSHA512:               pv.SHA512,
				ExpectedWindowsPackageDigest: ds.req.WindowsPackageDigest,
				Deep:                         true,
			})
			if verr != nil {
				item.Error = verr.Error()
				allMatch = false
			} else if result != nil {
				item.ObservedVersion = result.ObservedVersion
				item.SHA512Match = result.SHA512Match
				item.Match = result.Match
				if result.Error != "" {
					item.Error = result.Error
				}
				if !result.Match || !result.SHA512Match || result.ObservedVersion != expected || (ds.req.WindowsPackageDigest != "" && result.WindowsPackageDigest != ds.req.WindowsPackageDigest) {
					allMatch = false
				}
			} else {
				item.Error = "verification returned no result"
				allMatch = false
			}
		}
		evidence = append(evidence, item)
	}

	if o.releasesRepo != nil {
		if serr := o.releasesRepo.SetVerificationEvidence(ds.ctx, ds.req.ReleaseID, evidence); serr != nil {
			o.failStep(&step, fmt.Sprintf("persist verification evidence: %v", serr))
			ds.response.Status = "verify_failed"
			o.persistReleaseStatus(ds, releases.StatusVerifyFailed)
			ds.response.Steps = append(ds.response.Steps, step)
			return
		}
		if allMatch {
			if err := o.releasesRepo.UpdateStatus(ds.ctx, ds.req.ReleaseID, releases.StatusPublished); err != nil {
				o.failStep(&step, fmt.Sprintf("persist published status: %v", err))
				allMatch = false
				ds.response.Status = "ambiguous"
			} else if err := o.releasesRepo.MarkSuperseded(ds.ctx, ds.req.ProfileID, channel, ds.req.ReleaseID); err != nil {
				o.failStep(&step, fmt.Sprintf("persist superseded release state: %v", err))
				allMatch = false
				ds.response.Status = "ambiguous"
				o.persistReleaseStatus(ds, releases.StatusAmbiguous)
			}
		} else {
			if err := o.releasesRepo.UpdateStatus(ds.ctx, ds.req.ReleaseID, releases.StatusVerifyFailed); err != nil {
				o.failStep(&step, fmt.Sprintf("persist verification failure status: %v", err))
				ds.response.Status = "ambiguous"
				o.persistReleaseStatus(ds, releases.StatusAmbiguous)
			}
		}
	}

	if allMatch {
		o.successStep(&step, fmt.Sprintf("verified %d platform(s) against channel %s", len(evidence), channel))
	} else {
		o.failStep(&step, fmt.Sprintf("verification failed for one or more platforms on channel %s", channel))
		if ds.response.Status != "ambiguous" {
			ds.response.Status = "verify_failed"
		}
	}
	if allMatch {
		ds.response.Status = "published"
	}
	ds.response.Steps = append(ds.response.Steps, step)
}

func exactPlatformSet(requested []string, published []PublishedVersion) bool {
	if len(requested) == 0 || len(requested) != len(published) {
		return false
	}
	want := make(map[string]struct{}, len(requested))
	for _, platform := range requested {
		platform = strings.TrimSpace(platform)
		if platform == "" {
			return false
		}
		if _, exists := want[platform]; exists {
			return false
		}
		want[platform] = struct{}{}
	}
	for _, version := range published {
		if _, exists := want[version.Platform]; !exists {
			return false
		}
		delete(want, version.Platform)
	}
	return len(want) == 0
}
