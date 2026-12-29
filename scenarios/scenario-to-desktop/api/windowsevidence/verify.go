package windowsevidence

import shared "github.com/vrooli/api-core/windowsevidence"

// Inspector matches screenrecording.InspectVideo via shared MediaInspection.
type Inspector = shared.Inspector

// Verifier is the shared pack verifier used by local qualification and import.
type Verifier = shared.Verifier

// VerifiedRecording is one checked recording with its measured media.
type VerifiedRecording = shared.VerifiedRecording

// Verification is the complete checked pack plus measured media.
type Verification = shared.Verification

// DefaultVerifier uses the shared ffprobe and sampled-frame integrity owner.
func DefaultVerifier() Verifier { return shared.DefaultVerifier() }
