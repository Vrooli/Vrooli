// Package access limits what the first computer may do on this one, and asks other
// computers to lift their own limit.
package access

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"vrooli-bridge/cli/internal/session"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/platform-go/nodestate"

	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
	"google.golang.org/protobuf/proto"
)

type handlers struct {
	client accessconnect.AccessServiceClient
}

// Register builds the access command group from the manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := session.NewConnectHTTPClient(core)
	h := &handlers{client: accessconnect.NewAccessServiceClient(httpClient, baseURL)}
	group, err := cliapp.LoadFromManifest(manifest, "access", map[string]func(cliapp.RunContext) error{
		"AccessService.AskForMore":        h.ask,
		"AccessService.GetAsk":            h.show,
		"AccessService.ListAsks":          h.list,
		"AccessService.ListReceivedAsks":  h.received,
		"AccessService.AnswerReceivedAsk": h.answer,
		"AccessService.SetLimit":          h.limit,
	})
	if err != nil {
		return cliapp.SubcommandGroup{}, fmt.Errorf("access: load from manifest: %w", err)
	}
	return group, nil
}

func (h *handlers) ask(ctx cliapp.RunContext) error {
	who := ctx.Flag("as")
	if who == "" {
		who = "Somebody at a terminal"
	}
	resp, err := h.client.AskForMore(context.Background(), connect.NewRequest(&accessv1.AskForMoreRequest{
		NodeId: ctx.Positional("node"), Level: ctx.Flag("level"), Reason: ctx.Flag("reason"), AskedBy: who,
	}))
	if err != nil {
		return cliapp.WrapAPIError("ask for more", err, nil)
	}
	return render(ctx, resp.Msg, "Question", resp.Msg.GetAsk())
}

func (h *handlers) show(ctx cliapp.RunContext) error {
	resp, err := h.client.GetAsk(context.Background(), connect.NewRequest(&accessv1.GetAskRequest{Id: ctx.Positional("id")}))
	if err != nil {
		return cliapp.WrapAPIError("read the question", err, nil)
	}
	return render(ctx, resp.Msg, "Question", resp.Msg.GetAsk())
}

func (h *handlers) list(ctx cliapp.RunContext) error {
	resp, err := h.client.ListAsks(context.Background(), connect.NewRequest(&accessv1.ListAsksRequest{NodeId: ctx.Flag("node")}))
	if err != nil {
		return cliapp.WrapAPIError("list the questions", err, nil)
	}
	return render(ctx, resp.Msg, "Asked from here", resp.Msg.GetAsks()...)
}

func (h *handlers) received(ctx cliapp.RunContext) error {
	resp, err := h.client.ListReceivedAsks(context.Background(), connect.NewRequest(&accessv1.ListReceivedAsksRequest{}))
	if err != nil {
		return cliapp.WrapAPIError("list what others ask", err, nil)
	}
	return render(ctx, resp.Msg, "Asked of this computer", resp.Msg.GetAsks()...)
}

func (h *handlers) answer(ctx cliapp.RunContext) error {
	if ctx.BoolFlag("yes") == ctx.BoolFlag("no") {
		return errors.New("say either --yes or --no")
	}
	resp, err := h.client.AnswerReceivedAsk(context.Background(), connect.NewRequest(&accessv1.AnswerReceivedAskRequest{Id: ctx.Positional("id"), Allow: ctx.BoolFlag("yes")}))
	if err != nil {
		return cliapp.WrapAPIError("answer", err, nil)
	}
	return render(ctx, resp.Msg, "Answered", resp.Msg.GetAsk())
}

func (h *handlers) limit(ctx cliapp.RunContext) error {
	resp, err := h.client.SetLimit(context.Background(), connect.NewRequest(&accessv1.SetLimitRequest{Level: ctx.Positional("level")}))
	if err != nil {
		return cliapp.WrapAPIError("set the limit", err, nil)
	}
	return cliapp.RenderProtoMutation(ctx, resp.Msg, cliapp.MutationReport{Result: []string{allows(resp.Msg.GetAllowedLevel())}})
}

// allows says what a level leaves to the first computer.
func allows(level string) string {
	switch level {
	case nodestate.LevelFull:
		return "The first computer has full control of this one."
	case nodestate.LevelOperate:
		return "The first computer may look and run jobs here, and nothing else. What was already handed over still arrives."
	}
	return "The first computer may only look here. What was already handed over still arrives."
}

func render(ctx cliapp.RunContext, payload proto.Message, heading string, asks ...*accessv1.Ask) error {
	results := make([]string, 0, len(asks))
	for _, ask := range asks {
		results = append(results, line(ask))
	}
	report := cliapp.ListReport{Summary: []string{fmt.Sprintf("%d question(s).", len(asks))}, ResultsHeading: heading, Results: results}
	if received, ok := payload.(*accessv1.ListReceivedAsksResponse); ok {
		report.Summary = append(report.Summary, limits(received))
	}
	return cliapp.RenderProtoList(ctx, payload, report)
}

func limits(received *accessv1.ListReceivedAsksResponse) string {
	switch {
	case !received.GetJoined():
		return "This computer joined no other one."
	case received.GetLimitUnreadable():
		return "The limit of this computer cannot be read, so the first computer may only look. Set it again."
	case received.GetLimitSetBy() != "":
		return allows(received.GetAllowedLevel()) + " Set by " + received.GetLimitSetBy() + "."
	}
	return allows(received.GetAllowedLevel())
}

var states = map[accessv1.AskState]string{
	accessv1.AskState_ASK_STATE_WAITING: "waiting", accessv1.AskState_ASK_STATE_ALLOWED: "allowed",
	accessv1.AskState_ASK_STATE_REFUSED: "refused", accessv1.AskState_ASK_STATE_EXPIRED: "nobody answered in time",
}

func line(ask *accessv1.Ask) string {
	state := states[ask.GetState()]
	switch {
	case ask.GetAnsweredBy() != "":
		state += " by " + ask.GetAnsweredBy()
	case ask.GetState() == accessv1.AskState_ASK_STATE_WAITING && !ask.GetDelivered():
		state = "not there yet"
	}
	return strings.Join([]string{ask.GetId(), ask.GetNodeId(), ask.GetLevel(), state, ask.GetAskedBy() + ": " + ask.GetReason()}, " · ")
}
