package windowsguest

import (
	"fmt"
	"strings"
)

// RecorderArgs builds the exact Windows PowerShell invocation for the reviewed
// recorder script. Owned-window mode is passed only as the two agreed switches;
// the script itself validates the strict window identity file and refuses any
// desktop fallback.
func RecorderArgs(request RecorderRequest) ([]string, error) {
	if strings.TrimSpace(request.Recorder) == "" {
		return nil, fmt.Errorf("recorder script path is required")
	}
	if request.OwnedWindowOnly != (request.WindowIdentityPath != "") {
		return nil, fmt.Errorf("owned-window recording requires both -OwnedWindowOnly and -WindowIdentityPath, or neither")
	}
	switch request.HostKind {
	case HostKindOwnerLaptop:
		if !request.OwnedWindowOnly || request.WindowIdentityPath == "" {
			return nil, fmt.Errorf("owner_laptop recording requires -OwnedWindowOnly and -WindowIdentityPath from the case-derived reviewed identities")
		}
	case HostKindDisposableLab:
	case "":
	default:
		return nil, fmt.Errorf("unsupported recorder host_kind %q", request.HostKind)
	}
	args := []string{"-NoProfile", "-File", request.Recorder,
		"-Kind", request.Kind, "-Scenario", request.Scenario, "-SyntheticProfile", request.Profile,
		"-ReleaseId", request.ReleaseID, "-ReleaseVersion", request.ReleaseVersion,
		"-OutputDirectory", request.OutputDir, "-RunId", request.RunID, "-OptIn"}
	if request.ReleasePath != "" {
		args = append(args, "-ReleaseArtifact", request.ReleasePath)
	}
	if request.PriorVersion != "" {
		args = append(args, "-PriorVersion", request.PriorVersion)
	}
	if request.GuestSubject != "" {
		args = append(args, "-GuestSubject", request.GuestSubject)
	}
	if request.GuestCaseDigest != "" {
		args = append(args, "-GuestCaseDigest", request.GuestCaseDigest)
	}
	if request.HostKind != "" {
		args = append(args, "-HostKind", request.HostKind)
	}
	// powershell.exe -File cannot bind a repeated array parameter. Windows
	// paths cannot contain a pipe. exec.Command passes the list as one value.
	if len(request.Witnesses) > 0 {
		for _, witness := range request.Witnesses {
			if witness == "" || strings.ContainsAny(witness, "|\x00\r\n") {
				return nil, fmt.Errorf("invalid recorder witness")
			}
		}
		args = append(args, "-WitnessList", strings.Join(request.Witnesses, "|"))
	}
	if request.FFmpeg != "" {
		args = append(args, "-FfmpegPath", request.FFmpeg)
	}
	if request.Ffprobe != "" {
		args = append(args, "-FfprobePath", request.Ffprobe)
	}
	if request.OwnedWindowOnly {
		args = append(args, "-OwnedWindowOnly", "-WindowIdentityPath", request.WindowIdentityPath)
	}
	return args, nil
}
