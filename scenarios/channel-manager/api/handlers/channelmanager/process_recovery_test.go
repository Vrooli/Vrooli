package channelmanager

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"channel-manager/integrations/assetstudio"
	core "channel-manager/internal/channelmanager"
	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/scheduletest"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/channel-manager/v1/channelmanager"
)

// Both API processes hold the same pre-commit snapshot before either is
// released. A crash deliberately bypasses all deferred cleanup.
type processCase struct {
	DB, Effects, Cut, Release string
	Package                   core.ReleasePackage
	At                        time.Time
}

func TestPrivatePublisherProcess(t *testing.T) {
	work := os.Getenv("CHANNEL_TEST_RACE")
	if work == "" {
		t.Skip("spawned by the isolated publisher tests")
	}
	index := os.Getenv("CHANNEL_TEST_INDEX")
	raw, err := os.ReadFile(filepath.Join(work, "input.json"))
	require.NoError(t, err)
	var x processCase
	require.NoError(t, json.Unmarshal(raw, &x))
	p := x.Package
	clock := scheduletest.New(x.At)
	source := &approvalFixture{p: p}
	movie := p.Media[0]
	assets := &assetResolverStub{reference: assetstudio.Reference{ID: movie.ID, ContentSHA256: movie.SHA256, ReleaseVersion: movie.Version, ByteLength: movie.Bytes, RightsRef: movie.RightsRef, Width: movie.Width, Height: movie.Height, MediaType: movie.MediaType}}
	provider := &destinationFixture{file: x.Effects, now: clock.Now, cut: func(phase string) {
		if x.Cut == phase {
			os.Exit(73)
		}
	}}
	h := &releaseHarness{t: t, path: x.DB, now: clock, source: source, assets: assets, provider: provider}
	h.open()
	defer h.close()
	source.barrier = func() {
		if os.WriteFile(filepath.Join(work, "ready-"+index), nil, 0600) != nil {
			os.Exit(81)
		}
		deadline := time.Now().Add(20 * time.Second)
		for {
			if _, err := os.Stat(filepath.Join(work, "go")); err == nil {
				break
			}
			if time.Now().After(deadline) {
				os.Exit(82)
			}
			time.Sleep(5 * time.Millisecond)
		}
		if x.Cut == "before-commit" {
			os.Exit(73)
		}
	}
	if x.Release == "" {
		req := &pb.SubmitReleaseRequest{IdentityId: p.IdentityID, Lane: p.Lane, DraftId: p.DraftID, DraftRevisionId: p.Revision, DecisionId: p.DecisionID, PackageDigest: p.Digest, AssetIds: []string{movie.ID}, IdempotencyKey: "admission-" + index}
		_, err = h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(req))
	} else {
		_, err = h.client.BeginRelease(t.Context(), connect.NewRequest(&pb.ReleaseControlRequest{ReleaseId: x.Release, PackageDigest: p.Digest}))
	}
	if connect.CodeOf(err) == connect.CodeAborted {
		os.Exit(74)
	}
	require.NoError(t, err)
}

func raceWorkers(h *releaseHarness, n int, release, cut string, during func()) []int {
	t := h.t
	t.Helper()
	tmp := t.TempDir()
	x := processCase{DB: h.path, Effects: h.provider.file, Cut: cut, Package: h.source.p, At: h.now.Now(), Release: release}
	raw, err := json.Marshal(x)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "input.json"), raw, 0600))
	exe, err := os.Executable()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var children []*exec.Cmd
	var logs []*bytes.Buffer
	defer func() {
		for _, proc := range children {
			if proc.ProcessState == nil {
				_ = proc.Process.Kill()
				_ = proc.Wait()
			}
		}
	}()
	for i := range n {
		proc := exec.CommandContext(ctx, exe, "-test.run=^TestPrivatePublisherProcess$", "-test.v")
		proc.Env = append(os.Environ(), "CHANNEL_TEST_RACE="+tmp, fmt.Sprintf("CHANNEL_TEST_INDEX=%d", i))
		out := &bytes.Buffer{}
		proc.Stdout, proc.Stderr = out, out
		require.NoError(t, proc.Start())
		children = append(children, proc)
		logs = append(logs, out)
	}
	require.Eventually(t, func() bool { files, _ := filepath.Glob(filepath.Join(tmp, "ready-*")); return len(files) == n }, 15*time.Second, 10*time.Millisecond)
	if during != nil {
		during()
	}
	require.NoError(t, os.WriteFile(filepath.Join(tmp, "go"), nil, 0600))
	var exits []int
	for i, proc := range children {
		_ = proc.Wait()
		code := proc.ProcessState.ExitCode()
		require.Contains(t, []int{0, 73, 74}, code, logs[i].String())
		exits = append(exits, code)
	}
	return exits
}

