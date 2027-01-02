package kept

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

	keptv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept"
	keptconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/kept/kept_v1connect"

	"data-backup-manager/cli/internal/asyncpoll"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/cli-core/cliapp"
)

const (
	pollEvery = 2 * time.Second
	// The server settles every copy and restore itself. This only guards
	// against one that never answers again.
	pollLimit = 12 * time.Hour
)

type handlers struct {
	client keptconnect.KeptServiceClient
	clock  schedule.Clock
}

func newHandlers(core *cliapp.ScenarioApp) *handlers {
	httpClient, baseURL := cliapp.NewConnectHTTPClient(core)
	return &handlers{client: keptconnect.NewKeptServiceClient(httpClient, baseURL), clock: schedule.System()}
}

func (h *handlers) check(ctx cliapp.RunContext) error {
	bytes, err := strconv.ParseInt(ctx.Positional("bytes"), 10, 64)
	if err != nil {
		return fmt.Errorf("bytes must be a whole number: %w", err)
	}
	resp, err := h.client.CheckKeptRoom(context.Background(), connect.NewRequest(&keptv1.CheckKeptRoomRequest{Bytes: bytes}))
	if err != nil {
		return cliapp.WrapAPIError("check room", err, nil)
	}
	line := fmt.Sprintf("There is room at %s.", resp.Msg.DestinationName)
	if !resp.Msg.Usable {
		line = fmt.Sprintf("No: %s (needs %d bytes, has %d).", resp.Msg.Reason, resp.Msg.NeedsBytes, resp.Msg.HasBytes)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{Summary: []string{line}})
}

func (h *handlers) keep(ctx cliapp.RunContext) error {
	folder, err := filepath.Abs(ctx.Positional("folder"))
	if err != nil {
		return err
	}
	var days int
	if text := ctx.Flag("days"); text != "" {
		if days, err = strconv.Atoi(text); err != nil {
			return fmt.Errorf("--days must be a whole number: %w", err)
		}
	}
	resp, err := h.client.KeepFolder(context.Background(), connect.NewRequest(&keptv1.KeepFolderRequest{
		IdempotencyKey: keyOf(ctx), Folder: folder, Name: ctx.Flag("name"), Days: int32(days),
	}))
	if err != nil {
		return cliapp.WrapAPIError("keep folder", err, nil)
	}
	if ctx.BoolFlag("wait") {
		id := resp.Msg.Copy.GetId()
		if _, err := asyncpoll.UntilTerminal(h.clock, pollEvery, pollLimit, func() (*keptv1.KeptCopy, bool, string, error) {
			next, err := h.client.GetKeptCopy(context.Background(), connect.NewRequest(&keptv1.KeptCopyRequest{Id: id}))
			if err != nil {
				return nil, false, "", err
			}
			resp = next
			state := next.Msg.Copy.GetState()
			return next.Msg.Copy, state != keptv1.KeptState_KEPT_STATE_COPYING && state != keptv1.KeptState_KEPT_STATE_CHECKING, label(state), nil
		}, "kept copy", id); err != nil {
			return cliapp.WrapAPIError("keep folder", err, nil)
		}
	}
	c := resp.Msg.Copy
	if c.GetState() == keptv1.KeptState_KEPT_STATE_FAILED {
		return fmt.Errorf("copy %s failed: %s", c.GetId(), because(c.GetReason(), c.GetReasonDetail()))
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{formatCopy(c)},
		NextCommand: []string{fmt.Sprintf("`kept get %s` shows the copy", c.GetId())},
	})
}

