package backup

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	backupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/backup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/workbackup"
)

func TestCheckProceduresAreLocalOnly(t *testing.T) {
	handler := NewConnectHandler(nil)
	ctx := context.Background()
	if _, err := handler.GetWorkBackupCheck(ctx, connect.NewRequest(&backupv1.GetWorkBackupCheckRequest{Target: "other", DestinationId: "usb"})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("remote check read = %v", err)
	}
	if _, err := handler.StartWorkBackupCheck(ctx, connect.NewRequest(&backupv1.StartWorkBackupCheckRequest{
		Target: "other", DestinationId: "usb", PlanDigest: "digest", IdempotencyKey: "key",
	})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Fatalf("remote check start = %v", err)
	}
}

func TestCheckAnswersHonestlyWithoutABackend(t *testing.T) {
	ctx := context.Background()
	handler := NewConnectHandler(&workbackup.Service{})
	got, err := handler.GetWorkBackupCheck(ctx, connect.NewRequest(&backupv1.GetWorkBackupCheckRequest{DestinationId: "usb"}))
	if err != nil || got.Msg.GetAvailable() || got.Msg.GetStatus() != "unavailable" || got.Msg.GetMessage() == "" {
		t.Fatalf("no backend read = %+v, %v", got, err)
	}
	if _, err := handler.StartWorkBackupCheck(ctx, connect.NewRequest(&backupv1.StartWorkBackupCheckRequest{
		DestinationId: "usb", PlanDigest: "digest", IdempotencyKey: "key",
	})); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Fatalf("no backend start = %v", err)
	}
}
