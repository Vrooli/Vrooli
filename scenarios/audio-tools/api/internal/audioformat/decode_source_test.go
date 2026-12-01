package audioformat

import (
	"bytes"
	"encoding/binary"
	"io"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPCMDecodeSourceContainerAdmission(t *testing.T) {
	box := func(name string, size uint32) []byte {
		header := make([]byte, 8)
		binary.BigEndian.PutUint32(header[:4], size)
		copy(header[4:], name)
		return header
	}
	signature := append(box("ftyp", 16), []byte("M4A \x00\x00\x02\x00")...)
	testCases := []struct {
		name string
		body []byte
		want error
	}{
		{"media before metadata", box("mdat", 8), ErrSourceRequiresSeek},
		{"metadata before media", append(box("moov", 512*1024), box("mdat", 8)...), nil},
		{"empty size", box("free", 0), errInvalidMediaLayout},
		{"truncated extended header", box("free", 1), errInvalidMediaLayout},
		{"oversized metadata prefix", box("free", mediaLayoutPrefix+1), errInvalidMediaLayout},
		{"large metadata allowed after header", append(box("moov", 1), []byte{0, 0, 0, 0, 0, 9, 0, 0}...), nil},
	}
	for _, tt := range testCases {
		t.Run(tt.name, func(t *testing.T) {
			data := append(bytes.Clone(signature), tt.body...)
			prepared, err := inspectPCMDecodeSource(bytes.NewReader(data))
			require.ErrorIs(t, err, tt.want)
			if tt.want == nil {
				result, err := io.ReadAll(prepared)
				require.NoError(t, err)
				require.Equal(t, data, result)
			}
		})
	}
}
