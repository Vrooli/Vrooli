package validationmatrix

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"time"

	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

// A validator that only started the process used to get a BAS receipt
// solely from the sidecar's filename, even for a required business workflow.
func TestLaunchSidecarCannotProveWorkflow(t *testing.T) {
	request := CellRequest{
		RunID: "matrix-run", MatrixID: "matrix", ArtifactDigest: "sha256:" + strings.Repeat("a", 64),
		Journey: JourneySelection{JourneyID: "save-result", ExecutionMode: "observer", Required: true},
		Cell:    &domainv1.ValidationCell{CellId: "save-cell", ScenarioName: "example", JourneyId: "save-result", TargetId: "bridge:device", EnvironmentProfile: domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL},
	}
	bundle := map[string][]byte{
		"launch-trace.json":      []byte(`{"status":"passed","exit_code":0}`),
		"machine-assertion.json": []byte(`{"status":"passed","target_owned":true,"os":"windows","architecture":"amd64"}`),
		"journey-sidecar.json":   []byte(`{"status":"passed","scenario":"example","journey":"save-result","profile":"normal","steps":["launch"]}`),
	}
	evidence, err := expandEvidenceBundle(bundle, "device", "job", request)
	require.Error(t, err, "launch was promoted to a provider workflow: %v", evidence)
	for _, item := range evidence {
		require.NotEqual(t, domainv1.LayeredEvidence_KIND_BAS_WORKFLOW, item.GetKind())
	}
}

func launchRequest() CellRequest {
	digest := "sha256:" + strings.Repeat("a", 64)
	return CellRequest{
		RunID: "matrix-run", MatrixID: "matrix", ArtifactDigest: digest,
		Journey: JourneySelection{JourneyID: "desktop-smoke", ExecutionMode: "platform", Required: true},
		Cell:    &domainv1.ValidationCell{CellId: "cell", ScenarioName: "example", JourneyId: "desktop-smoke", TargetId: "bridge:device", ArtifactDigest: digest, EnvironmentProfile: domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL},
		Target:  &domainv1.ValidationTargetDescriptor{TargetId: "bridge:device", Available: true, Os: "windows", Architecture: "amd64"},
	}
}

func launchBundle(t *testing.T, r CellRequest) map[string][]byte {
	t.Helper()
	encode := func(m proto.Message) []byte {
		b, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(m)
		require.NoError(t, err)
		return b
	}
	trace := encode(&domainv1.DesktopLaunchTrace{RunId: r.RunID, MatrixId: r.MatrixID, CellId: r.Cell.CellId, TargetId: r.Cell.TargetId, Scenario: r.Cell.ScenarioName,
		Journey: r.Cell.JourneyId, Profile: "normal", Digest: r.ArtifactDigest, Status: "passed", ExitCode: proto.Int32(0), DurationMs: proto.Int64(350)})
	machine := encode(&domainv1.DesktopMachineAssertion{Os: r.Target.Os, Architecture: r.Target.Architecture, ObservedAt: timestamppb.New(time.Unix(1770000000, 0)), TraceDigest: checksum(trace), Status: "passed", TargetOwned: true})
	sidecar := encode(&domainv1.DesktopLaunchSidecar{Scenario: r.Cell.ScenarioName, Journey: r.Cell.JourneyId, Profile: "normal", Status: "passed", Steps: []string{"launch"}})
	return map[string][]byte{launchTrace: trace, launchMachine: machine, launchSidecar: sidecar}
}