func (h *handlers) get(ctx cliapp.RunContext) error {
	resp, err := h.client.GetKeptCopy(context.Background(), connect.NewRequest(&keptv1.KeptCopyRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return cliapp.WrapAPIError("get kept copy", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{ResultsHeading: "Kept copy", Results: []string{formatCopy(resp.Msg.Copy)}})
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	resp, err := h.client.ListKeptCopies(context.Background(), connect.NewRequest(&keptv1.ListKeptCopiesRequest{All: ctx.BoolFlag("all")}))
	if err != nil {
		return cliapp.WrapAPIError("list kept copies", err, nil)
	}
	var lines []string
	for _, c := range resp.Msg.Copies {
		lines = append(lines, formatCopy(c))
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{
		Summary: []string{fmt.Sprintf("%d kept copies.", len(lines))}, ResultsHeading: "Kept copies", Results: lines,
		RetrievalHints: []string{"`kept restore <id> <folder>` brings one back"},
	})
}

func (h *handlers) restore(ctx cliapp.RunContext) error {
	to, err := filepath.Abs(ctx.Positional("folder"))
	if err != nil {
		return err
	}
	resp, err := h.client.RestoreKeptCopy(context.Background(), connect.NewRequest(&keptv1.RestoreKeptCopyRequest{
		IdempotencyKey: keyOf(ctx), Id: ctx.Positional("id"), To: to,
	}))
	if err != nil {
		return cliapp.WrapAPIError("restore kept copy", err, nil)
	}
	if ctx.BoolFlag("wait") {
		id := resp.Msg.Restore.GetId()
		if _, err := asyncpoll.UntilTerminal(h.clock, pollEvery, pollLimit, func() (*keptv1.KeptRestore, bool, string, error) {
			next, err := h.client.GetKeptRestore(context.Background(), connect.NewRequest(&keptv1.KeptRestoreRequest{Id: id}))
			if err != nil {
				return nil, false, "", err
			}
			resp = next
			return next.Msg.Restore, next.Msg.Restore.GetState() != keptv1.KeptRestoreState_KEPT_RESTORE_STATE_WORKING, "working", nil
		}, "restore", id); err != nil {
			return cliapp.WrapAPIError("restore kept copy", err, nil)
		}
	}
	r := resp.Msg.Restore
	if r.GetState() == keptv1.KeptRestoreState_KEPT_RESTORE_STATE_FAILED {
		return fmt.Errorf("restore %s failed: %s", r.GetId(), because(r.GetReason(), r.GetReasonDetail()))
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{
		Result:      []string{formatRestore(r)},
		NextCommand: []string{fmt.Sprintf("`kept get-restore %s` shows the restore", r.GetId())},
	})
}

func (h *handlers) getRestore(ctx cliapp.RunContext) error {
	resp, err := h.client.GetKeptRestore(context.Background(), connect.NewRequest(&keptv1.KeptRestoreRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return cliapp.WrapAPIError("get restore", err, nil)
	}
	return cliapp.RenderProtoList(ctx, resp.Msg, cliapp.ListReport{ResultsHeading: "Restore", Results: []string{formatRestore(resp.Msg.Restore)}})
}

func (h *handlers) letGo(ctx cliapp.RunContext) error {
	resp, err := h.client.LetGoKeptCopy(context.Background(), connect.NewRequest(&keptv1.KeptCopyRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return cliapp.WrapAPIError("let go of kept copy", err, nil)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{Result: []string{formatCopy(resp.Msg.Copy)}})
}

// keyOf makes a key when none is given: typing a command twice means two wishes.
func keyOf(ctx cliapp.RunContext) string {
	if key := strings.TrimSpace(ctx.Flag("key")); key != "" {
		return key
	}
	return "cli-" + rand.Text()
}

func formatCopy(c *keptv1.KeptCopy) string {
	line := fmt.Sprintf("%s  %s  %s, %d files, %d bytes", c.GetId(), c.GetName(), label(c.GetState()), c.GetFiles(), c.GetBytes())
	if c.GetDestinationName() != "" {
		line += ", at " + c.GetDestinationName()
	}
	if c.GetKeepUntil() != nil {
		line += ", until " + day(c.GetKeepUntil())
	}
	if c.GetReason() != "" {
		line += ": " + because(c.GetReason(), c.GetReasonDetail())
	}
	if n := c.GetLeftOutCount(); n > 0 {
		line += fmt.Sprintf(" (%d links out of the folder or special files left out)", n)
	}
	return line
}

func formatRestore(r *keptv1.KeptRestore) string {
	line := fmt.Sprintf("%s  %s to %s", r.GetId(), strings.ToLower(strings.TrimPrefix(r.GetState().String(), "KEPT_RESTORE_STATE_")), r.GetTo())
	if r.GetReason() != "" {
		line += ": " + because(r.GetReason(), r.GetReasonDetail())
	}
	return line
}

func because(reason, detail string) string {
	if detail == "" {
		return reason
	}
	return reason + " (" + detail + ")"
}

func label(state keptv1.KeptState) string {
	return strings.ToLower(strings.TrimPrefix(state.String(), "KEPT_STATE_"))
}

func day(t *timestamppb.Timestamp) string { return t.AsTime().Local().Format("2 Jan 2006 15:04") }
