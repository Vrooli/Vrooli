package repository

import (
	"testing"
	"time"
)

func TestBoundedTimeBucketsRetainsEndpointsAndCapsCount(t *testing.T) {
	base := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	buckets := make([]TimeRange, 1201)
	for i := range buckets {
		start := base.Add(time.Duration(i) * time.Second)
		buckets[i] = TimeRange{StartTime: start, EndTime: start.Add(time.Second)}
	}
	got := BoundedTimeBuckets(buckets, DefaultMetricsLimit)
	if len(got) != DefaultMetricsLimit || !got[0].StartTime.Equal(buckets[0].StartTime) || !got[len(got)-1].EndTime.Equal(buckets[len(buckets)-1].EndTime) {
		t.Fatalf("bounded buckets count=%d first=%+v last=%+v", len(got), got[0], got[len(got)-1])
	}
	if BoundedTimeBuckets(buckets, 0) != nil {
		t.Fatal("zero limit must return no buckets")
	}
}
