package binaryfetch

import (
	"errors"
	"math"
)

// ManagedDataFileOverhead allows space for the managed file and its metadata.
const ManagedDataFileOverhead = 64 << 10

// PlanRawManagedDataFile returns the incremental byte reservation for one
// pinned uncompressed file staged by atomic rename. Full resource installs
// must also account for the runtime and any additional data artifacts.
func PlanRawManagedDataFile(downloadBytes int64) (int64, error) {
	if downloadBytes <= 0 || downloadBytes > math.MaxInt64-ManagedDataFileOverhead {
		return 0, errors.New("raw managed data file size is outside the supported byte range")
	}
	return downloadBytes + ManagedDataFileOverhead, nil
}

// PlanArchivedManagedData bounds the installed tree and the separate archive
// staging bytes. File layout can retain an additional extracted copy.
func PlanArchivedManagedData(downloadBytes, expandedBytes, entries int64, fileLayout bool) (installed, staging int64, err error) {
	const entryOverhead = 8 << 10
	if downloadBytes <= 0 || expandedBytes <= 0 || entries <= 0 || entries > math.MaxInt64/entryOverhead {
		return 0, 0, errors.New("archive requires positive download, expanded bytes and entry bounds")
	}
	installed, err = addCapacity(expandedBytes, entries*entryOverhead)
	if err != nil {
		return 0, 0, err
	}
	installed, err = addCapacity(installed, ManagedDataFileOverhead)
	if err != nil {
		return 0, 0, err
	}
	staging = downloadBytes
	if fileLayout {
		staging, err = addCapacity(staging, expandedBytes)
	}
	return installed, staging, err
}
