package artifacts

import (
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"

	"github.com/vrooli/cli-core/cliapp"
)

const authHint = "set a token via `configure token` or $VROOLI_BRIDGE_API_TOKEN if unauthenticated"

// pollEvery is how often a waiting command reads the transfer.
var pollEvery = 2 * time.Second

func (h *handlers) sendFolder(ctx cliapp.RunContext) error {
	here, err := filepath.Abs(ctx.Positional("folder"))
	if err != nil {
		return err
	}
	resp, err := h.client.SendFolder(context.Background(), connect.NewRequest(&artifactsv1.SendFolderRequest{
		IdempotencyKey: keyOf(ctx), NodeId: ctx.Positional("node-id"), HerePath: here, TherePath: ctx.Positional("there"), IfThere: ctx.Flag("if-there"),
	}))
	return h.started(ctx, "send folder", resp, err)
}

func (h *handlers) returnFolder(ctx cliapp.RunContext) error {
	here, err := filepath.Abs(ctx.Positional("folder"))
	if err != nil {
		return err
	}
	leave, expect, err := returnTerms(ctx)
	if err != nil {
		return err
	}
	resp, err := h.client.ReturnFolder(context.Background(), connect.NewRequest(&artifactsv1.ReturnFolderRequest{
		IdempotencyKey: keyOf(ctx), NodeId: ctx.Positional("node-id"), HerePath: here, TherePath: ctx.Positional("there"), IfThere: ctx.Flag("if-there"),
		LeaveAt: leave, StandbyNodeId: ctx.Flag("standby"), ExpectBytes: expect, LeaveOutHome: ctx.BoolFlag("leave-out-home"),
	}))
	return h.started(ctx, "return folder", resp, err)
}

func (h *handlers) changeReturn(ctx cliapp.RunContext) error {
	leave, expect, err := returnTerms(ctx)
	if err != nil {
		return err
	}
	resp, err := h.client.ChangeFolderReturn(context.Background(), connect.NewRequest(&artifactsv1.ChangeFolderReturnRequest{
		Id: ctx.Positional("id"), LeaveAt: leave, StandbyNodeId: ctx.Flag("standby"), ExpectBytes: expect,
	}))
	return changedFolder(ctx, "change return", resp, err)
}

func (h *handlers) startReturn(ctx cliapp.RunContext) error {
	resp, err := h.client.StartFolderReturn(context.Background(), byID(ctx))
	return changedFolder(ctx, "start return", resp, err)
}

func (h *handlers) cancelFolder(ctx cliapp.RunContext) error {
	resp, err := h.client.CancelFolderTransfer(context.Background(), byID(ctx))
	return changedFolder(ctx, "cancel folder", resp, err)
}

func (h *handlers) removeFolder(ctx cliapp.RunContext) error {
	resp, err := h.client.RemoveSentFolder(context.Background(), byID(ctx))
	return changedFolder(ctx, "remove folder", resp, err)
}

func (h *handlers) getFolder(ctx cliapp.RunContext) error {
	resp, err := h.client.GetFolderTransfer(context.Background(), byID(ctx))
	if err != nil {
		return cliapp.WrapAPIErrorWithAuthHint("get folder", authHint, err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{ResultsHeading: "Folder", Results: []string{formatFolder(resp.Msg.Transfer)}})
}

func (h *handlers) listFolders(ctx cliapp.RunContext) error {
	resp, err := h.client.ListFolderTransfers(context.Background(), connect.NewRequest(&artifactsv1.ListFolderTransfersRequest{
		NodeId: ctx.Flag("node"), Unfinished: ctx.BoolFlag("unfinished"), Limit: int32(parseInt(ctx.Flag("limit"))),
	}))
	if err != nil {
		return cliapp.WrapAPIErrorWithAuthHint("list folders", authHint, err, nil)
	}
	var lines []string
	for _, t := range resp.Msg.Transfers {
		lines = append(lines, formatFolder(t))
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d folder transfer(s).", len(lines))}, ResultsHeading: "Folders", Results: lines,
	})
}

