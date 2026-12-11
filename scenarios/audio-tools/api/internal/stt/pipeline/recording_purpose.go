package pipeline

import "context"

type ordinaryRecordingKey struct{}

// WithOrdinaryRecording marks a non-checkpointed, durable local recording
// attempt. Only the worker should set it. The worker's existing deadline
// governs this request through the local Whisper transport.
func WithOrdinaryRecording(ctx context.Context) context.Context {
	return context.WithValue(ctx, ordinaryRecordingKey{}, true)
}

func isOrdinaryRecording(ctx context.Context) bool {
	marked, _ := ctx.Value(ordinaryRecordingKey{}).(bool)
	_, bounded := ctx.Deadline()
	return marked && bounded
}
