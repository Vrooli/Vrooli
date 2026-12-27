package neighbours

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/folders"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/platform-go/nodestate"
	accessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access"
	accessconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/access/access_v1connect"
	artifactsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/artifacts"
	grantv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant"
	grantconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/credentialgrant/credentialgrant_v1connect"
	pairingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing"
	pairingconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/pairing/pairing_v1connect"
	registryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry"
	registryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/registry/registry_v1connect"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/house"
)

const (
	bridgePatience = 10 * time.Second
	joinLine       = "/api/v1/readiness/join-command"
	mostAnswer     = 1 << 20

	keyPatience = 30 * time.Second
	keyLook     = 200 * time.Millisecond
	// A key that a person typed, and that stays over there.
	keyClass, keyStays = "user_prompt", "durable"
)

// Bridge joins computers and carries what is said between them.
type Bridge struct {
	Reach *nodereach.Client
	// Asks are what this app asks of its own kind on another computer. That
	// computer has to allow all of them before anything of it can be shown.
	Asks []string
	// Arrives is where a folder from another computer is put on this one.
	Arrives func() (string, error)
}

func sayNo(kind computers.Kind, say string) error { return &computers.Refusal{Kind: kind, Say: say} }

var errBridgeSilent = sayNo(computers.Silent, "Vrooli Bridge does not answer now, so your other computers cannot be reached.")

// plain turns an error of Vrooli Bridge into a sentence. Its own words are for
// the log: they name parts that a person never sees.
func plain(what string, err error) error {
	if err == nil {
		return nil
	}
	slog.Warn("vrooli bridge said no", "to", what, "error", err)
	code := connect.CodeOf(err)
	switch {
	case nodereach.IsKind(err, nodereach.ErrUnauthenticated), code == connect.CodeUnauthenticated:
		return sayNo(computers.NeedsPerson, "Sign in first. Vrooli Bridge has to know that it is you.")
	case nodereach.IsKind(err, nodereach.ErrNodeNotFound), code == connect.CodeNotFound:
		return sayNo(computers.NotFound, "Vrooli Bridge no longer has this. Look again.")
	case nodereach.IsKind(err, nodereach.ErrMissingScope), code == connect.CodePermissionDenied:
		return sayNo(computers.NotNow, "Vrooli Bridge does not allow this.")
	case nodereach.IsKind(err, nodereach.ErrInvalidRequest), code == connect.CodeInvalidArgument, code == connect.CodeFailedPrecondition, code == connect.CodeAlreadyExists:
		return sayNo(computers.NotNow, "Vrooli Bridge did not do this. Open it to see why.")
	}
	return errBridgeSilent
}

// Joined lists the computers that joined. Phones and other devices are not
// computers with a Vrooli, and this computer is no other one.
func (b Bridge) Joined(ctx context.Context) ([]computers.Joined, error) {
	nodes, err := b.Reach.List(ctx, bridgePatience)
	if err != nil {
		return nil, plain("list computers", err)
	}
	ours := ""
	for _, node := range nodes {
		if node.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE {
			ours = node.GetRevision()
		}
	}
	var joined []computers.Joined
	for _, node := range nodes {
		if node.GetRevokedAt() != nil || node.GetStatus() == registryv1.NodeStatus_NODE_STATUS_REVOKED ||
			node.GetKind() == registryv1.NodeKind_NODE_KIND_CONTROL_PLANE || node.GetKind() == registryv1.NodeKind_NODE_KIND_ATTACHED {
			continue
		}
		one := computers.Joined{ID: node.GetId(), Name: node.GetName(), System: system(node.GetOs()), Online: node.GetOnline(), MayAsk: true, Vrooli: compared(node.GetRevision(), ours)}
		one.Level, one.LimitedThere = allowedThere(node)
		if node.GetLastSeenAt() != nil {
			one.LastHeard = node.GetLastSeenAt().AsTime()
		}
		for _, ask := range b.Asks {
			one.MayAsk = one.MayAsk && scopecatalog.Resolve(node.GetScopes(), ask)
		}
		joined = append(joined, one)
	}
	return joined, nil
}

// system is the name that every answer of this app uses.
func system(name string) string {
	if name == "darwin" {
		return "macos"
	}
	return name
}

