package aisearch

type qdrantDiskMetric struct {
	bytes int64
	known bool
}

func summarizeQdrantDiskMetrics(metrics []qdrantDiskMetric) (int64, bool) {
	var total int64
	const maxInt64 = int64(1<<63 - 1)
	for _, metric := range metrics {
		if !metric.known || metric.bytes < 0 || total > maxInt64-metric.bytes {
			return 0, false
		}
		total += metric.bytes
	}
	return total, true
}
