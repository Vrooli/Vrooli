package artifacts

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"google.golang.org/protobuf/types/known/timestamppb"

	"vrooli-bridge/internal/artifacts"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/channelsign"
	"vrooli-bridge/internal/nodeauth"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/registry"

	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/platform-go/nodestate"
	repocontract "github.com/vrooli/repo-contract-go"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
)

// FolderRoute is where nodes move the contents of folders. It sits beneath the
// channel's own prefix, so whatever lets a node reach the channel lets it
// reach this too.
const FolderRoute = "/api/v1/channel/folders/"

// NodeKeys looks up a joined node's public key. The pairing store has them.
type NodeKeys interface {
	ActivePublicKey(ctx context.Context, nodeID string) (ed25519.PublicKey, bool, error)
}

// NewFolderService binds folder transfers to the registry, the node keys and
// the signed channel.
func NewFolderService(db artifacts.SQLExecutor, now func() time.Time, nodes registry.Service, keys NodeKeys, hub *presence.Hub, signer channelsign.Signer, dir string, logger *log.Logger) *artifacts.FolderService {
	return artifacts.NewFolderService(artifacts.FolderConfig{
		Repository: artifacts.NewSQLiteFolderRepository(db),
		Nodes:      folderNodes{nodes: nodes, keys: keys, hub: hub},
		Commander:  folderCommander{hub: hub, signer: signer},
		Dir:        dir, Protected: keyFolders(repocontract.RuntimeHomeEntries, logger), Now: now, Logger: logger,
	})
}

// keyFolders are the places on this computer that hold a person's keys. The
// repository contract says which of Vrooli's own files those are. If it can't be
// read, all of Vrooli's own folder counts as one.
func keyFolders(contract func(home string) ([]repocontract.HomeEntry, error), logger *log.Logger) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	places := []string{filepath.Join(home, ".ssh"), filepath.Join(home, ".gnupg"), nodestate.IdentityDir(home)}
	entries, err := contract(home)
	if err != nil {
		if logger != nil {
			logger.Printf("folders: which files hold keys is unknown, so nothing in Vrooli's own folder is moved: %v", err)
		}
		return append(places, nodestate.RuntimeDir(home))
	}
	for _, entry := range entries {
		if entry.Sensitive {
			places = append(places, entry.AbsPath)
		}
	}
	return places
}

type folderNodes struct {
	nodes registry.Service
	keys  NodeKeys
	hub   *presence.Hub
}

func (f folderNodes) FolderNode(ctx context.Context, id string) (artifacts.FolderNode, error) {
	n, err := f.nodes.Get(ctx, id)
	if err != nil {
		var missing registry.ErrNodeNotFound
		if errors.As(err, &missing) {
			return artifacts.FolderNode{}, artifacts.ErrNodeNotFound{ID: id}
		}
		return artifacts.FolderNode{}, err
	}
	node := artifacts.FolderNode{ID: n.ID, Name: n.Name, Scopes: n.Scopes, Revoked: n.Revoked(), RevokedAt: n.RevokedAt, Online: f.hub.IsOnline(id)}
	if health, ok := f.hub.Health(id); ok {
		node.FreeBytes, node.ReadingsOnly, node.OwnLimit = health.DiskHeadroomBytes, health.ReadingsOnly, health.OwnLimit
	}
	key, ok, err := f.keys.ActivePublicKey(ctx, id)
	if err != nil {
		return node, err
	}
	if ok {
		node.PublicKey = key
	}
	return node, nil
}

type folderCommander struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

func (c folderCommander) Command(_ context.Context, nodeID string, o artifacts.FolderOrder) error {
	command := &channelv1.FolderCommand{
		Action: folderActions[o.Action], TransferId: o.TransferID, Path: o.Path, IfThere: string(o.IfThere),
		Settings: o.Settings, ExpectBytes: o.ExpectBytes, LeaveOutHome: o.LeaveOutHome,
	}
	if o.Description != nil {
		command.Description = o.Description.ToProto()
	}
	if !o.LeaveAt.IsZero() {
		command.LeaveAt = timestamppb.New(o.LeaveAt)
	}
	if o.Peer != nil {
		command.Peer = &channelv1.FolderPeer{NodeId: o.Peer.NodeID, PublicKey: o.Peer.PublicKey, Addresses: o.Peer.Addresses}
	}
	payload, err := channelsign.Marshal(c.signer, &channelv1.ServerFrame{FrameId: uuid.NewString(), Payload: &channelv1.ServerFrame_Folder{Folder: command}})
	if err != nil {
		return err
	}
	c.hub.Push(nodeID, payload)
	return nil
}

