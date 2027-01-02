package hostinventory

import "testing"

func TestParseDarwinIOAcceleratorTelemetry(t *testing.T) {
	ioreg := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><array><dict>
  <key>CFBundleIdentifier</key><string>com.apple.driver.AppleIntelKBLGraphics</string>
  <key>IOClass</key><string>IntelAccelerator</string>
  <key>VRAM,totalMB</key><integer>1536</integer>
  <key>PerformanceStatistics</key><dict>
    <key>Device Utilization %</key><integer>42</integer>
    <key>inUseVidMemoryBytes</key><integer>1024</integer>
    <key>inUseSysMemoryBytes</key><integer>2048</integer>
  </dict>
</dict></array></plist>`)
	profiler := "Chipset Model: Intel UHD Graphics 630\nMetal Support: Metal 3\n"
	gpus, err := ParseDarwinIOAcceleratorTelemetry(ioreg, profiler)
	if err != nil {
		t.Fatal(err)
	}
	if len(gpus) != 1 {
		t.Fatalf("gpus = %+v", gpus)
	}
	gpu := gpus[0]
	if gpu.Source != SourceDarwinIOAccelerator || gpu.Name != "Intel UHD Graphics 630" || gpu.UtilizationStatus != "measured" || gpu.UtilizationPercent != 42 || gpu.VRAMTotalStatus != "measured" || gpu.VRAMBytes != 1536*1024*1024 || gpu.VRAMUsedStatus != "measured" || gpu.VRAMUsedBytes != 3072 || gpu.MemoryUtilizationStatus != "measured" {
		t.Fatalf("gpu = %+v", gpu)
	}
}

func TestParseDarwinIOAcceleratorTelemetryKeepsMissingMemoryUnsupported(t *testing.T) {
	ioreg := []byte(`<plist version="1.0"><array><dict>
  <key>IOClass</key><string>IntelAccelerator</string>
  <key>PerformanceStatistics</key><dict>
    <key>Device Utilization %</key><integer>0</integer>
  </dict>
</dict></array></plist>`)
	gpus, err := ParseDarwinIOAcceleratorTelemetry(ioreg, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(gpus) != 1 || gpus[0].UtilizationStatus != "measured" || gpus[0].UtilizationPercent != 0 || gpus[0].VRAMTotalStatus != "unsupported" || gpus[0].VRAMUsedStatus != "unsupported" {
		t.Fatalf("gpu = %+v", gpus)
	}
}
