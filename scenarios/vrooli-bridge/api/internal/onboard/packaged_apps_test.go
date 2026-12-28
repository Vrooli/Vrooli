package onboard_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"vrooli-bridge/internal/onboard"
	"vrooli-bridge/internal/onboard/mocks"
)

func rentalJoin(t *testing.T, driver *mocks.FakeSSHDriver, packager *mocks.FakeAppPackager) (onboard.Service, onboard.StartInput) {
	t.Helper()
	svc := onboard.NewService(mocks.NewFakeRepository(), driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
		onboard.WithWorkingTreeSource(&mocks.FakeWorkingTreeSource{}),
		onboard.WithArtifactBuilder(&mocks.FakeArtifactBuilder{}),
		onboard.WithAppPackager(packager),
	)
	in := validInput()
	in.SetupPreset, in.SourceMode = "rental", onboard.SourceModeWorkingTree
	return svc, in
}

// A rented computer has nothing to build with, so the apps it is for arrive
// finished, after it joined.
func TestStart_ARentalIsSentItsAppsFinished(t *testing.T) {
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc, in := rentalJoin(t, driver, &mocks.FakeAppPackager{})
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State, op.FailureDetail)
	require.Len(t, driver.SentApps, 1)
	require.Equal(t, "system-monitor", driver.SentApps[0].App)
	require.NotEmpty(t, driver.SentApps[0].TreeDir)
}

func TestStart_AComputerOfOnesOwnIsSentNoApp(t *testing.T) {
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc, in := rentalJoin(t, driver, &mocks.FakeAppPackager{})
	in.SetupPreset = "presence"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	require.Equal(t, onboard.StatePaired, waitTerminal(t, svc, dec.OpID).State)
	require.Empty(t, driver.SentApps)
}

// The computer has joined by then: an app that did not arrive does not undo it.
func TestStart_AnAppThatCannotBeSentLeavesTheRentalJoined(t *testing.T) {
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc, in := rentalJoin(t, driver, &mocks.FakeAppPackager{PackageErr: errors.New("no screens built")})
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	require.Equal(t, onboard.StatePaired, waitTerminal(t, svc, dec.OpID).State)
	require.Empty(t, driver.SentApps)
}

// A try answers whether the apps could be sent, so that nothing is paid for a
// computer that would arrive without them.
func TestStart_ATryForARentalSaysWhetherItsAppsCanBeSent(t *testing.T) {
	packager := &mocks.FakeAppPackager{ReadyErr: errors.New("this vrooli makes no packages")}
	svc, in := rentalJoin(t, &mocks.FakeSSHDriver{}, packager)
	in.DryRun = true
	_, err := svc.Start(context.Background(), in)
	var invalid onboard.ErrInvalid
	require.ErrorAs(t, err, &invalid)
	require.Contains(t, invalid.Reason, "makes no packages")
	in.SetupPreset = "presence"
	_, err = svc.Start(context.Background(), in)
	require.NoError(t, err)
	packager.ReadyErr, in.SetupPreset = nil, "rental"
	_, err = svc.Start(context.Background(), in)
	require.NoError(t, err)
}

// A computer that joined has its files. When only an app did not arrive, only
// that is sent: the files here may have changed all day since.
func TestStart_AJoinedRentalIsSentOnlyItsApps(t *testing.T) {
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	svc, in := rentalJoin(t, driver, &mocks.FakeAppPackager{})
	in.SetupPreset = "rental-apps"
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State, op.FailureDetail)
	require.Len(t, driver.SentApps, 1)
	require.Equal(t, "system-monitor", driver.SentApps[0].App)
	require.Zero(t, driver.SyncTreeCalls+driver.PushArtifactsCalls)
	_, events, err := svc.GetOp(context.Background(), dec.OpID)
	require.NoError(t, err)
	for _, event := range events {
		require.Contains(t, []string{onboard.StepSSHSetup, onboard.StepPackagedApps}, event.StepID)
	}
}