func TestBridgeLaunchRequiresCompleteRedactedMatchingPlatformTrace(t *testing.T) {
	request := launchRequest()
	bundle := launchBundle(t, request)
	proof, err := expandEvidenceBundle(bundle, "device", "job", request)
	require.NoError(t, err)
	require.Len(t, proof, 2)
	require.Equal(t, domainv1.LayeredEvidence_KIND_DESKTOP_RUNTIME, proof[0].Kind)
	require.Equal(t, domainv1.LayeredEvidence_KIND_MACHINE_ASSERTION, proof[1].Kind)
	for _, item := range proof {
		require.True(t, item.GetRedacted())
		require.True(t, validSHA256(item.GetSha256()))
		require.Contains(t, item.GetUri(), "bridge://run/job/evidence-bundle.tar.gz#")
	}
	for name, change := range map[string]func(*CellRequest){
		"another run":      func(r *CellRequest) { r.RunID += "2" },
		"another matrix":   func(r *CellRequest) { r.MatrixID += "2" },
		"another cell":     func(r *CellRequest) { r.Cell.CellId += "2" },
		"another scenario": func(r *CellRequest) { r.Cell.ScenarioName += "2" },
		"another job":      func(r *CellRequest) { r.Journey.JourneyID = "plan"; r.Cell.JourneyId = "plan" },
		"workflow":         func(r *CellRequest) { r.Journey.ExecutionMode = "observer" },
		"offline": func(r *CellRequest) {
			r.Cell.EnvironmentProfile = domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_OFFLINE
		},
		"another target": func(r *CellRequest) { r.Target.TargetId = "bridge:other"; r.Cell.TargetId = "bridge:other" },
		"wrong OS":       func(r *CellRequest) { r.Target.Os = "linux" },
		"wrong arch":     func(r *CellRequest) { r.Target.Architecture = "arm64" },
		"other artifact": func(r *CellRequest) {
			r.ArtifactDigest = "sha256:" + strings.Repeat("b", 64)
			r.Cell.ArtifactDigest = r.ArtifactDigest
		},
	} {
		t.Run(name, func(t *testing.T) {
			other := launchRequest()
			change(&other)
			proof, err := expandEvidenceBundle(bundle, "device", "job", other)
			require.Error(t, err)
			require.Empty(t, proof)
		})
	}
	for name, change := range map[string]func(map[string][]byte){
		"tampered trace": func(m map[string][]byte) { m[launchTrace] = append(m[launchTrace], ' ') },
		"wrong machine": func(m map[string][]byte) {
			m[launchMachine] = bytes.ReplaceAll(m[launchMachine], []byte("windows"), []byte("linux"))
		},
		"unexpected raw log": func(m map[string][]byte) {
			m[launchMachine] = append([]byte(`{"output":"private",`), m[launchMachine][1:]...)
		},
		"duplicate field": func(m map[string][]byte) {
			m[launchSidecar] = append([]byte(`{"status":"failed",`), m[launchSidecar][1:]...)
		},
		"injected task": func(m map[string][]byte) {
			m[launchSidecar] = bytes.ReplaceAll(m[launchSidecar], []byte("launch"), []byte("save"))
		},
		"missing sidecar": func(m map[string][]byte) { delete(m, launchSidecar) },
	} {
		t.Run(name, func(t *testing.T) {
			m := launchBundle(t, request)
			change(m)
			proof, err := expandEvidenceBundle(m, "device", "job", request)
			require.Error(t, err)
			require.Empty(t, proof)
		})
	}
}

func TestBridgeBundleRefusesAmbiguousOrOversizedInput(t *testing.T) {
	archive := func(members ...string) []byte {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		for _, name := range members {
			payload := []byte("{}")
			if name == "oversized" {
				payload = make([]byte, 300<<10)
				name = launchTrace
			}
			require.NoError(t, tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(payload)), Typeflag: tar.TypeReg}))
			_, err := tw.Write(payload)
			require.NoError(t, err)
		}
		require.NoError(t, tw.Close())
		require.NoError(t, gz.Close())
		return b.Bytes()
	}
	valid := archive(launchTrace, launchMachine, launchSidecar)
	_, err := readEvidenceBundle(valid)
	require.NoError(t, err)
	for _, bad := range [][]byte{
		archive(launchTrace, launchMachine, launchSidecar, launchTrace),
		archive("../launch-trace.json", launchMachine, launchSidecar),
		archive("oversized", launchMachine, launchSidecar),
		archive(launchTrace, launchMachine),
		append(append([]byte{}, valid...), valid...),
		valid[:len(valid)-5],
	} {
		_, err := readEvidenceBundle(bad)
		require.Error(t, err)
	}
}
