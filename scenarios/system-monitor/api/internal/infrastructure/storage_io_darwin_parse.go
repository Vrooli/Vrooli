package infrastructure

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type darwinDiskDriverEntry struct {
	IOObjectClass           string                  `json:"IOObjectClass"`
	IORegistryEntryName     string                  `json:"IORegistryEntryName"`
	IORegistryEntryChildren []darwinDiskDriverEntry `json:"IORegistryEntryChildren"`
	Statistics              map[string]interface{}  `json:"Statistics,omitempty"`
}

// parseDarwinBlockStorageCounters consumes the JSON form of
// `ioreg -r -c IOBlockStorageDriver -k Statistics -a`. Only drivers backed by
// a physical IOMedia are counted; mounted disk-image backing stores are
// excluded so their I/O is not double-counted with the physical device.
func parseDarwinBlockStorageCounters(data []byte) (diskCounters, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var entries []darwinDiskDriverEntry
	if err := decoder.Decode(&entries); err != nil {
		return nil, fmt.Errorf("decode IOBlockStorageDriver statistics: %w", err)
	}
	result := diskCounters{}
	for _, entry := range entries {
		if len(entry.Statistics) == 0 {
			continue
		}
		if !darwinPhysicalStorageEntry(entry) {
			continue
		}
		readBytes, okRead := darwinStatisticUint(entry.Statistics, "Bytes (Read)")
		writeBytes, okWrite := darwinStatisticUint(entry.Statistics, "Bytes (Write)")
		if !okRead || !okWrite {
			return nil, errors.New("IOBlockStorageDriver statistics omit byte counters")
		}
		name := entry.IORegistryEntryName
		if name == "" {
			name = "IOBlockStorageDriver"
		}
		for _, child := range entry.IORegistryEntryChildren {
			if child.IORegistryEntryName != "" {
				name = child.IORegistryEntryName
				break
			}
		}
		if _, exists := result[name]; exists {
			name = fmt.Sprintf("%s#%d", name, len(result))
		}
		result[name] = diskCounter{readSectors: readBytes / 512, writeSectors: writeBytes / 512}
	}
	if len(result) == 0 {
		return nil, errDiskUnsupported
	}
	return result, nil
}

func darwinPhysicalStorageEntry(entry darwinDiskDriverEntry) bool {
	for _, child := range entry.IORegistryEntryChildren {
		if child.IOObjectClass != "IOMedia" {
			continue
		}
		name := strings.ToLower(child.IORegistryEntryName)
		if strings.Contains(name, "disk image") || strings.Contains(name, "virtual") {
			return false
		}
		return true
	}
	// A driver without a media child is not a mounted physical disk.
	return false
}

func darwinStatisticUint(stats map[string]interface{}, key string) (uint64, bool) {
	value, ok := stats[key]
	if !ok {
		return 0, false
	}
	switch typed := value.(type) {
	case json.Number:
		parsed, err := typed.Int64()
		if err != nil || parsed < 0 {
			return 0, false
		}
		return uint64(parsed), true
	case float64:
		if typed < 0 || typed != float64(uint64(typed)) {
			return 0, false
		}
		return uint64(typed), true
	case string:
		parsed, err := json.Number(strings.TrimSpace(typed)).Int64()
		if err != nil || parsed < 0 {
			return 0, false
		}
		return uint64(parsed), true
	default:
		return 0, false
	}
}
