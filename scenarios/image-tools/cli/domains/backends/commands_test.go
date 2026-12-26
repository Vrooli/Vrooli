package backends

import (
	"net/http"
	"testing"

	m "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	api "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models/models_v1connect"

	"image-tools/cli/internal/testutil/clitest"
)

func TestBackendDoctorAndEnsure(t *testing.T) {
	clitest.RPC(t, Register, "doctor", api.ModelsServiceDoctorBackendsProcedure, &m.DoctorBackendsRequest{}, &m.DoctorBackendsResponse{Ok: true}, "doctor passed", "no registered backends")
	mux := http.NewServeMux()
	clitest.Unary(t, mux, api.ModelsServiceDoctorBackendsProcedure, &m.DoctorBackendsRequest{}, &m.DoctorBackendsResponse{Backends: []*m.BackendStatus{
		{Name: "local", Remediation: "install", GpuCapable: true}, {Name: "remote", Cloud: true}, {Name: "ready", Standalone: true, Available: true},
	}})
	clitest.Check(t, Register, mux, "doctor", "doctor failed", "1 backend provisioning", "remediation: install", "local-comfyui", "byok-cloud", "gpu-capable", "cpu-only")
	clitest.RPC(t, Register, "ensure backend --dry-run", api.ModelsServiceEnsureBackendProcedure, &m.EnsureBackendRequest{Tool: "backend", DryRun: true}, &m.EnsureBackendResponse{Tool: "backend", State: "plan", Detail: "review"}, "plan", "review")
	clitest.RPC(t, Register, "ensure backend", api.ModelsServiceEnsureBackendProcedure, &m.EnsureBackendRequest{Tool: "backend"}, &m.EnsureBackendResponse{Tool: "backend", JobId: "j"}, "jobs wait j")
	clitest.RPC(t, Register, "ensure manual", api.ModelsServiceEnsureBackendProcedure, &m.EnsureBackendRequest{Tool: "manual"}, &m.EnsureBackendResponse{Tool: "manual", Manual: true, Detail: "guide"}, "manual install", "guide")
	clitest.RPC(t, Register, "ensure ready", api.ModelsServiceEnsureBackendProcedure, &m.EnsureBackendRequest{Tool: "ready"}, &m.EnsureBackendResponse{Tool: "ready", AlreadyInstalled: true}, "already installed")
}
