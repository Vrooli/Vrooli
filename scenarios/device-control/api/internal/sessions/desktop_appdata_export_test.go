package sessions

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type appDataExportNative struct {
	applicationNative
	exportCalls   int
	exportApp     string
	exportRev     string
	exportPath    string
	exportOffset  uint64
	exportMax     int
	exportLeaseID string
	exportChunk   DesktopAppDataExportChunk
	exportErr     error
}

func (n *appDataExportNative) AppDataExport(_ context.Context, id, revision, relativePath string, offset uint64, maxBytes int, leaseID string) (DesktopAppDataExportChunk, error) {
	n.exportCalls++
	n.exportApp, n.exportRev, n.exportPath, n.exportOffset, n.exportMax, n.exportLeaseID = id, revision, relativePath, offset, maxBytes, leaseID
	return n.exportChunk, n.exportErr
}

func newAppDataExportNative(offset uint64) *appDataExportNative {
	data := []byte("chunk")
	sum := sha256.Sum256(data)
	return &appDataExportNative{
		applicationNative: applicationNative{
			catalog: DesktopApplications{Revision: "catalog", ExpiresAt: time.Now().Add(20 * time.Second), Applications: []DesktopApplication{{ID: "opaque", Name: "Editor", ProcessID: 42}}},
		},
		exportChunk: DesktopAppDataExportChunk{
			Path: "/home/owner/.config/app/files/large.bin", Offset: offset, NextOffset: offset + uint64(len(data)),
			SizeBytes: offset + 100, Data: data, EOF: false, SHA256: hex.EncodeToString(sum[:]),
		},
	}
}

func TestAppDataExportReadsResumableChunkUnderObservationLease(t *testing.T) {
	c, _, _, auth, lease := desktopFixture(t)
	const offset = uint64(33 << 20)
	native := newAppDataExportNative(offset)
	c.native = native
	got, err := c.AppDataExport(context.Background(), lease, "opaque", "catalog", "files/large.bin", offset, 0)
	require.NoError(t, err)
	require.Equal(t, []byte("chunk"), got.Data)
	require.True(t, got.EOF == false)
	require.Equal(t, offset, native.exportOffset)
	require.Equal(t, 1<<20, native.exportMax, "default chunk bound")
	require.Equal(t, "files/large.bin", native.exportPath)
	require.Equal(t, lease.Ref.SessionID, native.exportLeaseID)
	require.Equal(t, 1, native.exportCalls)

	for name, mutate := range map[string]func(){
		"missing app": func() { native.exportApp = "" },
		"bad offset":  func() { native.exportChunk.Offset = offset + 1 },
		"bad progress": func() {
			native.exportChunk.NextOffset = offset + uint64(len(native.exportChunk.Data)) + 1
		},
		"past size": func() { native.exportChunk.SizeBytes = offset },
		"bad hash":  func() { native.exportChunk.SHA256 = "not-a-sha256" },
		"bad path":  func() { native.exportChunk.Path = "relative/large.bin" },
	} {
		t.Run(name, func(t *testing.T) {
			fresh := newAppDataExportNative(offset)
			c.native = fresh
			if name != "missing app" {
				fresh.exportChunk = native.exportChunk
				mutate()
			} else {
				fresh.exportApp = ""
			}
			_, err := c.AppDataExport(context.Background(), lease, fresh.exportApp, "catalog", "files/large.bin", offset, 0)
			require.ErrorIs(t, err, ErrDesktopAdmission)
		})
	}

	native = newAppDataExportNative(offset)
	c.native = native
	for name, args := range map[string][3]string{
		"missing application": {"", "catalog", "files/large.bin"},
		"missing revision":    {"opaque", "", "files/large.bin"},
		"empty path":          {"opaque", "catalog", ""},
		"escaping path":       {"opaque", "catalog", "../large.bin"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := c.AppDataExport(context.Background(), lease, args[0], args[1], args[2], 0, 0)
			require.ErrorIs(t, err, ErrDesktopAdmission)
		})
	}
	_, err = c.AppDataExport(context.Background(), lease, "opaque", "catalog", "files/large.bin", offset, 4<<20+1)
	require.ErrorIs(t, err, ErrDesktopAdmission)
	auth.denied = true
	_, err = c.AppDataExport(context.Background(), lease, "opaque", "catalog", "files/large.bin", offset, 0)
	require.ErrorIs(t, err, ErrDesktopAdmission)
}
