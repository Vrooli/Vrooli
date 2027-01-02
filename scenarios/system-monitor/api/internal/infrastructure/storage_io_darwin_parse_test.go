package infrastructure

import "testing"

func TestParseDarwinBlockStorageCountersExcludesDiskImages(t *testing.T) {
	raw := []byte(`[
	  {"IOObjectClass":"IOBlockStorageDriver","IORegistryEntryChildren":[{"IOObjectClass":"IOMedia","IORegistryEntryName":"APPLE SSD AP0256M Media"}],"Statistics":{"Bytes (Read)":1024000,"Bytes (Write)":2048000}},
	  {"IOObjectClass":"IOBlockStorageDriver","IORegistryEntryChildren":[{"IOObjectClass":"IOMedia","IORegistryEntryName":"Apple Disk Image Media"}],"Statistics":{"Bytes (Read)":999999,"Bytes (Write)":999999}}
	]`)
	got, err := parseDarwinBlockStorageCounters(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("counters = %+v", got)
	}
	for _, counter := range got {
		if counter.readSectors != 2000 || counter.writeSectors != 4000 {
			t.Fatalf("counter = %+v", counter)
		}
	}
}

func TestParseDarwinBlockStorageCountersRejectsMissingMedia(t *testing.T) {
	raw := []byte(`[{"IOObjectClass":"IOBlockStorageDriver","Statistics":{"Bytes (Read)":1,"Bytes (Write)":2}}]`)
	if _, err := parseDarwinBlockStorageCounters(raw); err == nil {
		t.Fatal("expected driver without physical media to be unsupported")
	}
}