// compared says how the Vrooli of another computer stands to the one here. Which of
// two is newer cannot be told from their marks.
func compared(theirs, ours string) string {
	switch {
	case theirs == "" || ours == "":
		return ""
	case theirs == ours:
		return "Up to date"
	}
	return "Another version than here"
}

// levelOf sums up what may be done on a computer, as Compute Manager does. That is
// anything, unless somebody set a limit.
func levelOf(scopes []string) computersv1.Level {
	level := computersv1.Level_LEVEL_LOOK_ONLY
	for _, scope := range scopes {
		switch {
		case scope == "*" || strings.HasSuffix(scope, ":destructive"):
			return computersv1.Level_LEVEL_ANYTHING
		case strings.HasSuffix(scope, ":write") || strings.HasSuffix(scope, ":*"):
			level = computersv1.Level_LEVEL_RUN_JOBS
		}
	}
	return level
}

// ownLimits are the names that Vrooli Bridge has for a limit that a person set at
// their own computer.
var ownLimits = map[string]computersv1.Level{
	"": computersv1.Level_LEVEL_ANYTHING, nodestate.LevelFull: computersv1.Level_LEVEL_ANYTHING, nodestate.LevelOperate: computersv1.Level_LEVEL_RUN_JOBS,
}

// allowedThere is what may be done on a computer, and whether a person over there
// limited it to that. A limit we cannot read counts as the lowest.
func allowedThere(node *registryv1.Node) (computersv1.Level, bool) {
	level := levelOf(node.GetScopes())
	own, known := ownLimits[node.GetOwnLimit()]
	if !known {
		own = computersv1.Level_LEVEL_LOOK_ONLY
	}
	return min(level, own), own <= level && own != computersv1.Level_LEVEL_ANYTHING
}

// Invite gives the line that makes another computer ask to join. It holds no
// secret and does not run out: a person here still says yes.
func (b Bridge) Invite(ctx context.Context) (*computersv1.CreateInviteResponse, error) {
	base, err := b.Reach.ResolveURL(ctx)
	if err != nil {
		return nil, plain("find it", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+joinLine, bytes.NewReader([]byte("{}")))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := b.Reach.ConnectTransport(ctx, base).Do(request)
	if err != nil {
		return nil, plain("write a line to join", err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, mostAnswer))
	if err != nil {
		return nil, plain("write a line to join", err)
	}
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusConflict:
		return nil, sayNo(computers.NotNow, "Vrooli Bridge does not know yet how another computer can reach this one. Open Vrooli Bridge and choose that first.")
	case http.StatusUnauthorized, http.StatusForbidden:
		return nil, plain("write a line to join", connect.NewError(connect.CodeUnauthenticated, errors.New(response.Status)))
	default:
		return nil, plain("write a line to join", fmt.Errorf("%s: %s", response.Status, data))
	}
	var said struct {
		Commands struct {
			Unix    string `json:"unix"`
			Windows string `json:"windows"`
		} `json:"commands"`
	}
	if err := json.Unmarshal(data, &said); err != nil || said.Commands.Unix == "" || said.Commands.Windows == "" {
		return nil, plain("write a line to join", errors.Join(errors.New("the answer has no line"), err))
	}
	return &computersv1.CreateInviteResponse{Command: said.Commands.Unix, WindowsCommand: said.Commands.Windows}, nil
}

func (b Bridge) pairing(ctx context.Context) (pairingconnect.PairingServiceClient, error) {
	base, err := b.Reach.ResolveURL(ctx)
	if err != nil {
		return nil, plain("find it", err)
	}
	return pairingconnect.NewPairingServiceClient(b.Reach.ConnectTransport(ctx, base), base), nil
}

func (b Bridge) waiting(ctx context.Context) (pairingconnect.PairingServiceClient, *pairingv1.ListPairingRequestsResponse, error) {
	client, err := b.pairing(ctx)
	if err != nil {
		return nil, nil, err
	}
	answer, err := client.ListPairingRequests(ctx, connect.NewRequest(&pairingv1.ListPairingRequestsRequest{}))
	if err != nil {
		return nil, nil, plain("list who asks to join", err)
	}
	return client, answer.Msg, nil
}

// Knocks lists the computers that ask to join.
func (b Bridge) Knocks(ctx context.Context) ([]*computersv1.Knock, error) {
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	_, asked, err := b.waiting(ctx)
	if err != nil {
		return nil, err
	}
	var knocks []*computersv1.Knock
	for _, one := range asked.GetRequests() {
		knocks = append(knocks, &computersv1.Knock{Id: one.GetId(), Name: one.GetName(), Os: system(one.GetOs()), Words: one.GetConfirmationWords()})
	}
	return knocks, nil
}

