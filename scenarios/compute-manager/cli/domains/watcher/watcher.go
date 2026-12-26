// Package watcher is the command line view of the computer that ends rentals
// on time while this one is off.
package watcher

import (
	"compute-manager/cli/domains/proof"

	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
	watchconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch/watch_v1connect"
)

type handlers struct {
	client watchconnect.WatchServiceClient
}

// Register builds the watcher command group from the manifest.
func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	httpClient, baseURL := proof.NewConnectHTTPClient(core)
	h := &handlers{client: watchconnect.NewWatchServiceClient(httpClient, baseURL)}
	report := func(_ cliapp.OperationContext, r *watchv1.ChooseWatcherResponse) cliapp.MutationReport {
		return cliapp.MutationReport{Result: lines(r.GetWatcher())}
	}
	return cliapp.LoadFromManifestPrimitives(manifest, "watcher", map[string]cliapp.PrimitiveHandler{
		"WatchService.GetWatcher": cliapp.ProtoOperational(h.status, func(_ cliapp.OperationContext, r *watchv1.GetWatcherResponse) cliapp.OperationalReport {
			return cliapp.OperationalReport{Status: lines(r.GetWatcher())}
		}),
		"WatchService.ListCandidates": cliapp.ProtoList(h.candidates, candidatesReport),
		"WatchService.ChooseWatcher":  cliapp.ProtoMutation(h.choose, report),
		"remove":                      cliapp.ProtoMutation(h.remove, report),
	})
}

func (h *handlers) status(cliapp.OperationContext) (*watchv1.GetWatcherResponse, error) {
	response, err := h.client.GetWatcher(context.Background(), connect.NewRequest(&watchv1.GetWatcherRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("read the watcher", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) candidates(cliapp.OperationContext) (*watchv1.ListCandidatesResponse, error) {
	response, err := h.client.ListCandidates(context.Background(), connect.NewRequest(&watchv1.ListCandidatesRequest{}))
	if err != nil {
		return nil, cliapp.WrapAPIError("list where the watcher could live", err, nil)
	}
	return response.Msg, nil
}

func (h *handlers) choose(ctx cliapp.OperationContext) (*watchv1.ChooseWatcherResponse, error) {
	return h.set(ctx.Positional("computer-id"), "choose the watcher")
}

// remove chooses nobody.
func (h *handlers) remove(cliapp.OperationContext) (*watchv1.ChooseWatcherResponse, error) {
	return h.set("", "remove the watcher")
}

func (h *handlers) set(computerID, doing string) (*watchv1.ChooseWatcherResponse, error) {
	response, err := h.client.ChooseWatcher(context.Background(), connect.NewRequest(&watchv1.ChooseWatcherRequest{ComputerId: computerID}))
	if err != nil {
		return nil, cliapp.WrapAPIError(doing, err, nil)
	}
	return response.Msg, nil
}

var states = map[watchv1.WatchState]string{
	watchv1.WatchState_WATCH_STATE_NONE:        "Nothing keeps watch. Rentals end on time only while this computer is on.",
	watchv1.WatchState_WATCH_STATE_INSTALLING:  "is being set up",
	watchv1.WatchState_WATCH_STATE_WATCHING:    "keeps watch",
	watchv1.WatchState_WATCH_STATE_QUIET:       "doesn't keep watch",
	watchv1.WatchState_WATCH_STATE_CLOCK_WRONG: "can't be trusted with end times, because a clock is wrong",
	watchv1.WatchState_WATCH_STATE_KEY_REFUSED: "can't end every rental, because a key doesn't work there",
}

func lines(w *watchv1.Watcher) []string {
	out := []string{strings.TrimSpace(w.GetComputerName() + " " + states[w.GetState()])}
	if w.GetReason() != "" {
		out = append(out, w.GetReason())
	}
	if w.GetLastHeardAt() != nil {
		out = append(out, fmt.Sprintf("Last heard %s. It holds list %d of %d.", w.GetLastHeardAt().AsTime().Local().Format("2 Jan 15:04"), w.GetConfirmedVersion(), w.GetSentVersion()))
	}
	for _, key := range w.GetKeys() {
		out = append(out, keyLine(key))
	}
	if next := w.GetNext(); next != nil {
		out = append(out, strings.TrimSpace("Next: "+next.GetComputerName()+" "+states[next.GetState()]+" "+next.GetReason()))
	}
	for _, old := range w.GetLeaving() {
		out = append(out, strings.TrimSpace("Being removed: "+old.GetComputerName()+" "+old.GetReason()))
	}
	return out
}

func keyLine(key *watchv1.ProviderKey) string {
	if key.GetScope() == "provider_ends_it" {
		return key.GetProviderName() + " ends rentals itself."
	}
	if !key.GetReady() {
		return strings.TrimSuffix(key.GetProviderName()+" key not ready: "+key.GetReason(), ": ")
	}
	return key.GetProviderName() + " key works (" + strings.ReplaceAll(key.GetScope(), "_", " ") + ")."
}

func candidatesReport(_ cliapp.OperationContext, response *watchv1.ListCandidatesResponse) cliapp.ListReport {
	results := []string{}
	usable := 0
	for _, c := range response.GetCandidates() {
		parts := []string{c.GetComputerId(), c.GetName(), strings.ReplaceAll(c.GetKind(), "_", " ")}
		switch {
		case c.GetSuggested():
			parts = append(parts, "suggested")
		case !c.GetUsable():
			parts = append(parts, "can't: "+strings.ReplaceAll(c.GetReason(), "_", " "))
		}
		if c.GetWillStartWithoutSignIn() {
			parts = append(parts, "Vrooli will also run there when nobody is signed in, until you choose another")
		}
		if c.GetUsable() {
			usable++
		}
		results = append(results, strings.Join(parts, " · "))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d of %d computer(s) could keep watch.", usable, len(results))}, ResultsHeading: "Computers", Results: results}
}
