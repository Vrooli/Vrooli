package driver

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func livePacket(n int) []byte {
	header := []byte(`{"version":1,"captured_at":"2026-01-01T00:00:00Z","viewport_width":1280,"viewport_height":720}`)
	data := make([]byte, 8+len(header)+n)
	binary.BigEndian.PutUint32(data, uint32(len(data)-4))
	binary.BigEndian.PutUint32(data[4:], uint32(len(header)))
	copy(data[8:], header)
	copy(data[8+len(header):], []byte{0xff, 0xd8})
	return data
}

func BenchmarkLiveFrame(b *testing.B) {
	data := livePacket(256 << 10)
	r := bytes.NewReader(data)
	b.ReportAllocs()
	var reader LiveFrameReader
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r.Reset(data)
		if _, err := reader.Read(r); err != nil {
			b.Fatal(err)
		}
	}
}

func TestLiveFrameReader(t *testing.T) {
	var reader LiveFrameReader
	input := bytes.NewReader(bytes.Join([][]byte{livePacket(1024), make([]byte, 4), livePacket(2), livePacket(100)[:110]}, nil))
	for _, want := range []int{1024, 0, 2} {
		frame, err := reader.Read(input)
		if err != nil || len(frame.JPEG) != want {
			t.Fatalf("got %d bytes, %v, want %d", len(frame.JPEG), err, want)
		}
	}
	if frame, err := reader.Read(input); err == nil || len(frame.JPEG) != 0 {
		t.Fatal("truncated packet exposed stale data")
	}
}
