//go:build !audio_lab

package bootstrap

import (
	"context"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/logx"
	trustfloor "audio-tools/internal/qualification"
	"audio-tools/internal/stt/diarization"
	sttpipeline "audio-tools/internal/stt/pipeline"
	inttts "audio-tools/internal/tts"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
)

// The product build reads the product qualification table without starting
// experiment, corpus, or report-retention services.
func buildExperimentSubsystem(_ context.Context, _ Env, db *database.RoutedDB, _ logx.Logger, _ *sttpipeline.WhisperTranscriber, _ *sttpipeline.SpeakerClient, _ *inttts.Service, _ *audioformat.Engine, _ diarization.Client) experimentSubsystem {
	return experimentSubsystem{
		experimentCounter:     emptyExperimentCounter{},
		qualificationEvidence: trustfloor.NewSQLiteEvidenceRepository(db, schedule.System()),
		corpusCounter:         corpusCounterProjection{},
	}
}