var folderActions = map[artifacts.FolderAction]channelv1.FolderAction{
	artifacts.FolderTake:      channelv1.FolderAction_FOLDER_ACTION_TAKE,
	artifacts.FolderGive:      channelv1.FolderAction_FOLDER_ACTION_GIVE,
	artifacts.FolderGiveLater: channelv1.FolderAction_FOLDER_ACTION_GIVE_LATER,
	artifacts.FolderHold:      channelv1.FolderAction_FOLDER_ACTION_HOLD,
	artifacts.FolderForget:    channelv1.FolderAction_FOLDER_ACTION_FORGET,
	artifacts.FolderRemove:    channelv1.FolderAction_FOLDER_ACTION_REMOVE,
}

// folderContents serves the nodes' own requests.
func folderContents(service *artifacts.FolderService, verifier *nodeauth.Verifier) http.Handler {
	next := folders.Handler(FolderRoute, service.Desk(), func(r *http.Request) (string, error) {
		proof, err := nodeauth.ParseHeaders(r.Header.Get(nodeauth.HeaderNode), r.Header.Get(nodeauth.HeaderTS), r.Header.Get(nodeauth.HeaderSig))
		if err != nil {
			return "", err
		}
		return proof.NodeID, verifier.VerifyProof(r.Context(), proof)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			r = r.WithContext(artifacts.WithCallerAddress(r.Context(), host))
		}
		next.ServeHTTP(w, r)
	})
}

var folderStates = map[artifacts.FolderState]artifactsv1.FolderState{
	artifacts.FolderSending:   artifactsv1.FolderState_FOLDER_STATE_SENDING,
	artifacts.FolderSent:      artifactsv1.FolderState_FOLDER_STATE_SENT,
	artifacts.FolderReturning: artifactsv1.FolderState_FOLDER_STATE_RETURNING,
	artifacts.FolderHome:      artifactsv1.FolderState_FOLDER_STATE_HOME,
	artifacts.FolderWaiting:   artifactsv1.FolderState_FOLDER_STATE_WAITING,
	artifacts.FolderFailed:    artifactsv1.FolderState_FOLDER_STATE_FAILED,
}

func (h *connectHandler) folderToProto(ctx context.Context, t artifacts.FolderTransfer) *artifactsv1.FolderTransfer {
	out := &artifactsv1.FolderTransfer{
		Id: t.ID, NodeId: t.NodeID, State: folderStates[t.State], Reason: string(t.Reason), ReasonDetail: t.Detail,
		HerePath: t.Here, TherePath: t.There, DoneBytes: t.Done, LeftOutCount: int64(t.LeftOut.Count),
		CreatedAt: timestamppb.New(t.CreatedAt), UpdatedAt: timestamppb.New(t.UpdatedAt),
	}
	if !t.MeasuredAt.IsZero() {
		out.MeasuredAt = timestamppb.New(t.MeasuredAt)
	}
	if t.Arrived != "" && t.State == artifacts.FolderSent {
		out.TherePath = t.Arrived
	}
	if t.Arrived != "" && t.State == artifacts.FolderHome {
		out.HerePath = t.Arrived
	}
	for _, left := range t.LeftOut.First {
		out.LeftOut = append(out.LeftOut, &artifactsv1.FolderLeftOut{Path: left.Path, Why: left.Why})
	}
	if t.Description != nil {
		out.Files, out.Bytes, out.Digest = t.Description.Files, t.Description.Bytes, t.Description.Contents
	} else {
		out.Bytes = t.Size
	}
	if t.HeldBy != "" {
		out.PlaceNodeId, out.PlaceName = t.HeldBy, h.deps.Folders.NodeName(ctx, t.HeldBy)
	}
	if !t.LeaveAt.IsZero() {
		out.LeaveAt = timestamppb.New(t.LeaveAt)
	}
	if !t.FinishedAt.IsZero() {
		out.FinishedAt = timestamppb.New(t.FinishedAt)
	}
	out.StaysBecause = string(t.StaysBecause)
	if !t.RemoveAskedAt.IsZero() {
		out.RemoveAskedAt = timestamppb.New(t.RemoveAskedAt)
	}
	if !t.RemovedAt.IsZero() {
		out.RemovedAt = timestamppb.New(t.RemovedAt)
	}
	if t.StandbyID != "" && !t.State.Settled() {
		ready, reason, detail := h.deps.Folders.StandbyReady(t)
		out.Standby = &artifactsv1.FolderStandby{NodeId: t.StandbyID, NodeName: h.deps.Folders.NodeName(ctx, t.StandbyID), Ready: ready, Reason: string(reason), ReasonDetail: detail}
	}
	return out
}

// folderAnswer admits a person or an app allowed to dispatch, and answers with
// one transfer.
func (h *connectHandler) folderAnswer(ctx context.Context, do func() (artifacts.FolderTransfer, error)) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	if err := h.folderCaller(ctx); err != nil {
		return nil, err
	}
	t, err := do()
	if err != nil {
		return nil, artifacts.ToConnectError(err)
	}
	return connect.NewResponse(&artifactsv1.FolderTransferResponse{Transfer: h.folderToProto(ctx, t)}), nil
}

