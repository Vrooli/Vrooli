package contracts

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

// TimeToTimestamp safely converts a time.Time to proto timestamp.
// Returns nil for zero time.
func TimeToTimestamp(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// TimePtrToTimestamp safely converts a *time.Time to proto timestamp.
// Returns nil for nil input.
func TimePtrToTimestamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

// NowTimestamp returns the current time as a proto timestamp.
// This is a convenience wrapper for timestamppb.Now().
func NowTimestamp() *timestamppb.Timestamp {
	return timestamppb.Now()
}