// levels are the names that Vrooli Bridge has for them.
var levels = map[computersv1.Level]string{
	computersv1.Level_LEVEL_LOOK_ONLY: "read-only", computersv1.Level_LEVEL_RUN_JOBS: "operate", computersv1.Level_LEVEL_ANYTHING: "full-control",
}

func scopesOf(asked *pairingv1.ListPairingRequestsResponse, level computersv1.Level) ([]string, error) {
	at := slices.IndexFunc(asked.GetPresets(), func(one *pairingv1.PermissionPreset) bool { return one.GetName() == levels[level] })
	if at < 0 || len(asked.GetPresets()[at].GetScopes()) == 0 {
		return nil, sayNo(computers.NotPossible, "Vrooli Bridge does not know this level.")
	}
	return asked.GetPresets()[at].GetScopes(), nil
}

// SetLevel limits what may be done on a computer from here, or lifts that limit.
func (b Bridge) SetLevel(ctx context.Context, id string, level computersv1.Level) error {
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	_, asked, err := b.waiting(ctx)
	if err != nil {
		return err
	}
	scopes, err := scopesOf(asked, level)
	if err != nil {
		return err
	}
	_, err = b.Reach.SetScopes(ctx, id, scopes, bridgePatience)
	return plain("set what may be done on a computer", err)
}

// Answer lets a computer in at a level, or turns it away without one. The words
// go back with it: Vrooli Bridge refuses when they belong to another computer.
func (b Bridge) Answer(ctx context.Context, id string, level computersv1.Level) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	client, asked, err := b.waiting(ctx)
	if err != nil {
		return "", err
	}
	at := slices.IndexFunc(asked.GetRequests(), func(one *pairingv1.PairingRequest) bool { return one.GetId() == id })
	if at < 0 {
		return "", sayNo(computers.NotFound, "This computer no longer asks to join.")
	}
	request := &pairingv1.ApprovePairingRequest{RequestId: id}
	if level != computersv1.Level_LEVEL_UNSPECIFIED {
		if request.Scopes, err = scopesOf(asked, level); err != nil {
			return "", err
		}
		request.Approve = true
		request.ConfirmationWords = asked.GetRequests()[at].GetConfirmationWords()
	}
	answer, err := client.ApprovePairing(ctx, connect.NewRequest(request))
	if err != nil {
		return "", plain("answer who asks to join", err)
	}
	return answer.Msg.GetNodeId(), nil
}

// Forget ends the connection for good.
func (b Bridge) Forget(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	base, err := b.Reach.ResolveURL(ctx)
	if err != nil {
		return plain("find it", err)
	}
	_, err = registryconnect.NewNodeRegistryServiceClient(b.Reach.ConnectTransport(ctx, base), base).RevokeNode(ctx, connect.NewRequest(&registryv1.RevokeNodeRequest{Id: id}))
	return plain("forget a computer", err)
}

// What Vrooli Bridge has no way to do yet is said, and never pretended.

func (Bridge) Restart(context.Context, string) error {
	return sayNo(computers.NotPossible, "Vrooli cannot restart another computer yet. Restart it there.")
}

func (Bridge) Nearby(context.Context) ([]*computersv1.Nearby, error) {
	return nil, sayNo(computers.NotPossible, "Vrooli cannot look for computers near you yet. On the other computer, choose to add one, and run the line it shows here.")
}

func (Bridge) Ask(context.Context, string, computersv1.JoinUse) (*computersv1.AskToJoinResponse, error) {
	return nil, sayNo(computers.NotPossible, "Vrooli cannot ask to join from here yet. On the other computer, choose to add one, and run the line it shows here.")
}

func (b Bridge) access(ctx context.Context) (accessconnect.AccessServiceClient, error) {
	base, err := b.Reach.ResolveURL(ctx)
	if err != nil {
		return nil, plain("find it", err)
	}
	return accessconnect.NewAccessServiceClient(b.Reach.ConnectTransport(ctx, base), base), nil
}

