package main

import (
	"context"
	"slices"
	"testing"

	"connectrpc.com/connect"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	activityconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity/activity_v1connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
)

type computersServer struct {
	computersconnect.UnimplementedComputersServiceHandler
	updates []*computersv1.UpdateComputerRequest
}

func (s *computersServer) UpdateComputer(_ context.Context, r *connect.Request[computersv1.UpdateComputerRequest]) (*connect.Response[computersv1.UpdateComputerResponse], error) {
	s.updates = append(s.updates, r.Msg)
	return connect.NewResponse(&computersv1.UpdateComputerResponse{Computer: &computersv1.Computer{Id: r.Msg.GetId(), Name: "Attic",
		Preferences: &computersv1.Preferences{NeverSuggest: r.Msg.GetNeverSuggest(), AgentsAllowed: r.Msg.GetAgentsAllowed()}}}), nil
}

func TestAComputerIsMarkedAndToldToStay(t *testing.T) {
	server := &computersServer{}
	c := serve(computersconnect.NewComputersServiceHandler(server))(t)
	c.says([]string{"computers", "mark", "node:attic", "--never-suggest", "on", "--agents", "off"}, "never suggest on", "agents may use it off")
	c.refuses("computers", "mark", "node:attic")
	c.refuses("computers", "mark", "node:attic", "--agents", "perhaps")
	c.says([]string{"computers", "remove", "node:attic", "--after-tasks"}, "once its running tasks are done", "computers stay node:attic")
	c.says([]string{"computers", "stay", "node:attic"}, "It stays.")
	if len(server.updates) != 3 {
		t.Fatalf("asked %v", server.updates)
	}
	marked := server.updates[0]
	if !marked.GetNeverSuggest() || marked.AgentsAllowed == nil || marked.GetAgentsAllowed() || marked.NeverRunTasks != nil {
		t.Fatalf("marked %v", marked)
	}
	if !server.updates[1].GetRemoveAfterTasks() || server.updates[2].RemoveAfterTasks == nil || server.updates[2].GetRemoveAfterTasks() {
		t.Fatalf("asked %v", server.updates[1:])
	}
}

type pairingServer struct {
	pairingconnect.UnimplementedPairingServiceHandler
	answers []*pairingv1.ApprovePairingRequest
}

func (s *pairingServer) IssuePairingCode(_ context.Context, r *connect.Request[pairingv1.IssuePairingCodeRequest]) (*connect.Response[pairingv1.IssuePairingCodeResponse], error) {
	if !r.Msg.GetShort() {
		return nil, connect.NewError(connect.CodeInvalidArgument, nil)
	}
	return connect.NewResponse(&pairingv1.IssuePairingCodeResponse{Code: "K7QM2X"}), nil
}

func (s *pairingServer) ListPairingRequests(context.Context, *connect.Request[pairingv1.ListPairingRequestsRequest]) (*connect.Response[pairingv1.ListPairingRequestsResponse], error) {
	return connect.NewResponse(&pairingv1.ListPairingRequestsResponse{
		Requests: []*pairingv1.PairingRequest{
			{Id: "new", Name: "Loft", ConfirmationWords: []string{"owl", "fern", "brick"}},
			{Id: "back", Name: "Attic", ConfirmationWords: []string{"a", "b", "c"}, LooksLikeNodeId: "n1", LooksLikeNodeName: "Attic"},
		},
		Presets: []*pairingv1.PermissionPreset{{Name: "read-only", Scopes: []string{"look"}}, {Name: "full-control", Scopes: []string{"all"}}},
	}), nil
}

func (s *pairingServer) ApprovePairing(_ context.Context, r *connect.Request[pairingv1.ApprovePairingRequest]) (*connect.Response[pairingv1.ApprovePairingResponse], error) {
	s.answers = append(s.answers, r.Msg)
	return connect.NewResponse(&pairingv1.ApprovePairingResponse{NodeId: "n2"}), nil
}

func TestAComputerYouHaveIsConnectedAfterItsWordsAreCompared(t *testing.T) {
	server := &pairingServer{}
	c := serve(pairingconnect.NewPairingServiceHandler(server))(t)
	c.says([]string{"computers", "connect"}, "K7QM2X", "computers waiting")
	c.says([]string{"computers", "waiting"}, "owl fern brick", "looks like Attic")
	c.refuses("computers", "approve", "new")
	c.refuses("computers", "approve", "gone", "--word", "owl")
	c.refuses("computers", "approve", "back", "--word", "a", "--word", "b", "--word", "c")
	c.says([]string{"computers", "approve", "new", "--word", "owl", "--word", "fern", "--word", "brick"}, "node:n2")
	c.says([]string{"computers", "approve", "back", "--same-as-before", "--only-look", "--word", "a", "--word", "b", "--word", "c"}, "node:n2")
	c.says([]string{"computers", "refuse", "new"}, "Nothing was added.")
	if len(server.answers) != 3 {
		t.Fatalf("answered %v", server.answers)
	}
	first, again, no := server.answers[0], server.answers[1], server.answers[2]
	if !first.GetApprove() || !slices.Equal(first.GetScopes(), []string{"all"}) || len(first.GetConfirmationWords()) != 3 || first.GetSameComputerAsNodeId() != "" {
		t.Fatalf("approved %v", first)
	}
	if !slices.Equal(again.GetScopes(), []string{"look"}) || again.GetSameComputerAsNodeId() != "n1" {
		t.Fatalf("approved %v", again)
	}
	if no.GetApprove() || no.GetRequestId() != "new" || len(no.GetScopes()) != 0 {
		t.Fatalf("refused %v", no)
	}
}

type noticesServer struct {
	activityconnect.UnimplementedActivityServiceHandler
	now activityv1.Notices
}

func (s *noticesServer) GetNotices(context.Context, *connect.Request[activityv1.GetNoticesRequest]) (*connect.Response[activityv1.GetNoticesResponse], error) {
	return connect.NewResponse(&activityv1.GetNoticesResponse{Notices: &activityv1.Notices{NeedsYou: true, RentalEnded: true, Destination: "your phone"}}), nil
}

func (s *noticesServer) SetNotices(_ context.Context, r *connect.Request[activityv1.SetNoticesRequest]) (*connect.Response[activityv1.SetNoticesResponse], error) {
	n := r.Msg.GetNotices()
	s.now.NeedsYou, s.now.RentalEnded, s.now.Savings = n.GetNeedsYou(), n.GetRentalEnded(), n.GetSavings()
	return connect.NewResponse(&activityv1.SetNoticesResponse{Notices: n}), nil
}

func TestAPhoneNoticeIsChosenAndTheOthersStay(t *testing.T) {
	server := &noticesServer{}
	c := serve(activityconnect.NewActivityServiceHandler(server))(t)
	c.says([]string{"notices"}, "Something needs you: on", "A way to save: off", "Sent to your phone")
	c.says([]string{"set-notices", "--rental-ended", "off"}, "A rental ended: off")
	c.refuses("set-notices")
	if !server.now.NeedsYou || server.now.RentalEnded || server.now.Savings {
		t.Fatalf("chose %v %v %v", server.now.NeedsYou, server.now.RentalEnded, server.now.Savings)
	}
}
