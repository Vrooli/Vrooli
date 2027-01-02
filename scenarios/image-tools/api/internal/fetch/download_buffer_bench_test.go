package fetch

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkDownloadObservation models the streaming hash, observer and file
// writes. It excludes network and does not force filesystem cache eviction.
func BenchmarkDownloadObservation(b *testing.B) {
	data := make([]byte, 16<<20)
	for _, cfg := range []struct {
		name string
		size int
	}{{"32KiB", 32 << 10}, {"1MiB", 1 << 20}} {
		b.Run(cfg.name, func(b *testing.B) {
			file, err := os.OpenFile(filepath.Join(b.TempDir(), "download"), os.O_CREATE|os.O_RDWR, 0o600)
			if err != nil {
				b.Fatal(err)
			}
			defer file.Close()
			buffer := make([]byte, cfg.size)
			b.SetBytes(int64(len(data)))
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := file.Seek(0, io.SeekStart); err != nil {
					b.Fatal(err)
				}
				r := &progressReader{r: bytes.NewReader(data), total: int64(len(data)), observe: func(int64, int64) error { return nil }}
				if _, err := io.CopyBuffer(io.MultiWriter(file, sha256.New()), r, buffer); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
