package workflow

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/google/uuid"
	corestorage "github.com/vrooli/api-core/storage"
)

const processTreeFile = "performance.process-tree.json"

// This is the public projection of the driver's process-tree v2 record.
// Command lines, paths, PIDs, boot identities, account information and raw
// diagnostic strings never cross the export or object-storage boundary.
type processTreeReceipt struct {
	Contract           string   `json:"contract"`
	CaptureID          string   `json:"capture_id"`
	SessionID          string   `json:"session_id"`
	LeaseSHA256        string   `json:"lease_id_sha256"`
	Platform           string   `json:"platform"`
	Status             string   `json:"status"`
	ClockTicks         *float64 `json:"cpu_clock_ticks_per_second"`
	ClockSource        string   `json:"cpu_clock_source"`
	LifetimeAccounting string   `json:"process_lifetime_accounting"`
	LifetimeCoverage   bool     `json:"process_lifetime_coverage_complete"`
	SampleIntervalMS   int      `json:"process_lifetime_sample_interval_ms"`
	SampleCount        uint     `json:"sample_count"`
	ProcessCount       *uint    `json:"process_count"`
	IntervalMS         *float64 `json:"interval_ms"`
	WindowStartMS      *float64 `json:"window_start_monotonic_ms"`
	WindowEndMS        *float64 `json:"window_end_monotonic_ms"`
	CPUTimeMS          *float64 `json:"cpu_time_ms"`
	CPUPercent         *float64 `json:"cpu_percent_avg"`
	PeakRSS            *uint64  `json:"peak_rss_bytes"`
}

func exportProcessTree(executionID uuid.UUID, source, destination string) error {
	const limit = 16 << 10
	file, err := os.Open(source)
	if err != nil {
		return err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return err
	}
	var receipt processTreeReceipt
	if len(raw) > limit || json.Unmarshal(raw, &receipt) != nil {
		return errors.New("invalid process-tree receipt")
	}
	session, sessionErr := uuid.Parse(receipt.SessionID)
	lease, leaseErr := hex.DecodeString(receipt.LeaseSHA256)
	if receipt.CaptureID != executionID.String() || sessionErr != nil || session == uuid.Nil || session.String() != receipt.SessionID || leaseErr != nil || len(lease) != 32 {
		return errors.New("invalid process-tree capture, session or lease binding")
	}
	// V2 samples snapshots without complete lifetime or clock coverage. A
	// numeric resource claim would become fabricated billing evidence.
	if receipt.Contract != "bas.browser-process-tree.v2" || receipt.Status != "unknown" || receipt.ClockSource != "unavailable-from-current-owner" || receipt.ClockTicks != nil ||
		receipt.LifetimeAccounting != "sampled-snapshot-only" || receipt.LifetimeCoverage || receipt.SampleIntervalMS != 100 ||
		receipt.CPUTimeMS != nil || receipt.CPUPercent != nil || receipt.PeakRSS != nil {
		return errors.New("unsupported process-tree measurement provenance")
	}
	switch receipt.Platform {
	case "linux", "darwin", "win32", "android", "freebsd", "openbsd", "aix", "sunos", "netbsd":
	default:
		receipt.Platform = "other"
	}
	body, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	return corestorage.WriteFileAtomic(destination, body, 0600)
}
