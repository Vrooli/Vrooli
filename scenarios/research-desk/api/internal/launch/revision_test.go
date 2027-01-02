package launch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"

	"research-desk/internal/home"
)

func TestPacketAdmissionContractsPreserveExactRowsAndCarriedBytes(t *testing.T) {
	packet := []byte(`{"plan":{"rows":[{"topic":"alpha","ws":"RS1","result_contract": { "target" : "ship" }}],"carried":[{"topic":"beta","ws":"RS2","result_contract":{"target":"measure"}}]}}`)
	contracts, err := packetAdmissionContracts(packet)
	if err != nil {
		t.Fatal(err)
	}
	if len(contracts) != 2 || contracts[0].ContractID != "research:alpha:RS1" ||
		string(contracts[0].JSONSnapshot) != `{ "target" : "ship" }` || contracts[1].ContractID != "research:beta:RS2" {
		t.Fatalf("contracts did not preserve source assignments: %+v", contracts)
	}
	sum := sha256.Sum256(contracts[0].JSONSnapshot)
	if contracts[0].SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("contract hash does not bind exact bytes: %s", contracts[0].SHA256)
	}
}

func TestPacketAdmissionContractsRejectIncompleteOrDuplicateAssignments(t *testing.T) {
	for _, packet := range []string{
		`{"plan":{"rows":[{"topic":"alpha","ws":"RS1"}]}}`,
		`{"plan":{"rows":[{"topic":"alpha","ws":"RS1","result_contract":{}},{"topic":"alpha","ws":"RS1","result_contract":{}}]}}`,
	} {
		if _, err := packetAdmissionContracts([]byte(packet)); err == nil {
			t.Fatalf("accepted invalid contract assignments: %s", packet)
		}
	}
}

func TestBoundLaunchRechecksAfterAdmissionBeforeCreatingSession(t *testing.T) {
	for _, name := range []string{"changed kernel", "same-byte charter replacement"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			dir := filepath.Join(r.research, "cohorts", prepared)
			target := "research-desk:commission/" + prepared
			p := identity.Principal{Kind: identity.ActorAgent, Subject: "requester", Verified: true, Scopes: []string{"research-desk:write"},
				Grant: &identity.OperationGrant{ID: "grant", Approver: "operator", Operations: []string{"research.launch"}, Targets: []string{target}, ExpiresAt: time.Now().Add(time.Hour)}}
			var checks atomic.Int32
			ctx := authn.WithRequestOperationAuthority(identity.WithPrincipal(context.Background(), p), operationAuthorityFunc(
				func(context.Context, identity.Principal, string, string, string) error {
					if checks.Add(1) != 2 {
						return nil
					}
					if name == "changed kernel" {
						return os.WriteFile(filepath.Join(dir, home.KernelFile), []byte("Another objective"), 0o600)
					}
					charter := filepath.Join(dir, home.CharterFile)
					data, err := os.ReadFile(charter)
					if err != nil {
						return err
					}
					replacement := filepath.Join(dir, "replacement")
					if err := os.WriteFile(replacement, data, 0o600); err != nil {
						return err
					}
					return os.Rename(replacement, charter)
				}))
			if _, err := r.service.Launch(ctx, prepared, Choices{}); err != nil {
				t.Fatal(err)
			}
			r.wait(t, prepared)
			record := r.launchFile(t, prepared)
			if len(r.codex.created) != 0 || len(r.codex.typed()) != 0 || record.Authority != nil ||
				record.Failed == nil || record.Failed.Step != StepCreated ||
				!strings.Contains(record.Failed.Reason, "after binding") {
				t.Fatalf("launch proceeded after revision changed: %+v", record)
			}
		})
	}
}

func TestLaunchRefusesUnsafeInputBeforeCreatingRecord(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.research, "cohorts", prepared)
	original := filepath.Join(dir, home.StanceFile)
	target := filepath.Join(dir, "linked-stance")
	if err := os.Rename(original, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, original); err != nil {
		t.Fatal(err)
	}
	if _, err := r.service.Launch(context.Background(), prepared, Choices{}); !errors.Is(err, home.ErrRefused) {
		t.Fatalf("unsafe input was not refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, home.LaunchFile)); !os.IsNotExist(err) || len(r.codex.created) != 0 {
		t.Fatalf("unsafe input resulted in a launch: record stat error=%v", err)
	}
}