// reasons are what a person at the other computer reads.
var reasons = map[computersv1.Level]string{
	computersv1.Level_LEVEL_RUN_JOBS: "To run jobs on this computer.",
	computersv1.Level_LEVEL_ANYTHING: "To change, move and remove apps on this computer, with what they keep, and to change its settings.",
}

// AskForMore puts the question to a person at the other computer.
func (b Bridge) AskForMore(ctx context.Context, id string, level computersv1.Level) (string, error) {
	reason, ok := reasons[level]
	if !ok {
		return "", sayNo(computers.NotNow, "That computer lets you look already.")
	}
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	client, err := b.access(ctx)
	if err != nil {
		return "", err
	}
	answer, err := client.AskForMore(ctx, connect.NewRequest(&accessv1.AskForMoreRequest{NodeId: id, Level: levels[level], Reason: reason, AskedBy: house.ProductName}))
	var refused *connect.Error
	switch {
	case errors.As(err, &refused) && refused.Code() == connect.CodeFailedPrecondition:
		return "", sayNo(computers.NotNow, computers.Sentence(refused.Message()))
	case connect.CodeOf(err) == connect.CodeUnimplemented && err != nil:
		return "", sayNo(computers.NotPossible, "Vrooli Bridge is too old to ask there for more. Update it first.")
	case err != nil:
		return "", plain("ask for more", err)
	}
	return answer.Msg.GetAsk().GetId(), nil
}

var askStates = map[accessv1.AskState]computersv1.AskState{
	accessv1.AskState_ASK_STATE_WAITING: computersv1.AskState_ASK_STATE_WAITING, accessv1.AskState_ASK_STATE_ALLOWED: computersv1.AskState_ASK_STATE_YES,
	accessv1.AskState_ASK_STATE_REFUSED: computersv1.AskState_ASK_STATE_NO, accessv1.AskState_ASK_STATE_EXPIRED: computersv1.AskState_ASK_STATE_EXPIRED,
}

