package providers

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// IndexStatus keeps timestamp evidence and counts independent. Routing also
// uses the decoded fields for generation and degradation diagnostics.
type IndexStatus struct {
	Fields     map[string]any
	Timestamp  time.Time
	PointCount int64
}

// DecodeIndexStatus reads a provider response once. A declared path is
// authoritative even when missing or malformed. Only legacy descriptors
// without a path may discover a timestamp by a conventional field name.
func DecodeIndexStatus(raw []byte, field string) IndexStatus {
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return IndexStatus{}
	}
	status := IndexStatus{Fields: payload}
	if field = strings.TrimSpace(field); field != "" {
		status.PointCount = pointCount(payload)
		var value any = payload
		for _, part := range strings.Split(field, ".") {
			object, ok := value.(map[string]any)
			if !ok || part == "" {
				return status
			}
			value = object[part]
		}
		status.Timestamp = indexTime(value)
		return status
	}
	status.Timestamp, status.PointCount = legacyIndexEvidence(payload)
	return status
}

func pointCount(payload map[string]any) int64 {
	for _, key := range []string{"point_count", "pointCount", "indexed_count", "indexedCount", "document_count", "documentCount"} {
		switch v := payload[key].(type) {
		case float64:
			if n := int64(v); n >= 0 && float64(n) == v {
				return n
			}
		case string:
			if n, err := strconv.ParseInt(v, 10, 64); err == nil && n >= 0 {
				return n
			}
		}
	}
	return 0
}

func legacyIndexEvidence(payload map[string]any) (time.Time, int64) {
	count := pointCount(payload)
	for _, key := range []string{"last_indexed_at", "lastIndexedAt", "last_index_at", "lastIndexAt", "index_updated_at", "indexUpdatedAt", "indexed_at", "indexedAt", "last_reindex_at", "lastReindexAt"} {
		if at := indexTime(payload[key]); !at.IsZero() {
			return at, count
		}
	}
	for _, key := range []string{"status", "index", "data"} {
		if nested, ok := payload[key].(map[string]any); ok {
			if at, n := legacyIndexEvidence(nested); !at.IsZero() {
				if count == 0 {
					count = n
				}
				return at, count
			}
		}
	}
	return time.Time{}, count
}

func indexTime(value any) time.Time {
	var unix int64
	switch v := value.(type) {
	case string:
		for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05Z07:00"} {
			if at, err := time.Parse(layout, v); err == nil {
				return at
			}
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return time.Time{}
		}
		unix = n
	case float64:
		unix = int64(v)
		if float64(unix) != v {
			return time.Time{}
		}
	}
	// Preserve the provider epoch convention and reject values beyond
	// the protobuf Timestamp range (end of year 9999).
	const maxSeconds = 253402300799
	switch {
	case unix >= 1e12 && unix <= maxSeconds*1000+999:
		return time.UnixMilli(unix).UTC()
	case unix > 1e9 && unix <= maxSeconds:
		return time.Unix(unix, 0).UTC()
	}
	return time.Time{}
}
