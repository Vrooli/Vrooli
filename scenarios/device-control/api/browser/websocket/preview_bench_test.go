package websocket

import (
	"fmt"
	"testing"

	"github.com/sirupsen/logrus"
)

// Model one 128 KiB JPEG, up to the socket writer boundary. The benchmark
// includes queue admission and active write accounting with no I/O.
func BenchmarkExecutionPreview(b *testing.B) {
	for _, viewers := range []int{0, 1, 5} {
		b.Run(fmt.Sprintf("viewers=%d", viewers), func(b *testing.B) {
			h := NewHub(logrus.New())
			id := "work"
			for range viewers {
				c := &Client{outbound: newOutboundQueue(2), ExecutionFrameStreamID: &id, Hub: h}
				h.clients[c] = true
			}
			jpeg := make([]byte, 128<<10)
			b.ReportAllocs()
			for b.Loop() {
				h.BroadcastExecutionFrame(ExecutionFrame{ExecutionID: id, Data: jpeg, MediaType: "image/jpeg", Width: 1440, Height: 900})
				for c := range h.clients {
					select {
					case <-c.outbound.ready:
						c.outbound.release(c.outbound.pop().(queuedExecutionFrame))
					default:
						b.Fatal("missing preview")
					}
				}
			}
		})
	}
}
