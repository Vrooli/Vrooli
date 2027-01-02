package collectors

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
)

func TestReadTCPStatesRequiresCompleteReadableEvidence(t *testing.T) {
	const header = "sl local_address rem_address st tx_queue rx_queue tr tm->when retrnsmt uid timeout inode\n"
	valid := header + " 0: 0100007F:1F90 0100007F:0050 01 00000000:00000000 00:00000000 00000000 1000 0 1\n"
	newSynRecv := header + " 0: 0100007F:1F90 0100007F:0050 0C 00000000:00000000 00:00000000 00000000 1000 0 1\n"

	tests := []struct {
		name           string
		files          map[string][]byte
		errs           map[string]error
		want           int
		wantNewSynRecv int
		fail           bool
	}{
		{name: "valid zero with IPv6 disabled", files: map[string][]byte{"/proc/net/tcp": []byte(header)}, errs: map[string]error{"/proc/net/tcp6": os.ErrNotExist}, want: 0},
		{name: "measured established connection", files: map[string][]byte{"/proc/net/tcp": []byte(valid)}, errs: map[string]error{"/proc/net/tcp6": os.ErrNotExist}, want: 1},
		{name: "measured new SYN receive state", files: map[string][]byte{"/proc/net/tcp": []byte(newSynRecv)}, errs: map[string]error{"/proc/net/tcp6": os.ErrNotExist}, wantNewSynRecv: 1},
		{name: "primary table unreadable", errs: map[string]error{"/proc/net/tcp": os.ErrPermission, "/proc/net/tcp6": os.ErrNotExist}, fail: true},
		{name: "IPv6 table unreadable", files: map[string][]byte{"/proc/net/tcp": []byte(header)}, errs: map[string]error{"/proc/net/tcp6": os.ErrPermission}, fail: true},
		{name: "no tables exist", errs: map[string]error{"/proc/net/tcp": os.ErrNotExist, "/proc/net/tcp6": os.ErrNotExist}, fail: true},
		{name: "invalid header", files: map[string][]byte{"/proc/net/tcp": []byte("garbage\n")}, errs: map[string]error{"/proc/net/tcp6": os.ErrNotExist}, fail: true},
		{name: "malformed row", files: map[string][]byte{"/proc/net/tcp": []byte(header + "broken\n")}, errs: map[string]error{"/proc/net/tcp6": os.ErrNotExist}, fail: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := readTCPStatesFrom(context.Background(), []string{"/proc/net/tcp", "/proc/net/tcp6"}, func(path string) ([]byte, error) {
				if err := tc.errs[path]; err != nil {
					return nil, err
				}
				return tc.files[path], nil
			})
			if tc.fail {
				if err == nil {
					t.Fatalf("readTCPStatesFrom() returned healthy inventory %#v for incomplete source", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("readTCPStatesFrom() error = %v", err)
			}
			if got["established"] != tc.want {
				t.Fatalf("established = %d, want %d", got["established"], tc.want)
			}
			if got["new_syn_recv"] != tc.wantNewSynRecv {
				t.Fatalf("new_syn_recv = %d, want %d", got["new_syn_recv"], tc.wantNewSynRecv)
			}
		})
	}
}

func TestReadTCPStatesHonorsCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := readTCPStatesFrom(ctx, []string{"/proc/net/tcp"}, func(string) ([]byte, error) {
		t.Fatal("read invoked after cancellation")
		return nil, errors.New("unreachable")
	})
	if err == nil || !strings.Contains(err.Error(), context.Canceled.Error()) {
		t.Fatalf("canceled read error = %v, want context cancellation", err)
	}
}
