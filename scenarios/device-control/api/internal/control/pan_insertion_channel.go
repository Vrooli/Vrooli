package control

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/sessions"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	"github.com/vrooli/api-core/localprincipal"
	desktopv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/desktop"
)

type panInsertionRequest struct {
	ID          uint64 `json:"id"`
	Operation   string `json:"op"`
	SelectionID string `json:"selectionId,omitempty"`
	Text        string `json:"text,omitempty"`
}

type panInsertionReply struct {
	ID    uint64 `json:"id"`
	OK    bool   `json:"ok"`
	Value any    `json:"value,omitempty"`
}

type panInsertionTarget struct {
	ID          string `json:"id"`
	Application string `json:"application"`
	Field       string `json:"field"`
	ExpiresAt   int64  `json:"expiresAt"`
}

// servePanInsertion is a handoff for a trusted launcher which provisions a
// connected stream exclusively to the authenticated Pan main process. The peer
// is the launcher's authenticated Pan connection (not a socketpair peer created
// before exec). The launcher must establish both refer to the same process.
// The stream never carries any helper authority or destination field contents.
func (p *desktopOwnerRPC) servePanInsertion(ctx context.Context, stream net.Conn, peer *net.UnixConn, authenticateApp func(context.Context, uint32) error) error {
	if authenticateApp == nil {
		return sessions.ErrDesktopAdmission
	}
	return p.servePanInsertionForLaunch(ctx, stream, peer, func(ctx context.Context) (uint32, error) {
		pid, err := localprincipal.PeerPID(peer)
		if err != nil || pid == 0 || authenticateApp(ctx, pid) != nil {
			return 0, sessions.ErrDesktopAdmission
		}
		return pid, nil
	})
}

