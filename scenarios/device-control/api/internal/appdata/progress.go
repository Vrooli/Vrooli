package appdata

import "context"

// WriteProgress reports bounded progress for one governed SQLite write. Stage
// names the current phase ("starting", "backup", "write", "verify"); BytesDone
// and BytesTotal are cumulative
// within that stage and ChunksDone counts completed bounded read/write chunks.
// It is diagnostic only: a write's outcome and verification remain in the
// returned WriteOutcome.
type WriteProgress struct {
	Stage      string `json:"stage"`
	BytesDone  uint64 `json:"bytes_done,omitempty"`
	BytesTotal uint64 `json:"bytes_total,omitempty"`
	ChunksDone int    `json:"chunks_done,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

type writeProgressKey struct{}
type writeProgressStateKey struct{}

// WithWriteProgress attaches a bounded progress callback to ctx. It is optional
// and cross-cutting: callers that wait for the final WriteOutcome pass the
// context unchanged, while a streaming caller can observe chunk progress.
func WithWriteProgress(ctx context.Context, report func(WriteProgress)) context.Context {
	if report == nil {
		return ctx
	}
	return context.WithValue(ctx, writeProgressKey{}, report)
}

// ReportWriteProgress emits one progress observation to the callback on ctx,
// if any. It is safe to call from any adapter stage; with no callback it is a
// no-op.
func ReportWriteProgress(ctx context.Context, progress WriteProgress) {
	if ctx == nil {
		return
	}
	if report, ok := ctx.Value(writeProgressKey{}).(func(WriteProgress)); ok && report != nil {
		report(progress)
	}
}

// writeProgressState accumulates one stage's progress so an adapter can report
// chunk progress without loading files into memory.
type writeProgressState struct {
	stage  string
	total  uint64
	done   uint64
	chunks int
}

func withWriteProgressStage(ctx context.Context, stage string, total uint64) context.Context {
	return context.WithValue(ctx, writeProgressStateKey{}, &writeProgressState{stage: stage, total: total})
}

func reportChunkProgress(ctx context.Context, copied uint64) {
	if ctx == nil || copied == 0 {
		return
	}
	state, ok := ctx.Value(writeProgressStateKey{}).(*writeProgressState)
	if !ok || state == nil {
		return
	}
	state.done += copied
	state.chunks++
	ReportWriteProgress(ctx, WriteProgress{
		Stage: state.stage, BytesDone: state.done, BytesTotal: state.total, ChunksDone: state.chunks,
	})
}

func reportStageProgress(ctx context.Context, progress WriteProgress) {
	ReportWriteProgress(ctx, progress)
}