func (h *connectHandler) folderCaller(ctx context.Context) error {
	if _, err := auth.RequireDispatchCaller(ctx); err != nil {
		return auth.ToConnectError(err)
	}
	if h.deps.Folders == nil {
		return connect.NewError(connect.CodeUnavailable, errors.New("folder transfers are not set up"))
	}
	return nil
}

func (h *connectHandler) SendFolder(ctx context.Context, req *connect.Request[artifactsv1.SendFolderRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	m := req.Msg
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) {
		return h.deps.Folders.Send(ctx, artifacts.SendFolder{Key: m.GetIdempotencyKey(), NodeID: m.GetNodeId(), Here: m.GetHerePath(), There: m.GetTherePath(), IfThere: folders.IfThere(m.GetIfThere())})
	})
}

func (h *connectHandler) ReturnFolder(ctx context.Context, req *connect.Request[artifactsv1.ReturnFolderRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	m := req.Msg
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) {
		return h.deps.Folders.Return(ctx, artifacts.ReturnFolder{
			Key: m.GetIdempotencyKey(), NodeID: m.GetNodeId(), There: m.GetTherePath(), Here: m.GetHerePath(), IfThere: folders.IfThere(m.GetIfThere()),
			LeaveAt: timeOf(m.GetLeaveAt()), StandbyID: m.GetStandbyNodeId(), ExpectBytes: m.GetExpectBytes(), LeaveOutHome: m.GetLeaveOutHome(),
		})
	})
}

func timeOf(at *timestamppb.Timestamp) time.Time {
	if at == nil {
		return time.Time{}
	}
	return at.AsTime()
}

func (h *connectHandler) StartFolderReturn(ctx context.Context, req *connect.Request[artifactsv1.FolderTransferRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) { return h.deps.Folders.StartReturn(ctx, req.Msg.GetId()) })
}

func (h *connectHandler) ChangeFolderReturn(ctx context.Context, req *connect.Request[artifactsv1.ChangeFolderReturnRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	m := req.Msg
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) {
		return h.deps.Folders.ChangeReturn(ctx, m.GetId(), timeOf(m.GetLeaveAt()), m.GetStandbyNodeId(), m.GetExpectBytes())
	})
}

func (h *connectHandler) GetFolderTransfer(ctx context.Context, req *connect.Request[artifactsv1.FolderTransferRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) { return h.deps.Folders.Get(ctx, req.Msg.GetId()) })
}

func (h *connectHandler) CancelFolderTransfer(ctx context.Context, req *connect.Request[artifactsv1.FolderTransferRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) { return h.deps.Folders.Cancel(ctx, req.Msg.GetId()) })
}

func (h *connectHandler) RemoveSentFolder(ctx context.Context, req *connect.Request[artifactsv1.FolderTransferRequest]) (*connect.Response[artifactsv1.FolderTransferResponse], error) {
	return h.folderAnswer(ctx, func() (artifacts.FolderTransfer, error) { return h.deps.Folders.RemoveSent(ctx, req.Msg.GetId()) })
}

func (h *connectHandler) ListFolderTransfers(ctx context.Context, req *connect.Request[artifactsv1.ListFolderTransfersRequest]) (*connect.Response[artifactsv1.ListFolderTransfersResponse], error) {
	if err := h.folderCaller(ctx); err != nil {
		return nil, err
	}
	limit := int(req.Msg.GetLimit())
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	found, err := h.deps.Folders.List(ctx, artifacts.FolderFilter{NodeID: req.Msg.GetNodeId(), Unfinished: req.Msg.GetUnfinished(), Limit: limit})
	if err != nil {
		return nil, artifacts.ToConnectError(err)
	}
	out := &artifactsv1.ListFolderTransfersResponse{}
	for _, t := range found {
		out.Transfers = append(out.Transfers, h.folderToProto(ctx, t))
	}
	return connect.NewResponse(out), nil
}

func (h *connectHandler) CheckFolderPlaces(ctx context.Context, req *connect.Request[artifactsv1.CheckFolderPlacesRequest]) (*connect.Response[artifactsv1.CheckFolderPlacesResponse], error) {
	if err := h.folderCaller(ctx); err != nil {
		return nil, err
	}
	places, err := h.deps.Folders.Places(ctx, req.Msg.GetBytes(), req.Msg.GetHerePath(), req.Msg.GetStandbyNodeId())
	if err != nil {
		return nil, artifacts.ToConnectError(err)
	}
	out := &artifactsv1.CheckFolderPlacesResponse{}
	for _, p := range places {
		out.Places = append(out.Places, &artifactsv1.FolderPlace{Kind: p.Kind, NodeId: p.NodeID, Name: p.Name, Usable: p.Usable, Reason: string(p.Reason), ReasonDetail: p.Detail, NeedsBytes: p.Room.Needs, HasBytes: p.Room.Has})
	}
	return connect.NewResponse(out), nil
}