// servePanInsertionForLaunch accepts identity from the trusted launch
// transport. A caller cannot supply a PID or authentication claim in JSON.
func (p *desktopOwnerRPC) servePanInsertionForLaunch(ctx context.Context, stream net.Conn, peer *net.UnixConn, authenticatedPID func(context.Context) (uint32, error)) error {
	if stream == nil || peer == nil || authenticatedPID == nil || ctx.Err() != nil || ctx.Value(desktopWebIdentityKey{}) != nil {
		return sessions.ErrDesktopAdmission
	}
	defer stream.Close()
	stop := context.AfterFunc(ctx, func() { _ = stream.Close() })
	defer stop()
	var admission focusedInsertionAdmission
	var selectToken string
	var last uuid.UUID
	var target sessions.DesktopInsertionTarget
	release := func() error {
		if selectToken == "" {
			return nil
		}
		grant := admission.grant
		token := selectToken
		selectToken = ""
		target = sessions.DesktopInsertionTarget{}
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, stopErr := p.helper.Stop(cleanup, helperRequest(&desktopv1.StopRequest{Lease: helperLease(grant)}, token))
		_, releaseErr := p.owner.service.ReleaseContext(cleanup, grant.Lease.Ref.SessionID)
		return errors.Join(stopErr, releaseErr, p.publish(cleanup))
	}
	defer release()
	selectTarget := func(ctx context.Context) (panInsertionTarget, error) {
		if selectToken != "" {
			return panInsertionTarget{}, sessions.ErrDesktopAdmission
		}
		pid, err := authenticatedPID(ctx)
		if err != nil || pid == 0 {
			return panInsertionTarget{}, sessions.ErrDesktopAdmission
		}
		grant, token, err := p.owner.acquire(ctx, peer, time.Minute, true, pid)
		if err != nil {
			return panInsertionTarget{}, err
		}
		selectToken = token
		admission = focusedInsertionAdmission{owner: p.owner, grant: grant}
		if err = p.owner.admissions.Put(ctx, grant); err != nil {
			return panInsertionTarget{}, err
		}
		if err = p.publish(ctx); err != nil {
			return panInsertionTarget{}, err
		}
		lease := helperLease(grant)
		if _, err = p.helper.Open(ctx, helperRequest(&desktopv1.OpenRequest{Lease: lease, ExpectedEpoch: lease.Epoch - 1}, selectToken)); err != nil {
			return panInsertionTarget{}, err
		}
		reply, err := p.helper.SelectFocusedInsertion(ctx, helperRequest(&desktopv1.SelectFocusedInsertionRequest{Lease: lease}, selectToken))
		if err != nil {
			return panInsertionTarget{}, err
		}
		id, err := uuid.Parse(reply.Msg.SelectionId)
		if err != nil || id == uuid.Nil || reply.Msg.ExpiresAt == nil || !reply.Msg.ExpiresAt.IsValid() {
			return panInsertionTarget{}, sessions.ErrDesktopAdmission
		}
		target = sessions.DesktopInsertionTarget{ID: id, Application: reply.Msg.Application, Field: reply.Msg.Field, ExpiresAt: reply.Msg.ExpiresAt.AsTime()}
		return panInsertionTarget{ID: id.String(), Application: target.Application, Field: target.Field, ExpiresAt: target.ExpiresAt.UnixMilli()}, nil
	}

	scanner := bufio.NewScanner(stream)
	// JSON can expand a single input byte to a six-byte escape.
	scanner.Buffer(make([]byte, 4096), 6*sessions.MaxInsertionBytes+1024)
	encoder := json.NewEncoder(stream)
	var lastID uint64
	for scanner.Scan() {
		var request panInsertionRequest
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil || request.ID <= lastID {
			return sessions.ErrDesktopAdmission
		}
		lastID = request.ID
		response := panInsertionReply{ID: request.ID}
		call, cancel := context.WithTimeout(ctx, 3*time.Second)
		switch request.Operation {
		case "capabilities":
			if request.SelectionID == "" && request.Text == "" {
				response.OK, response.Value = true, sessions.MaxInsertionBytes
			}
		case "select":
			if request.SelectionID == "" && request.Text == "" {
				value, err := selectTarget(call)
				if err == nil {
					response.OK, response.Value = true, value
				} else {
					_ = release()
				}
			}
		case "insert", "undo":
			if selectToken != "" && target.ID != uuid.Nil && request.SelectionID == target.ID.String() && !strings.ContainsRune(request.Text, 0) {
				edit := sessions.DesktopFocusedEdit{SelectionID: target.ID, Text: request.Text}
				if request.Operation == "undo" {
					if last == uuid.Nil || request.Text != "" {
						break
					}
					edit.UndoID = last
				}
				operation, sum := edit.Approval()
				if operation == "" {
					break
				}
				// This command exists only on the provisioned main-process
				// stream after its native approval dialog answers affirmatively.
				commit, err := p.owner.issueApprovedFocusedEdit(call, admission, target, operation, sum,
					func(ctx context.Context, id uuid.UUID, digest [32]byte) error {
						pid, err := authenticatedPID(ctx)
						if err != nil || pid != admission.grant.Insertion.RequesterPID || id != target.ID || digest != sum {
							return sessions.ErrDesktopAdmission
						}
						return nil
					})
				target = sessions.DesktopInsertionTarget{}
				if err != nil {
					response.OK, response.Value = true, "refused"
					break
				}
				last = uuid.Nil
				if edit.UndoID != uuid.Nil {
					_, err = p.helper.UndoFocusedInsertion(call, helperRequest(&desktopv1.UndoFocusedInsertionRequest{
						Lease: helperLease(admission.grant), SelectionId: request.SelectionID, InsertionId: edit.UndoID.String(),
					}, commit))
				} else {
					_, err = p.helper.InsertFocusedText(call, helperRequest(&desktopv1.InsertFocusedTextRequest{
						Lease: helperLease(admission.grant), SelectionId: request.SelectionID, Text: request.Text,
					}, commit))
				}
				result := "unconfirmed"
				if err == nil {
					if edit.UndoID == uuid.Nil {
						last = edit.SelectionID
						result = "inserted"
					} else {
						result = "undone"
					}
				} else if connect.CodeOf(err) == connect.CodePermissionDenied || connect.CodeOf(err) == connect.CodeUnauthenticated {
					result = "refused"
				}
				response.OK, response.Value = true, result
			}
		case "release":
			if request.SelectionID == "" && request.Text == "" {
				response.OK = release() == nil
			}
		}
		cancel()
		if err := stream.SetWriteDeadline(time.Now().Add(time.Second)); err != nil {
			return err
		}
		if err := encoder.Encode(response); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, net.ErrClosed) && !errors.Is(err, io.EOF) {
		return err
	}
	return nil
}
