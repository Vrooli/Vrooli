package androidadb

import (
	"fmt"
	"net"
	"sort"
	"testing"
	"time"
)

const semanticBurstSize = 64

func BenchmarkSemanticStreamBursts(b *testing.B) {
	for _, scenario := range []string{"ordered", "duplicate", "out_of_order", "stale", "reconnect"} {
		b.Run(scenario, func(b *testing.B) {
			payloads := semanticBurstPayloads(scenario)
			bytesPerBurst := 0
			for _, payload := range payloads {
				bytesPerBurst += len(payload)
			}
			b.ReportAllocs()
			b.SetBytes(int64(bytesPerBurst))
			latencies := make([]int64, 0, b.N)
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				started := time.Now()
				if scenario == "reconnect" {
					// Model repeated reconnects inside one 64-event burst. Sequence
					// IDs restart at one for each fresh connection.
					for start := 0; start < semanticBurstSize; start += 8 {
						stream, device := startSyntheticSemanticStream()
						for _, payload := range payloads[0:8] {
							if _, err := device.Write(payload); err != nil {
								b.Fatal(err)
							}
						}
						_ = device.Close()
						<-stream.closed
					}
				} else {
					stream, device := startSyntheticSemanticStream()
					for _, payload := range payloads {
						if _, err := device.Write(payload); err != nil {
							b.Fatal(err)
						}
					}
					_ = device.Close()
					<-stream.closed // reader has drained the burst and EOF
				}
				latencies = append(latencies, time.Since(started).Nanoseconds())
			}
			b.StopTimer()
			sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
			if len(latencies) != 0 {
				p50 := latencies[(len(latencies)-1)/2]
				p95 := latencies[(len(latencies)-1)*95/100]
				b.ReportMetric(float64(p50), "p50-burst-ns")
				b.ReportMetric(float64(p95), "p95-burst-ns")
				b.ReportMetric(float64(p50)/semanticBurstSize, "p50-event-ns")
				b.ReportMetric(float64(p95)/semanticBurstSize, "p95-event-ns")
			}
		})
	}
}

func startSyntheticSemanticStream() (*semanticEventStream, net.Conn) {
	device, host := net.Pipe()
	return newSemanticEventStream(host, "synthetic"), device
}

func semanticBurstPayloads(scenario string) [][]byte {
	payloads := make([][]byte, semanticBurstSize)
	for i := range payloads {
		id := int64(i + 1)
		freshness := int64(0)
		switch scenario {
		case "duplicate":
			id = 1
		case "out_of_order":
			if i == 0 {
				id = int64(semanticBurstSize)
			} else {
				id = int64(semanticBurstSize - i)
			}
		case "stale":
			freshness = maxSemanticChannelAge.Milliseconds() + 100
		}
		payloads[i] = []byte(fmt.Sprintf("{\"kind\":\"semantic_snapshot\",\"change_id\":%d,\"freshness_ms\":%d,\"elements\":[{\"text\":\"Settings\",\"class\":\"android.widget.Button\",\"clickable\":true,\"enabled\":true}]}\n", id, freshness))
	}
	return payloads
}
