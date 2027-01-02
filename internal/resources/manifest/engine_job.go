package manifest

import (
	"fmt"
	"slices"
	"strings"
)

// EngineJob is the one thing a managed service is for. The list is short on
// purpose: it is how a person finds an engine without knowing its name.
type EngineJob string

const (
	EngineJobStore  EngineJob = "store"
	EngineJobThink  EngineJob = "think"
	EngineJobSpeech EngineJob = "speech"
	EngineJobMake   EngineJob = "make"
	EngineJobRead   EngineJob = "read"
	EngineJobLink   EngineJob = "link"
	EngineJobWhole  EngineJob = "whole"
)

// EngineJobs lists every job, in the order people are shown them.
func EngineJobs() []EngineJob {
	return []EngineJob{EngineJobStore, EngineJobThink, EngineJobSpeech, EngineJobMake, EngineJobRead, EngineJobLink, EngineJobWhole}
}

// validateEngineWords checks what was written. Whether the words are there at
// all is EngineWordIssues' question, asked by resource validation.
func validateEngineWords(manifest ResourceManifest) error {
	if manifest.Job != "" && !slices.Contains(EngineJobs(), manifest.Job) {
		return fmt.Errorf("resource %s: job %q is not one of %v", manifest.Name, manifest.Job, EngineJobs())
	}
	if manifest.SleepsWhenUnused && (manifest.Driver != DriverManagedService || len(manifest.Ports) == 0) {
		return fmt.Errorf("resource %s: sleeps_when_unused needs a managed service with declared ports", manifest.Name)
	}
	return nil
}

// EngineWordIssues names what a managed service has not said about itself.
func EngineWordIssues(manifest ResourceManifest) []string {
	if manifest.Driver != DriverManagedService {
		return nil
	}
	var issues []string
	if manifest.Job == "" {
		issues = append(issues, fmt.Sprintf("missing_job: a managed service declares one job of %v", EngineJobs()))
	}
	if strings.TrimSpace(manifest.PlainName) == "" {
		issues = append(issues, "missing_plain_name: a managed service declares the everyday words for what it does")
	}
	return issues
}
