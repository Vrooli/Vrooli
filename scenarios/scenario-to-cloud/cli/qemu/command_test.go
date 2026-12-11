package qemu

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	qemuv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/qemu"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/qemu/qemuv1connect"
	"scenario-to-cloud/cli/internal/transport"
)

type acquireCapture struct {
	qemuv1connect.UnimplementedQEMUServiceHandler
	request *qemuv1.AcquireRequest
}

func (f *acquireCapture) Acquire(_ context.Context, request *connect.Request[qemuv1.AcquireRequest]) (*connect.Response[qemuv1.InstanceReference], error) {
	f.request = request.Msg
	return connect.NewResponse(&qemuv1.InstanceReference{
		ManagerInstanceId: "synthetic-test-instance",
		Provider:          "local-qemu",
		Region:            "local",
		Size:              request.Msg.GetSize(),
		Image:             request.Msg.GetImage(),
	}), nil
}

func TestAcquireAllowsZeroSSHPortForNonSSHLifecycle(t *testing.T) {
	service := &acquireCapture{}
	path, handler := qemuv1connect.NewQEMUServiceHandler(service)
	mux := http.NewServeMux()
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	client := NewClient(transport.ForBaseURL(server.URL))

	previous := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = writer
	err = Run(client, []string{
		"acquire", "--idempotency-key", "test-only", "--region", "local",
		"--size", "headless-linux", "--profile", "headless-linux", "--image", "/tmp/test-image",
		"--lifetime-seconds", "9000", "--memory", "2048", "--cpus", "2", "--ssh-user", "vrooli", "--ssh-port", "0",
	})
	_ = writer.Close()
	os.Stdout = previous
	output, readErr := io.ReadAll(reader)
	_ = reader.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if err != nil {
		t.Fatalf("zero SSH port should be accepted: %v", err)
	}
	if service.request == nil || service.request.GetSshPort() != 0 {
		t.Fatalf("QEMU Acquire request = %+v, want ssh_port=0", service.request)
	}
	if !strings.Contains(string(output), `"manager_instance_id":"synthetic-test-instance"`) {
		t.Fatalf("CLI output did not contain the fake Connect response: %s", output)
	}
}
