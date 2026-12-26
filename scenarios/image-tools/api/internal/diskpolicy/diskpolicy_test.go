package diskpolicy

import (
	"context"
	"errors"
	"testing"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
)

type fixedFloor struct {
	bytes int64
	err   error
}

func (f fixedFloor) DiskFloor(context.Context) (int64, error) { return f.bytes, f.err }

// The ledger applies the host floor, so no request Image Tools builds names one.
func TestRequestNeverNamesAFloor(t *testing.T) {
	for name, paths := range map[string][]sharedcapacity.DiskJobPath{
		"bulk download":     {{Path: "/x", PeakBytes: 17 << 30}},
		"small acquisition": {{Path: "/models", PeakBytes: 300 << 20}, {Path: "/cache", PeakBytes: 100 << 20}},
		"small write":       {{Path: "/x", PeakBytes: 32 << 20}},
	} {
		if req := Request("owner", "job", paths); req.FloorBytes != 0 || req.OwnerID != "owner" || req.JobID != "job" || len(req.Paths) != len(paths) {
			t.Fatalf("%s: %+v", name, req)
		}
	}
}

func TestSmallWritesUseTheLedgersSmallWriteClass(t *testing.T) {
	small := []sharedcapacity.DiskJobPath{{Path: "/x", PeakBytes: 32 << 20}, {Path: "/y", PeakBytes: 32 << 20}}
	if req := Request("owner", "job", small); req.Class != sharedcapacity.DiskJobClassMetadata {
		t.Fatalf("a 64 MiB total fits the small-write class: %+v", req)
	}
	if req := Request("owner", "job", []sharedcapacity.DiskJobPath{{Path: "/x", PeakBytes: 300 << 20}}); req.Class != "" {
		t.Fatalf("a 300 MiB write is an ordinary job: %+v", req)
	}
	if SmallWrite([]sharedcapacity.DiskJobPath{{PeakBytes: 64<<20 + 1}}) || SmallWrite([]sharedcapacity.DiskJobPath{{PeakBytes: 0}}) || SmallWrite(nil) {
		t.Fatal("anything above the bound, empty or unsized is an ordinary write")
	}
}

func TestDescribeReportsTheBrokerFloorAndHeadroom(t *testing.T) {
	ctx := context.Background()
	st, err := Describe(ctx, t.TempDir(), fixedFloor{bytes: 200 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if st.DiskTotalBytes <= 0 || st.FreeBytes <= 0 || st.FloorBytes != 200<<30 || st.HeadroomBytes != st.FreeBytes-st.FloorBytes || st.FloorPercentOfDisk <= 0 || len(st.FloorReasons) == 0 {
		t.Fatalf("%+v", st)
	}
	if _, err := Describe(ctx, t.TempDir(), fixedFloor{err: errors.New("ledger closed")}); err == nil {
		t.Fatal("an unreadable floor must not be reported as a number")
	}
	if _, err := Describe(ctx, t.TempDir(), nil); err == nil {
		t.Fatal("a missing broker must not be reported as a zero floor")
	}
}
