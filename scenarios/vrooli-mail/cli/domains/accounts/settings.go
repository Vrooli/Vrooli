package accounts

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
)

func (h *handlers) getAccessSettings(ctx cliapp.OperationContext) (*pb.AccessSettings, error) {
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := client.GetAccessSettings(context.Background(), applyLocalOwnerToken(connect.NewRequest(&pb.GetAccessSettingsRequest{}), token))
	if err != nil {
		return nil, cliapp.WrapAPIError("get access settings", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("settings unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) accessSettingsReport(_ cliapp.OperationContext, p *pb.AccessSettings) cliapp.ListReport {
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("Revision %d", p.Revision)}, ResultsHeading: "Agent access", Results: []string{fmt.Sprintf("Read: %t (until %s)", p.AllowOwnerAgentsRead, deadlineLabel(p.ReadExpiresAtUnix)), fmt.Sprintf("Draft: %t (until %s)", p.AllowOwnerAgentsDraft, deadlineLabel(p.DraftExpiresAtUnix)), fmt.Sprintf("Read verification codes: %t (until %s)", p.AllowOwnerAgentsReadCodes, deadlineLabel(p.ReadCodesExpiresAtUnix))}}
}

// deadlineLabel renders a Unix-second deadline, treating 0 as unbounded.
func deadlineLabel(unix int64) string {
	if unix == 0 {
		return "no time bound"
	}
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

// optionalUnixFlag parses an optional Unix-seconds flag. An empty value means
// the deadline is unchanged; a "0" clears it. A future or past value moves the
// deadline. It rejects non-numeric input rather than silently dropping it.
func optionalUnixFlag(raw string) (*int64, error) {
	if raw == "" {
		return nil, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return nil, fmt.Errorf("deadline must be a non-negative whole number of Unix seconds")
	}
	return &value, nil
}
func (h *handlers) updateAccessSettings(ctx cliapp.OperationContext) (*pb.AccessSettings, error) {
	rev, err := strconv.ParseInt(ctx.Flag("revision"), 10, 64)
	if err != nil || rev < 1 {
		return nil, fmt.Errorf("revision must be a positive integer")
	}
	read, draft, readCodes := ctx.Flag("read"), ctx.Flag("draft"), ctx.Flag("read-codes")
	if (read != "true" && read != "false") || (draft != "true" && draft != "false") || (readCodes != "true" && readCodes != "false") {
		return nil, fmt.Errorf("read, draft, and read-codes must each be true or false")
	}
	readExpires, err := optionalUnixFlag(ctx.Flag("read-expires-at"))
	if err != nil {
		return nil, err
	}
	draftExpires, err := optionalUnixFlag(ctx.Flag("draft-expires-at"))
	if err != nil {
		return nil, err
	}
	readCodesExpires, err := optionalUnixFlag(ctx.Flag("read-codes-expires-at"))
	if err != nil {
		return nil, err
	}
	client, token, err := h.clientFor(ctx)
	if err != nil {
		return nil, err
	}
	req := connect.NewRequest(&pb.UpdateAccessSettingsRequest{ExpectedRevision: rev, AllowOwnerAgentsRead: read == "true", AllowOwnerAgentsDraft: draft == "true", AllowOwnerAgentsReadCodes: readCodes == "true"})
	if readExpires != nil {
		req.Msg.ReadExpiresAtUnix = readExpires
	}
	if draftExpires != nil {
		req.Msg.DraftExpiresAtUnix = draftExpires
	}
	if readCodesExpires != nil {
		req.Msg.ReadCodesExpiresAtUnix = readCodesExpires
	}
	resp, err := client.UpdateAccessSettings(context.Background(), applyLocalOwnerToken(req, token))
	if err != nil {
		return nil, cliapp.WrapAPIError("update access settings", err, nil)
	}
	if resp == nil || resp.Msg == nil {
		return nil, fmt.Errorf("settings unavailable")
	}
	return resp.Msg, nil
}
func (*handlers) updateAccessSettingsReport(_ cliapp.OperationContext, p *pb.AccessSettings) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Updated agent access: read %t until %s, draft %t until %s, read-codes %t until %s (revision %d).", p.AllowOwnerAgentsRead, deadlineLabel(p.ReadExpiresAtUnix), p.AllowOwnerAgentsDraft, deadlineLabel(p.DraftExpiresAtUnix), p.AllowOwnerAgentsReadCodes, deadlineLabel(p.ReadCodesExpiresAtUnix), p.Revision)}}
}
