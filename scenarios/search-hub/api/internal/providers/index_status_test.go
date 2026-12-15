package providers

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDecodeIndexStatus(t *testing.T) {
	instant := time.Unix(1787139260, 0).UTC()
	for _, tc := range []struct {
		name, body, field string
		at                time.Time
		count             int64
	}{
		{"nested path with protobuf count", `{"status":{"indexed":"1787139260000"},"pointCount":"42"}`, "status.indexed", instant, 42},
		{"seconds", `{"indexed":1787139260,"point_count":42}`, "indexed", instant, 42},
		{"legacy nested", `{"index":{"lastIndexedAt":1787139260000,"documentCount":42}}`, "", instant, 42},
		{"missing declared field", `{"last_indexed_at":1787139260,"documentCount":42}`, "index.at", time.Time{}, 42},
		{"malformed declared field", `{"lastIndexedAt":1787139260,"at":"bad","point_count":42}`, "at", time.Time{}, 42},
		{"unrepresentable timestamp", `{"at":"9223372036854775807"}`, "at", time.Time{}, 0},
		{"invalid response", `{"at":1787139260`, "at", time.Time{}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := DecodeIndexStatus([]byte(tc.body), tc.field)
			require.Equal(t, tc.at, evidence.Timestamp)
			require.Equal(t, tc.count, evidence.PointCount)
		})
	}
}