// Asked is what became of a question.
func (b Bridge) Asked(ctx context.Context, id string) (*computersv1.GetAskResponse, error) {
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	client, err := b.access(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := client.GetAsk(ctx, connect.NewRequest(&accessv1.GetAskRequest{Id: id}))
	if code := connect.CodeOf(err); err != nil && (code == connect.CodeNotFound || code == connect.CodeUnimplemented) {
		return nil, sayNo(computers.NotFound, "Nothing was asked.")
	}
	if err != nil {
		return nil, plain("read a question", err)
	}
	said := &computersv1.GetAskResponse{State: askStates[answer.Msg.GetAsk().GetState()]}
	for level, name := range levels {
		if name == answer.Msg.GetAsk().GetLevel() {
			said.Level = level
		}
	}
	return said, nil
}

// Carry brings a folder to another computer or from one. The same key brings it
// once, and asking again follows it. It answers an empty place until it arrived.
func (b Bridge) Carry(ctx context.Context, key, from, to string, parcel computers.Parcel) (string, error) {
	switch {
	case from != computers.Here && to != computers.Here:
		return "", sayNo(computers.NotPossible, "Vrooli carries only to this computer or from it.")
	case from == computers.Here:
		// Beside the files that a person sends there, under a name of its own.
		way, err := b.Reach.SendFolder(ctx, &artifactsv1.SendFolderRequest{IdempotencyKey: key, NodeId: to, HerePath: parcel.Folder, TherePath: key, IfThere: string(folders.IfThereReplace)})
		return arrived(way, err, (*artifactsv1.FolderTransfer).GetTherePath)
	}
	place, err := b.Arrives()
	if err != nil {
		return "", err
	}
	way, err := b.Reach.ReturnFolder(ctx, &artifactsv1.ReturnFolderRequest{IdempotencyKey: key, NodeId: from, TherePath: filepath.ToSlash(parcel.Folder), HerePath: filepath.Join(place, key), IfThere: string(folders.IfThereReplace)})
	return arrived(way, err, (*artifactsv1.FolderTransfer).GetHerePath)
}

func (b Bridge) grants(ctx context.Context) (grantconnect.CredentialGrantServiceClient, error) {
	base, err := b.Reach.ResolveURL(ctx)
	if err != nil {
		return nil, plain("find it", err)
	}
	return grantconnect.NewCredentialGrantServiceClient(b.Reach.ConnectTransport(ctx, base), base), nil
}

// GiveKey lets Vrooli Bridge seal a key of this computer for another one, and
// returns when that one says that it has it. Bridge reads the value itself: it
// never passes through here.
func (b Bridge) GiveKey(ctx context.Context, to string, key computers.Key) error {
	ctx, cancel := context.WithTimeout(ctx, keyPatience)
	defer cancel()
	client, err := b.grants(ctx)
	if err != nil {
		return err
	}
	made, err := client.CreateGrant(ctx, connect.NewRequest(&grantv1.CreateGrantRequest{NodeId: to, LogicalId: key.LogicalID, Field: key.Field, Class: keyClass, Retention: keyStays}))
	if err != nil {
		return plain("give a key", err)
	}
	for {
		given, err := grant(ctx, client, to, key)
		switch {
		case ctx.Err() != nil:
			return sayNo(computers.Silent, "The other computer has not said yet that it has the key.")
		case err != nil:
			return err
		case given.GetAckedGeneration() >= made.Msg.GetGeneration():
			return nil
		case given.GetReceiptAt() != nil && !given.GetReceiptAccepted():
			return sayNo(computers.NotNow, "The other computer could not keep the key for "+key.Name+".")
		}
		select {
		case <-ctx.Done():
		case <-time.After(keyLook):
		}
	}
}

// grant reads what Bridge knows of one key on another computer. It is empty when
// that one was given none.
func grant(ctx context.Context, client grantconnect.CredentialGrantServiceClient, node string, key computers.Key) (*grantv1.CredentialGrant, error) {
	answer, err := client.GetGrant(ctx, connect.NewRequest(&grantv1.GetGrantRequest{NodeId: node, LogicalId: key.LogicalID, Field: key.Field}))
	if connect.CodeOf(err) == connect.CodeNotFound {
		return nil, nil
	}
	if err != nil {
		return nil, plain("read what became of a key", err)
	}
	return answer.Msg, nil
}

// TakeKeyBack deletes a key on another computer, also later when it sleeps now.
func (b Bridge) TakeKeyBack(ctx context.Context, from string, key computers.Key) error {
	ctx, cancel := context.WithTimeout(ctx, bridgePatience)
	defer cancel()
	client, err := b.grants(ctx)
	if err != nil {
		return err
	}
	given, err := grant(ctx, client, from, key)
	if err != nil || given == nil {
		return err
	}
	_, err = client.RevokeGrant(ctx, connect.NewRequest(&grantv1.RevokeGrantRequest{Id: given.GetId()}))
	return plain("take a key back", err)
}

func arrived(way *artifactsv1.FolderTransfer, err error, place func(*artifactsv1.FolderTransfer) string) (string, error) {
	if err != nil {
		return "", plain("carry a folder", err)
	}
	reason := folders.Reason(way.GetReason())
	switch way.GetState() {
	case artifactsv1.FolderState_FOLDER_STATE_SENT, artifactsv1.FolderState_FOLDER_STATE_HOME:
		// Stopped in the moment it arrived. It is whole over there, but whoever
		// stopped it does not want the move to go on. On its way home it is here.
		if way.GetState() == artifactsv1.FolderState_FOLDER_STATE_SENT {
			switch reason {
			case folders.ReasonNotAllowed:
				return "", sayNo(computers.NotNow, "The other computer is limited, so nothing can be put there.")
			case folders.ReasonCancelled:
				return "", sayNo(computers.NotNow, "The copy was stopped.")
			}
		}
		if way.GetLeftOutCount() > 0 {
			return "", sayNo(computers.NotNow, "Not everything could be carried.")
		}
		return place(way), nil
	case artifactsv1.FolderState_FOLDER_STATE_FAILED, artifactsv1.FolderState_FOLDER_STATE_WAITING:
		switch reason {
		case folders.ReasonNotAnswering:
			return "", sayNo(computers.Silent, "The other computer does not answer now.")
		case folders.ReasonNotAllowed:
			return "", sayNo(computers.NotNow, "The other computer is limited, so nothing can be put there.")
		case folders.ReasonNoRoom:
			return "", sayNo(computers.NotNow, "There is not enough room on the disk for the copy.")
		}
		if way.GetState() == artifactsv1.FolderState_FOLDER_STATE_WAITING {
			return "", nil
		}
		slog.Warn("a folder was not carried", "reason", way.GetReason(), "detail", way.GetReasonDetail())
		return "", sayNo(computers.NotNow, "The copy could not be carried.")
	}
	return "", nil
}