func (h *handlers) checkFolder(ctx cliapp.RunContext) error {
	bytes, err := strconv.ParseInt(ctx.Positional("bytes"), 10, 64)
	if err != nil {
		return fmt.Errorf("bytes must be a whole number: %w", err)
	}
	here, err := filepath.Abs(ctx.Positional("folder"))
	if err != nil {
		return err
	}
	resp, err := h.client.CheckFolderPlaces(context.Background(), connect.NewRequest(&artifactsv1.CheckFolderPlacesRequest{
		Bytes: bytes, HerePath: here, StandbyNodeId: ctx.Flag("standby"),
	}))
	if err != nil {
		return cliapp.WrapAPIErrorWithAuthHint("check folder", authHint, err, nil)
	}
	var lines []string
	for _, p := range resp.Msg.Places {
		line := fmt.Sprintf("%s %s: ", p.Kind, p.Name)
		if p.Usable {
			line += "yes"
		} else {
			line += "no, " + p.Reason
		}
		if p.ReasonDetail != "" {
			line += ". " + p.ReasonDetail
		} else if p.NeedsBytes > 0 {
			line += fmt.Sprintf(" (needs %d bytes, has %d)", p.NeedsBytes, p.HasBytes)
		}
		lines = append(lines, line)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{ResultsHeading: "Places", Results: lines})
}

func returnTerms(ctx cliapp.RunContext) (leave *timestamppb.Timestamp, expect int64, err error) {
	if text := ctx.Flag("leave-at"); text != "" {
		at, err := time.Parse(time.RFC3339, text)
		if err != nil {
			return nil, 0, fmt.Errorf("--leave-at must look like 2026-12-25T18:00:00Z: %w", err)
		}
		leave = timestamppb.New(at)
	}
	if text := ctx.Flag("expect-bytes"); text != "" {
		if expect, err = strconv.ParseInt(text, 10, 64); err != nil {
			return nil, 0, fmt.Errorf("--expect-bytes must be a whole number: %w", err)
		}
	}
	return leave, expect, nil
}

func byID(ctx cliapp.RunContext) *connect.Request[artifactsv1.FolderTransferRequest] {
	return connect.NewRequest(&artifactsv1.FolderTransferRequest{Id: ctx.Positional("id")})
}

// keyOf makes a key when none is given: typing a command twice means two wishes.
func keyOf(ctx cliapp.RunContext) string {
	if key := strings.TrimSpace(ctx.Flag("key")); key != "" {
		return key
	}
	return "cli-" + rand.Text()
}

func (h *handlers) started(ctx cliapp.RunContext, what string, resp *connect.Response[artifactsv1.FolderTransferResponse], err error) error {
	for err == nil && ctx.BoolFlag("wait") && moving(resp.Msg.Transfer) {
		time.Sleep(pollEvery)
		resp, err = h.client.GetFolderTransfer(context.Background(), connect.NewRequest(&artifactsv1.FolderTransferRequest{Id: resp.Msg.Transfer.GetId()}))
	}
	if err == nil && resp.Msg.Transfer.GetState() == artifactsv1.FolderState_FOLDER_STATE_FAILED {
		return fmt.Errorf("%s: %s", what, formatFolder(resp.Msg.Transfer))
	}
	return changedFolder(ctx, what, resp, err)
}

func moving(t *artifactsv1.FolderTransfer) bool {
	switch t.GetState() {
	case artifactsv1.FolderState_FOLDER_STATE_SENT, artifactsv1.FolderState_FOLDER_STATE_HOME, artifactsv1.FolderState_FOLDER_STATE_FAILED:
		return false
	}
	return true
}

func changedFolder(ctx cliapp.RunContext, what string, resp *connect.Response[artifactsv1.FolderTransferResponse], err error) error {
	if err != nil {
		return cliapp.WrapAPIErrorWithAuthHint(what, authHint, err, nil)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{formatFolder(resp.Msg.Transfer)},
		NextCommand: []string{fmt.Sprintf("`artifacts get-folder %s` shows how far it is", resp.Msg.Transfer.GetId())},
	})
}

func formatFolder(t *artifactsv1.FolderTransfer) string {
	state := strings.ToLower(strings.TrimPrefix(t.GetState().String(), "FOLDER_STATE_"))
	line := fmt.Sprintf("%s  %s", t.GetId(), state)
	if t.GetPlaceName() != "" {
		line += " at " + t.GetPlaceName()
	}
	if t.GetReason() != "" {
		line += ", " + t.GetReason()
		if t.GetReasonDetail() != "" {
			line += " (" + t.GetReasonDetail() + ")"
		}
	}
	line += fmt.Sprintf("  here %s, there %s, %d files, %d of %d bytes", t.GetHerePath(), t.GetTherePath(), t.GetFiles(), t.GetDoneBytes(), t.GetBytes())
	if n := t.GetLeftOutCount(); n > 0 {
		line += fmt.Sprintf(" (%d links out of the folder or special files left out)", n)
	}
	return line
}