func TestPublicationProcessRaceAndRestore(t *testing.T) {
	h := privateInstallation(t)
	ctx := t.Context()
	h.frame()
	require.ElementsMatch(t, []int{0, 74}, raceWorkers(h, 2, "", "", nil), "one reservation across processes")
	s := h.state()
	require.Len(t, s.Actions, 1)
	require.Len(t, s.Releases, 1)
	var release string
	for _, r := range s.Releases {
		release = r.ID
	}
	h.now.Advance(80 * time.Minute)
	require.ElementsMatch(t, []int{73, 74}, raceWorkers(h, 2, release, "after-acceptance", nil))
	effect, err := os.ReadFile(h.provider.file)
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(effect), "\n"))
	var decoded core.PublicationObservation
	require.NoError(t, json.Unmarshal(effect, &decoded))
	original := h.state().FindRelease(release)
	require.Equal(t, decoded.AttemptID, original.Attempt.ID)
	require.Empty(t, original.Evidence)
	backup := filepath.Join(t.TempDir(), "restored.db")
	_, err = h.db.ExecContext(ctx, "VACUUM INTO ?", backup)
	require.NoError(t, err)
	h.close()
	h.path = backup
	h.open()
	var integrity string
	require.NoError(t, h.db.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity))
	require.Equal(t, "ok", integrity)
	require.Equal(t, original, h.state().FindRelease(release))
	lookup := connect.NewRequest(&pb.GetReleaseRequest{ReleaseId: release})
	status, err := h.client.GetRelease(ctx, lookup)
	require.NoError(t, err)
	require.Equal(t, "reconcile", status.Msg.NextAction)
	_, err = h.client.BeginRelease(ctx, controlFor(status.Msg))
	require.Error(t, err)
	// Plant a duplicate only in a distinct copy of the external log.
	originalLog := h.provider.file
	h.provider.file = filepath.Join(t.TempDir(), "duplicate.jsonl")
	require.NoError(t, os.WriteFile(h.provider.file, bytes.Repeat(effect, 2), 0600))
	_, err = h.client.ReconcileRelease(ctx, controlFor(status.Msg))
	require.Error(t, err)
	require.Empty(t, h.state().FindRelease(release).Evidence)
	h.provider.file = originalLog
	for range 2 {
		checked, err := h.client.ReconcileRelease(ctx, controlFor(status.Msg))
		require.NoError(t, err)
		require.Equal(t, "verified_provider_receipt", checked.Msg.OutcomeSource)
	}
	h.restart()
	require.Len(t, h.state().FindRelease(release).Evidence, 1)
	remaining, err := os.ReadFile(h.provider.file)
	require.NoError(t, err)
	require.Equal(t, effect, remaining)
	t.Logf("Two actual API processes contended after reading one revision. One slot, asset and decision reserved. One process exited immediately after external fixture fsync. Restored SQLite integrity=%s. Duplicate log rejected. Repeated lookup left one effect and one observation.", integrity)
}

func TestReleaseCrashAndCancellation(t *testing.T) {
	for _, cut := range []string{"before-commit", "before-effect", "cancel-before-commit"} {
		t.Run(cut, func(t *testing.T) {
			h := privateInstallation(t)
			req := h.frame()
			r, err := h.client.SubmitReleaseV2(t.Context(), connect.NewRequest(req))
			require.NoError(t, err)
			h.now.Advance(80 * time.Minute)
			exit := 73
			next := "begin"
			if cut == "before-effect" {
				next = "reconcile"
			}
			if cut == "cancel-before-commit" {
				next = "cancelled"
				exit = 74
			}
			exits := raceWorkers(h, 1, r.Msg.Receipt.Id, cut, func() {
				if cut != "cancel-before-commit" {
					return
				}
				_, err := h.client.CancelRelease(t.Context(), controlFor(r.Msg.Receipt))
				require.NoError(t, err)
			})
			require.Equal(t, []int{exit}, exits)
			h.restart()
			require.NoFileExists(t, h.provider.file)
			require.Equal(t, next, h.state().FindRelease(r.Msg.Receipt.Id).NextAction(h.now.Now()))
			if next != "begin" {
				_, err = h.client.BeginRelease(t.Context(), controlFor(r.Msg.Receipt))
				require.Error(t, err)
				require.NoFileExists(t, h.provider.file)
			}
		})
	}
}

func TestReleaseDiskFailureHasNoPhantom(t *testing.T) {
	h := privateInstallation(t)
	req := h.frame()
	ctx := t.Context()
	_, err := h.db.Exec("CREATE TRIGGER broken_disk BEFORE INSERT ON channel_release BEGIN SELECT RAISE(ABORT, 'fixture disk error'); END;")
	require.NoError(t, err)
	_, err = h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.Error(t, err)
	require.Empty(t, h.state().Actions)
	require.Empty(t, h.state().Releases)
	_, err = h.db.Exec("DROP TRIGGER broken_disk")
	require.NoError(t, err)
	r, err := h.client.SubmitReleaseV2(ctx, connect.NewRequest(req))
	require.NoError(t, err)
	_, err = h.db.Exec("CREATE TRIGGER broken_disk BEFORE UPDATE ON channel_release BEGIN SELECT RAISE(ABORT, 'fixture disk error'); END;")
	require.NoError(t, err)
	h.now.Advance(80 * time.Minute)
	_, err = h.client.BeginRelease(ctx, controlFor(r.Msg.Receipt))
	require.Error(t, err)
	h.restart()
	require.Nil(t, h.state().FindRelease(r.Msg.Receipt.Id).Attempt)
	require.NoFileExists(t, h.provider.file)
}
