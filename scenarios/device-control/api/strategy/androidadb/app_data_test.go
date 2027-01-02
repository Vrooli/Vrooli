package androidadb

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/appdata"
)

type appDataRunner struct {
	list, stat, head []byte
	err              error
	calls            []string
}

func (r *appDataRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return r.RunBounded(ctx, name, 1<<20, args...)
}

func (r *appDataRunner) RunBounded(_ context.Context, name string, _ int, args ...string) ([]byte, error) {
	call := strings.Join(append([]string{name}, args...), " ")
	r.calls = append(r.calls, call)
	if r.err != nil {
		return nil, r.err
	}
	switch {
	case strings.Contains(call, "head -c"):
		return r.head, nil
	case strings.Contains(call, "head -n"):
		return r.list, nil
	case strings.Contains(call, "if [ -L"):
		return r.stat, nil
	}
	return nil, errors.New("unexpected app-data command")
}

func TestInspectAppDataListsBoundedEntriesThroughRunAs(t *testing.T) {
	runner := &appDataRunner{list: []byte("d|4096|1700000000|databases\nf|12|1700000001|notes.txt\nf|7|1700000002|skipme\n")}
	adapter := NewWithRunner(runner, "usb")
	listing, err := adapter.InspectAppData(context.Background(), "com.example.app", "shared_prefs", 2)
	require.NoError(t, err)
	require.Equal(t, "com.example.app", listing.Package)
	require.Equal(t, "/data/data/com.example.app", listing.DataDir)
	require.Equal(t, "/data/data/com.example.app/shared_prefs", listing.Path)
	require.True(t, listing.Truncated)
	require.Len(t, listing.Entries, 2)
	require.Equal(t, "databases", listing.Entries[0].Name)
	require.True(t, listing.Entries[0].Directory)
	require.Equal(t, uint64(12), listing.Entries[1].SizeBytes)
	require.Equal(t, "/data/data/com.example.app/shared_prefs/notes.txt", listing.Entries[1].Path)
	require.NotEmpty(t, runner.calls)
	require.Contains(t, runner.calls[0], "run-as com.example.app")

	_, err = adapter.InspectAppData(context.Background(), "not a package", "", 0)
	require.Error(t, err)
	_, err = adapter.InspectAppData(context.Background(), "com.example.app", "../secret", 0)
	require.Error(t, err)
	_, err = adapter.InspectAppData(context.Background(), "com.example.app", "bad path", 0)
	require.Error(t, err)
	_, err = adapter.InspectAppData(context.Background(), "com.example.app", "", appdata.MaxLimit+1)
	require.Error(t, err)
}

func TestReadAppDataFileIsBoundedAndRefusesNonRegular(t *testing.T) {
	runner := &appDataRunner{stat: []byte("10|regular file\n"), head: []byte("0123456789")}
	adapter := NewWithRunner(runner, "usb")
	file, err := adapter.ReadAppDataFile(context.Background(), "com.example.app", "files/state.json", 4)
	require.NoError(t, err)
	require.Equal(t, []byte("0123"), file.Data)
	require.Equal(t, uint64(10), file.SizeBytes)
	require.True(t, file.Truncated)
	require.Equal(t, "/data/data/com.example.app/files/state.json", file.Path)

	exactRunner := &appDataRunner{stat: []byte("5|regular file\n"), head: []byte("hello")}
	exact, err := NewWithRunner(exactRunner, "usb").ReadAppDataFile(context.Background(), "com.example.app", "files/a", 5)
	require.NoError(t, err)
	require.Equal(t, []byte("hello"), exact.Data)
	require.False(t, exact.Truncated)

	runner.stat = []byte("4096|directory\n")
	_, err = adapter.ReadAppDataFile(context.Background(), "com.example.app", "files", 16)
	require.ErrorIs(t, err, appdata.ErrNotRegular)
	runner.stat = []byte("1|symbolic link\n")
	_, err = adapter.ReadAppDataFile(context.Background(), "com.example.app", "files/link", 16)
	require.Error(t, err)
	_, err = adapter.ReadAppDataFile(context.Background(), "com.example.app", "", 16)
	require.ErrorIs(t, err, appdata.ErrInvalidPath)
	_, err = adapter.ReadAppDataFile(context.Background(), "com.example.app", "files/a", appdata.MaxReadBytes+1)
	require.Error(t, err)

	runner.err = errors.New("run-as: package is not debuggable")
	_, err = adapter.ReadAppDataFile(context.Background(), "com.example.app", "files/a", 16)
	require.Error(t, err)
	require.Contains(t, err.Error(), "com.example.app")
	require.Contains(t, err.Error(), "run-as")
}
