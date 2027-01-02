package channel

import (
	"bytes"
	"log"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/platform-go/desktopowner"
	"github.com/vrooli/platform-go/nodestate"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	"google.golang.org/protobuf/proto"

	"vrooli-bridge/agent/internal/config"
	"vrooli-bridge/agent/internal/credentialgrant"
)

func TestManagedConnectionKeepsLookCeilingWithoutASettingsFile(t *testing.T) {
	t.Setenv(desktopowner.OptInEnvironment, "1")
	_, verifier := testCPKeys(t)
	cfg := config.Config{NodeID: "fixture", StateDir: t.TempDir(), ManagedConnection: true, Capabilities: []string{"*"}}
	client := NewClient(cfg, WithCPVerifier(verifier), WithCredentialGrants(credentialgrant.NewMemoryStore()))
	require.Empty(t, client.Handshake().Capabilities)
	require.NoError(t, client.SyncCredentialGrants(t.Context()), "no grant endpoint is needed")
	require.Empty(t, client.sampler.Sample().Capabilities)
	require.Equal(t, nodestate.LevelLook, client.limit.Level())
	require.False(t, client.desktopOwnerOptedIn())
	require.Error(t, client.limit.Allows(client.desktopNeeds()))
	client.cfg.DesktopCompanion = true
	require.False(t, client.desktopOwnerOptedIn())
	require.Error(t, client.limit.Allows(client.desktopNeeds()))
	require.False(t, client.fullControl())
}

func TestManagedConnectionRejectsSignedAccessAsk(t *testing.T) {
	signer, verifier := testCPKeys(t)
	var logs bytes.Buffer
	client := NewClient(config.Config{NodeID: "fixture", StateDir: t.TempDir(), ManagedConnection: true}, WithCPVerifier(verifier), WithLogger(log.New(&logs, "", 0)))
	// An inert request. The managed connection must decline the whole
	// operation before even interpreting its contents.
	frame := &channelv1.ServerFrame{Payload: &channelv1.ServerFrame_AccessAsk{}}
	client.handleServerFrame(signFrame(t, signer, frame))
	require.Contains(t, logs.String(), "managed inventory connection declined")
	require.Zero(t, client.rejectedFrames.Load(), "a signed refusal must not be reported as a signature failure")
}

func TestManagedConnectionRefusesAllOtherFrames(t *testing.T) {
	fields := (&channelv1.ServerFrame{}).ProtoReflect().Descriptor().Oneofs().ByName("payload").Fields()
	for i := 0; i < fields.Len(); i++ {
		f := fields.Get(i)
		frame := &channelv1.ServerFrame{}
		frame.ProtoReflect().Mutable(f)
		switch f.Name() {
		case "ack", "ping", "abort", "job", "reviewed_job":
			require.True(t, managedFrame(frame), f.Name())
		default:
			require.False(t, managedFrame(frame), f.Name())
		}
	}
	require.False(t, managedFrame(&channelv1.ServerFrame{}))
}

func TestManagedConnectionOnlyRunsExactInventory(t *testing.T) {
	_, review, _ := reviewedFixture(t, false)
	require.True(t, managedInventory(review.Job))
	for name, mutate := range map[string]func(*channelv1.JobPush){
		"another app":         func(j *channelv1.JobPush) { j.Scenario = "another" },
		"another verb":        func(j *channelv1.JobPush) { j.Verb = "host" },
		"extra arguments":     func(j *channelv1.JobPush) { j.Args = append(j.Args, "--other") },
		"different arguments": func(j *channelv1.JobPush) { j.Args = nil },
		"timeout absent":      func(j *channelv1.JobPush) { j.TimeoutSeconds = 0 },
		"timeout excessive":   func(j *channelv1.JobPush) { j.TimeoutSeconds = 901 },
		"output":              func(j *channelv1.JobPush) { j.Outputs = []*channelv1.ArtifactOutput{{Name: "file"}} },
		"credential": func(j *channelv1.JobPush) {
			j.CredentialInjections = []*channelv1.CredentialInjection{{EnvName: "TOKEN"}}
		},
		"invalid run": func(j *channelv1.JobPush) { j.RunId = "../other" },
	} {
		job := proto.Clone(review.Job).(*channelv1.JobPush)
		mutate(job)
		require.False(t, managedInventory(job), name)
	}
	_, validator, _ := reviewedFixture(t, true)
	require.False(t, managedInventory(validator.Job))
}
