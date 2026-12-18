package gateway

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadHostPressureParsesMeminfoAndPSI(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pressure"), 0o700); err != nil {
		t.Fatal(err)
	}
	fixtures := map[string]string{
		"meminfo":         "MemTotal: 8000000 kB\nMemAvailable: 12345 kB\nSwapTotal: 2000000 kB\nSwapFree: 6789 kB\n",
		"pressure/cpu":    "some avg10=2.50 avg60=1.0 avg300=0.5 total=1\n",
		"pressure/memory": "some avg10=0.25 avg60=0.2 avg300=0.1 total=2\nfull avg10=0.05 avg60=0.0 avg300=0.0 total=3\n",
		"pressure/io":     "some avg10=1.25 avg60=1.0 avg300=0.8 total=4\nfull avg10=0.15 avg60=0.0 avg300=0.0 total=5\n",
	}
	for name, contents := range fixtures {
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 11, 25, 12, 34, 56, 789, time.FixedZone("test", -5*60*60))
	got := readHostPressure(root, at)
	if got.ObservedAt != "2026-11-25T17:34:56.000000789Z" {
		t.Fatalf("observed_at = %q", got.ObservedAt)
	}
	if got.MemTotalBytes == nil || *got.MemTotalBytes != 8_192_000_000 || got.MemAvailableBytes == nil || *got.MemAvailableBytes != 12_641_280 || got.SwapTotalBytes == nil || *got.SwapTotalBytes != 2_048_000_000 || got.SwapFreeBytes == nil || *got.SwapFreeBytes != 6_951_936 {
		t.Fatalf("memory availability = %+v", got)
	}
	for name, value := range map[string]*float64{
		"cpu some":    got.CPUSomeAvg10,
		"memory some": got.MemorySomeAvg10,
		"memory full": got.MemoryFullAvg10,
		"io some":     got.IOSomeAvg10,
		"io full":     got.IOFullAvg10,
	} {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) {
			t.Errorf("%s avg10 = %v", name, value)
		}
	}
	if *got.CPUSomeAvg10 != 2.5 || *got.MemoryFullAvg10 != 0.05 || *got.IOFullAvg10 != 0.15 {
		t.Fatalf("PSI avg10 values = %+v", got)
	}
}

func TestReadHostPressurePreservesUnknownSignals(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "pressure"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "meminfo"), []byte("MemAvailable: nope kB\nSwapFree: 12 bytes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pressure/cpu"), []byte("some avg10=NaN avg60=0 total=1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "pressure/memory"), []byte("some avg60=1 total=2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := readHostPressure(root, time.Unix(1, 0))
	if got.ObservedAt == "" || got.MemTotalBytes != nil || got.MemAvailableBytes != nil || got.SwapTotalBytes != nil || got.SwapFreeBytes != nil || got.CPUSomeAvg10 != nil || got.MemorySomeAvg10 != nil || got.IOSomeAvg10 != nil {
		t.Fatalf("malformed/missing metrics must remain unknown: %+v", got)
	}
}

func TestParsePressureAvg10RejectsNegativeAndMalformedValues(t *testing.T) {
	for _, raw := range []string{"some avg10=-1.0 total=1", "some avg10=101 total=1", "some avg10=oops total=1", "some avg60=1.0 total=1"} {
		if value, ok := parsePressureAvg10(raw, "some"); ok || value != nil {
			t.Errorf("parsePressureAvg10(%q) = %v, %t; want unknown", raw, value, ok)
		}
	}
	if value, ok := parsePressureAvg10("some avg10=100 total=1", "some"); !ok || value == nil || *value != 100 {
		t.Fatalf("max PSI value = %v, %t; want known 100", value, ok)
	}
}