func TestBoundRetryRefusesMissingOrChangedRevision(t *testing.T) {
	for _, name := range []string{"missing", "changed", "matching"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.reader.states[prepared] = home.StateUnknown
			r.reader.sessions[prepared] = "sess-1"
			dir := filepath.Join(r.research, "cohorts", prepared)
			inputs, err := readLaunchInputs(dir)
			if err != nil {
				t.Fatal(err)
			}
			record := &home.LaunchRecord{Schema: home.LaunchSchema, CommissionID: prepared, LaunchedBy: "desk",
				IdempotencyKey: prepared + boundLaunchKeySuffix, InputRevision: inputs.revision,
				WebConsoleSessionID: "sess-1", ThreadID: "thread-1",
				Failed: &home.LaunchFailure{Step: StepGoalSent, Reason: "temporary timeout"}}
			switch name {
			case "missing":
				record.InputRevision = ""
			case "changed":
				if err := os.WriteFile(filepath.Join(dir, home.KernelFile), []byte("Replaced objective"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.writer.WriteLaunch(prepared, record); err != nil {
				t.Fatal(err)
			}
			r.codex.goals = nil
			r.codex.screen = idle("• ready")
			_, err = r.service.Control(context.Background(), prepared, ActRetryGoal, "")
			if name == "matching" {
				if err != nil || len(r.codex.typed()) == 0 || r.launchFile(t, prepared).Failed != nil {
					t.Fatalf("matching revision did not recover: %v", err)
				}
			} else if !errors.Is(err, home.ErrRefused) || len(r.codex.typed()) != 0 || r.launchFile(t, prepared).Failed == nil {
				t.Fatalf("invalid revision did not fail closed: %v", err)
			}
		})
	}
}

type mutatingStanceTerminal struct {
	Terminal
	kernelPath string
}

func (t mutatingStanceTerminal) Type(ctx context.Context, id, text string, paste bool) error {
	if err := t.Terminal.Type(ctx, id, text, paste); err != nil {
		return err
	}
	if paste {
		return os.WriteFile(t.kernelPath, []byte("Changed after stance"), 0o600)
	}
	return nil
}

func TestBoundLaunchRechecksBeforeTypingGoal(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.research, "cohorts", prepared)
	r.service.Launcher.Terminal = mutatingStanceTerminal{r.codex, filepath.Join(dir, home.KernelFile)}
	if _, err := r.service.Launch(context.Background(), prepared, Choices{}); err != nil {
		t.Fatal(err)
	}
	r.wait(t, prepared)
	record := r.launchFile(t, prepared)
	if record.Authority == nil || record.Failed == nil || record.Failed.Step != StepGoalSent ||
		!strings.Contains(record.Failed.Reason, "changed after binding") || !hasLaunchStep(record.Steps, StepReadySeen) {
		t.Fatalf("launch failed to retain the guarded boundary: %+v", record)
	}
	for _, input := range r.codex.typed() {
		if strings.HasPrefix(input, "type:/goal ") {
			t.Fatalf("goal typed after input revision changed: %q", input)
		}
	}
}

func TestLaunchRevisionBindsOptionalPacketBytes(t *testing.T) {
	r := newRig(t)
	dir := filepath.Join(r.research, "cohorts", prepared)
	before, err := readLaunchInputs(dir)
	if err != nil || before.packet != nil {
		t.Fatalf("expected historical packet without PACKET.json: %v", err)
	}
	path := filepath.Join(dir, home.PacketFile)
	packet := `{"schema":"research-desk.packet/v1","commission_id":"` + prepared + `","spec":{}}`
	if err := os.WriteFile(path, []byte(packet), 0o600); err != nil {
		t.Fatal(err)
	}
	captured, err := readLaunchInputs(dir)
	if err != nil || captured.packet == nil || captured.revision == before.revision {
		t.Fatalf("did not bind optional packet: %v", err)
	}
	same, err := readLaunchInputs(dir)
	if err != nil || same.revision != captured.revision {
		t.Fatalf("binding is not deterministic: %v", err)
	}
	if err := os.WriteFile(path, []byte(packet+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := captured.verify(); !errors.Is(err, home.ErrRefused) {
		t.Fatalf("packet bytes changed without invalidating revision: %v", err)
	}
}
