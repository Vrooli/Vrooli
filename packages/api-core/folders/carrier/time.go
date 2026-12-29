package carrier

import (
	"time"

	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	// slowLine is what is planned with, in bytes a second: about 80 megabits,
	// below what a home connection usually takes in. A copy that is done early
	// costs nothing. One that is cut off costs the files.
	slowLine = 10 << 20
	// settling covers scanning, reading back and a connection that drops.
	settling = 5 * time.Minute
)

// Takes is how long to allow for carrying this much, both reads included.
func Takes(bytes int64) time.Duration {
	return settling + time.Duration(max(bytes, 0)/slowLine)*time.Second
}

// LeaveBy is when files must leave a computer that ends at end.
func LeaveBy(end time.Time, bytes int64) time.Time { return end.Add(-Takes(bytes)) }

func folderTime(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
