//go:build audio_lab

package server

import (
	corpusH "audio-tools/handlers/corpus"
	evalH "audio-tools/handlers/eval"
	experimentH "audio-tools/handlers/experiment"
	soakH "audio-tools/handlers/soak"
	validationH "audio-tools/handlers/validation"
	voiceCloneH "audio-tools/handlers/voiceclone"
	intcorpus "audio-tools/internal/corpus"
	inteval "audio-tools/internal/eval"
	intexp "audio-tools/internal/experiment"
	"audio-tools/internal/experiment/report"
	"audio-tools/internal/modulekit"
	"audio-tools/internal/voiceclone"
	"github.com/vrooli/api-core/schedule"
	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/eval"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

type LabRuntimeDeps struct {
	Corpus            *intcorpus.Service
	ExperimentManager *intexp.Manager
	Experiments       *intexp.Service
	VoiceClone        *voiceclone.Service
	ValidateCells     func([]*experimentv1.EvaluationCell) error
}

func ComposeWithLab(d CompositionDeps, lab LabRuntimeDeps) *Server {
	return compose(d, labModules(d, lab))
}

func ComposeForBuild(d CompositionDeps) *Server { return ComposeWithLab(d, LabRuntimeDeps{}) }

func ReportToProto(report inteval.EvalReport) *evalv1.EvalReport { return evalH.ReportToProto(report) }

func MetricsOnlyReportToProto(report inteval.EvalReport) *evalv1.EvalReport {
	return evalH.MetricsOnlyReportToProto(report)
}

func labModules(d CompositionDeps, lab LabRuntimeDeps) []modulekit.Module {
	modules := []modulekit.Module{
		corpusH.Module(corpusH.Deps{Logger: d.Logger, Clock: schedule.System(), Service: lab.Corpus}),
		experimentH.Module(experimentH.Deps{Logger: d.Logger, Manager: lab.ExperimentManager, Service: lab.Experiments, EstimateClipSeconds: report.EstimateClipSeconds(lab.Corpus), ValidateCells: lab.ValidateCells}),
		validationH.Module(validationH.Deps{ScenarioDir: "", StreamLedgers: d.StreamLedgers}),
		soakH.Module(soakH.Deps{Ledgers: d.StreamLedgers, Experiments: lab.Experiments, TestIsolationActive: d.Env.TestIsolationActive}),
	}
	if lab.VoiceClone != nil {
		modules = append(modules, voiceCloneH.Module(lab.VoiceClone))
	}
	return modules
}
