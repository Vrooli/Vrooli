package machines

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/platform-go/desktopowner"
	"vrooli-bridge/internal/auth"
	"vrooli-bridge/internal/desktoplink"
	internalmachines "vrooli-bridge/internal/machines"
)

type macLoginService interface {
	PrepareLogin(context.Context, string, string, desktoplink.LoginIntent) (desktopowner.MacLoginState, desktoplink.LoginPermit)
	OpenLogin(context.Context, string, string, func(context.Context, string, net.Conn)) desktopowner.MacLoginState
}

type macLoginHandler struct {
	links macLoginService
	audit auditAppender
}

// Private, authenticated handoff from the operator gateway. There is no
// browser-facing Bridge socket and no address, command or secret input.
func (h macLoginHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	owner, err := auth.RequireOwner(r.Context())
	if err != nil || owner.Kind != identity.ActorHuman || owner.OwnerID == "" || owner.AuthMethod == auth.AuthMethodBreakGlass ||
		r.Method != http.MethodPost || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" || r.Header.Get("Origin") != "" || r.Header.Get("Content-Type") != "application/json" {
		http.Error(w, "human owner required", http.StatusForbidden)
		return
	}
	ctx := r.Context()
	if !owner.ExpiresAt.IsZero() {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, owner.ExpiresAt)
		defer cancel()
	}
	var input struct {
		Node           string `json:"nodeId"`
		Confirmed      bool   `json:"confirmed"`
		InspectFailure bool   `json:"inspectFailure"`
		Ticket         string `json:"ticket"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || ctx.Err() != nil || input.InspectFailure && (input.Confirmed || input.Ticket != "") {
		http.Error(w, "invalid request", http.StatusBadRequest)
		return
	}
	if input.Ticket == "" && input.Node != "" && len(input.Node) <= 256 && !strings.ContainsAny(input.Node, "/\\?# \r\n\t") && r.Header.Get("Upgrade") == "" {
		intent := desktoplink.CheckLogin
		if input.Confirmed {
			intent = desktoplink.ReserveLogin
		} else if input.InspectFailure {
			intent = desktoplink.ReviewLogin
		}
		state, permit := h.links.PrepareLogin(ctx, input.Node, owner.OwnerID, intent)
		result := map[string]string{"state": state.String()}
		if state == desktopowner.MacLoginReady {
			result["policy"] = permit.Policy.String()
			if input.InspectFailure {
				result["review"] = permit.Refusal.String()
			}
		}
		if permit.Ticket != "" && input.Confirmed && state == desktopowner.MacLoginReady {
			result["ticket"] = permit.Ticket
			result["account"] = permit.Account
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
		return
	}
	if input.Ticket == "" || input.Node != "" || input.Confirmed || r.ProtoMajor != 1 || r.Header.Get("Upgrade") != desktopowner.MacLoginProtocol || !strings.EqualFold(r.Header.Get("Connection"), "Upgrade") {
		http.Error(w, "invalid sign-in request", http.StatusBadRequest)
		return
	}
	state := h.links.OpenLogin(ctx, owner.OwnerID, input.Ticket, func(ctx context.Context, machine string, link net.Conn) {
		event := internalmachines.AuditEvent{MachineID: machine, Action: "mac-login-open", Actor: owner.OwnerID}
		if h.audit == nil || h.audit.AppendAudit(ctx, event) != nil {
			http.Error(w, "could not record sign-in", http.StatusServiceUnavailable)
			return
		}
		defer func() {
			end, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			event.Action = "mac-login-close"
			_ = h.audit.AppendAudit(end, event)
		}()
		viewer, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			http.Error(w, "cannot switch protocols", http.StatusBadGateway)
			return
		}
		defer viewer.Close()
		deadline, _ := ctx.Deadline()
		if err := viewer.SetDeadline(deadline); err != nil {
			return
		}
		if _, err := buf.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: " + desktopowner.MacLoginProtocol + "\r\n\r\n"); err != nil || buf.Flush() != nil {
			return
		}
		finished := make(chan struct{}, 2)
		go func() { io.Copy(viewer, link); finished <- struct{}{} }()
		go func() { io.Copy(link, buf.Reader); finished <- struct{}{} }()
		select {
		case <-finished:
		case <-ctx.Done():
		}
	})
	if state != desktopowner.MacLoginReady {
		http.Error(w, state.String(), http.StatusConflict)
	}
}
