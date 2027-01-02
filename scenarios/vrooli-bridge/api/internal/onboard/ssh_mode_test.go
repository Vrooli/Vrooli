package onboard_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/schedule"

	"vrooli-bridge/internal/onboard"
	"vrooli-bridge/internal/onboard/mocks"
)

// recordingPath records when onboarding opens, keeps and releases the way back.
type recordingPath struct {
	steps chan string
}

func (p recordingPath) Carry(_ context.Context, machineID string, conn onboard.Conn) (func(), error) {
	p.steps <- "carry " + machineID + " to " + conn.Host
	return func() { p.steps <- "release" }, nil
}

func (p recordingPath) Keep(_ context.Context, machineID, _ string) error {
	p.steps <- "keep " + machineID
	return nil
}

func TestStart_SSHModeCarriesTheWayBackAndKeepsIt(t *testing.T) {
	repo := mocks.NewFakeRepository()
	driver := &mocks.FakeSSHDriver{RunBootstrapMarkers: successMarkers(testNodeID)}
	path := recordingPath{steps: make(chan string, 8)}
	svc := onboard.NewService(repo, driver, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{Online: true}, schedule.System(),
		onboard.WithEnrollmentResolver(fixedEnrollmentResolver{nodeID: testNodeID, paired: true}),
		onboard.WithRevisionResolver(&fakeRevResolver{}),
		onboard.WithWorkingTreeSource(&mocks.FakeWorkingTreeSource{}),
		onboard.WithArtifactBuilder(&mocks.FakeArtifactBuilder{}),
		onboard.WithReturnPath(path),
	)
	in := validInput()
	in.ControlPlaneURL, in.ReachabilityMode, in.MachineID = "", "ssh", "rented"
	in.SetupPreset, in.SourceMode = "presence", onboard.SourceModeWorkingTree
	dec, err := svc.Start(context.Background(), in)
	require.NoError(t, err)
	op := waitTerminal(t, svc, dec.OpID)
	require.Equal(t, onboard.StatePaired, op.State, op.FailureDetail)
	require.Equal(t, onboard.SSHReturnURL, op.ControlPlaneURL)
	require.Equal(t, "ssh", op.ReachabilityMode)
	for _, want := range []string{"carry rented to " + in.Host, "keep rented", "release"} {
		require.Equal(t, want, <-path.steps)
	}
}

func TestStart_SSHModeIsRefusedWhenItCannotHold(t *testing.T) {
	svc := func(options ...onboard.Option) onboard.Service {
		return onboard.NewService(mocks.NewFakeRepository(), &mocks.FakeSSHDriver{}, &mocks.FakeCodeIssuer{Code: testCode}, &mocks.FakeOnlineConfirmer{}, schedule.System(),
			append(options, onboard.WithRevisionResolver(&fakeRevResolver{}))...)
	}
	path := onboard.WithReturnPath(recordingPath{steps: make(chan string, 8)})
	for name, test := range map[string]struct {
		service      onboard.Service
		url, machine string
	}{
		"no way back on this Bridge": {svc(), "", "rented"},
		"no machine to keep it for":  {svc(path), "", ""},
		"an address of the caller's": {svc(path), "http://192.0.2.1:18767", "rented"},
	} {
		in := validInput()
		in.ControlPlaneURL, in.ReachabilityMode, in.MachineID = test.url, "ssh", test.machine
		_, err := test.service.Start(context.Background(), in)
		var invalid onboard.ErrInvalid
		require.ErrorAs(t, err, &invalid, name)
	}
}

func TestSSHModeAddressIsTheServersOwnLoopback(t *testing.T) {
	_, err := onboard.ValidateControlPlaneURL(onboard.SSHReturnURL, onboard.ReachabilitySSH)
	require.NoError(t, err)
	_, err = onboard.ValidateControlPlaneURL("http://192.0.2.1:47767", onboard.ReachabilitySSH)
	require.Error(t, err)
	_, err = onboard.ValidateControlPlaneURL(onboard.SSHReturnURL, onboard.ReachabilityLAN)
	require.Error(t, err)
}
