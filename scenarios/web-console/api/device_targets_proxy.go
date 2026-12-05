package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/workspaceipc"
	"web-console/internal/workspaceactor"
)

const (
	deviceTargetsPath         = "/api/v1/device/targets"
	deviceTargetOwnerHeader   = "X-Device-Target-Owner"
	deviceTargetLeaseHeader   = "X-Device-Target-Lease"
	deviceTargetPrepareHeader = "X-Device-Target-Human-Write"
)

var (
	deviceTargetID    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$`)
	emulatorProfileID = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,79}$`)
)

type deviceTargetsProxy struct {
	resolve       func(context.Context) (string, error)
	authorizeTurn func(context.Context, string, browserTargetHandoffSelection) (deviceTargetDecision, error)
	actors        *workspaceTargetActors
	client        *http.Client
}

func (s *Server) mountDeviceTargets(runAuthority *webConsoleBrowserPaneReceiptResolver, actors *workspaceTargetActors) {
	proxy := &deviceTargetsProxy{
		resolve:       func(context.Context) (string, error) { return workspaceipc.BaseURL, nil },
		authorizeTurn: runAuthority.authorizeDeviceTargetHandoff,
		actors:        actors,
		client:        workspaceipc.NewClient("device-control", 0),
	}
	proxy.mount(s.router)
}

func (p *deviceTargetsProxy) mount(router *mux.Router) {
	router.Handle(deviceTargetsPath, p.handler("")).Methods(http.MethodGet)
	router.Handle(deviceTargetsPath+"/emulators", p.handler("emulators")).Methods(http.MethodGet)
	router.Handle(deviceTargetsPath+"/physical", p.handler("physical")).Methods(http.MethodGet)
	router.Handle(deviceTargetsPath+"/emulators/{profile}/start", p.handler("start-emulator")).Methods(http.MethodPost)
	router.Handle(deviceTargetsPath+"/emulators/{profile}/boot", p.handler("boot-emulator")).Methods(http.MethodGet, http.MethodPost)
	for _, action := range []string{"state", "frame", "frame-stream", "history"} {
		router.Handle(deviceTargetsPath+"/{target}/"+action, p.handler(action)).Methods(http.MethodGet)
	}
	router.Handle(deviceTargetsPath+"/{target}/history/{checkpoint}", p.handler("history-frame")).Methods(http.MethodGet)
	for _, action := range []string{"claim", "release", "input", "share", "take-control", "return", "reconnect", "ready"} {
		router.Handle(deviceTargetsPath+"/{target}/"+action, p.handler(action)).Methods(http.MethodPost)
	}
}

func (p *deviceTargetsProxy) handler(action string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		principal, err := authn.RequireIndependentHuman(r.Context())
		if err != nil || principal.Source == identity.SourceUIFailOpen || principal.OwnerSubject() == "" ||
			(!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) {
			http.Error(w, "Verified human device access is required", http.StatusForbidden)
			return
		}
		capability := "web-console:read"
		if r.Method == http.MethodPost {
			capability = "web-console:write"
		}
		if _, err := authn.RequireCapability(r.Context(), capability); err != nil ||
			r.Header.Get("Sec-Fetch-Site") == "cross-site" ||
			(r.Header.Get("Origin") != "" && !webSocketSameOrigin(r)) ||
			(r.Method == http.MethodPost && r.Header.Get("Origin") == "") {
			http.Error(w, "Device target requests require authorized workspace access", http.StatusForbidden)
			return
		}

		path := deviceTargetsPath
		target := mux.Vars(r)["target"]
		timeout := 20 * time.Second
		switch action {
		case "":
		case "emulators", "physical":
			path += "/" + action
		case "start-emulator", "boot-emulator":
			profile := mux.Vars(r)["profile"]
			if !emulatorProfileID.MatchString(profile) {
				http.Error(w, "Invalid emulator profile", http.StatusBadRequest)
				return
			}
			path += "/emulators/" + profile
			if action == "start-emulator" {
				path += "/start"
				timeout = httpWriteTimeout - 5*time.Second
			} else {
				path += "/boot"
			}
		default:
			if !deviceTargetID.MatchString(target) {
				http.Error(w, "Invalid Android target", http.StatusBadRequest)
				return
			}
			path += "/" + target
			if action == "history-frame" {
				checkpoint := mux.Vars(r)["checkpoint"]
				id, err := uuid.Parse(checkpoint)
				if err != nil || id == uuid.Nil || id.String() != checkpoint {
					http.Error(w, "Invalid device checkpoint", http.StatusBadRequest)
					return
				}
				path += "/history/" + checkpoint
			} else {
				path += "/" + action
			}
			if action == "reconnect" {
				timeout = 35 * time.Second
			}
			if action == "ready" {
				timeout = 45 * time.Second
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		lease := r.Header.Get(deviceTargetLeaseHeader)
		forwardsLease := action == "claim" || action == "release" || action == "input" || action == "share" || action == "return"
		if lease != "" && forwardsLease {
			id, err := uuid.Parse(lease)
			if err != nil || id == uuid.Nil || id.String() != lease {
				http.Error(w, "Invalid device lease", http.StatusBadRequest)
				return
			}
		}
		var body []byte
		var actorHandoff workspaceActorHandoff
		switch action {
		case "ready", "boot-emulator":
			provided, err := io.ReadAll(io.LimitReader(r.Body, 1))
			if err != nil || len(provided) != 0 || r.URL.RawQuery != "" {
				http.Error(w, "This device operation requires an empty request", http.StatusBadRequest)
				return
			}
		case "input", "take-control":
			body, err = io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
			if err != nil || len(body) == 0 {
				http.Error(w, "Invalid device input", http.StatusBadRequest)
				return
			}
		case "share", "return":
			var selection browserTargetHandoffSelection
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&selection) != nil || decoder.Decode(new(any)) != io.EOF ||
				selection.SessionID == "" || selection.ControlID == "" || len(selection.ControlID) > 128 ||
				(action == "return" && selection.RunID == uuid.Nil) {
				http.Error(w, "Invalid device handoff request", http.StatusBadRequest)
				return
			}
			if p.authorizeTurn == nil {
				http.Error(w, "Device handoff authority unavailable", http.StatusServiceUnavailable)
				return
			}
			decision, err := p.authorizeTurn(ctx, target, selection)
			if err != nil {
				http.Error(w, "This conversation has no authorized device driver", http.StatusForbidden)
				return
			}
			actorHandoff = workspaceActorHandoff{run: decision.RunID, sessionID: selection.SessionID, shared: action == "share"}
			body, err = json.Marshal(deviceTargetOwnerHandoff{ControlID: selection.ControlID, Decision: decision})
			if err != nil {
				http.Error(w, "Device handoff decision unavailable", http.StatusBadGateway)
				return
			}
		}

		base, err := p.resolve(ctx)
		if err != nil {
			http.Error(w, "Device provider unavailable", http.StatusServiceUnavailable)
			return
		}
		endpoint, err := url.Parse(base)
		if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.Host == "" ||
			endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" {
			http.Error(w, "Device provider unavailable", http.StatusServiceUnavailable)
			return
		}
		request, err := http.NewRequestWithContext(ctx, r.Method, endpoint.JoinPath(path).String(), bytes.NewReader(body))
		if err != nil {
			http.Error(w, "Invalid device request", http.StatusBadRequest)
			return
		}
		owner := sha256.Sum256([]byte(principal.OwnerSubject()))
		ownerKey := hex.EncodeToString(owner[:])
		request.Header.Set(deviceTargetOwnerHeader, ownerKey)
		if action == "state" || action == "ready" || action == "reconnect" {
			if _, err := authn.RequireCapability(ctx, "web-console:write"); err == nil {
				request.Header.Set(deviceTargetPrepareHeader, "1")
			}
		}
		if forwardsLease && lease != "" {
			request.Header.Set(deviceTargetLeaseHeader, lease)
		}
		if len(body) > 0 {
			request.Header.Set("Content-Type", "application/json")
		}
		if action == "frame-stream" {
			serveWorkspaceFrameStream(w, request.WithContext(r.Context()), p.client, principal.ExpiresAt)
			return
		}
		response, err := p.client.Do(request)
		if err != nil {
			http.Error(w, "Device provider unavailable", http.StatusBadGateway)
			return
		}
		defer response.Body.Close()
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			status := response.StatusCode
			switch status {
			case http.StatusBadRequest, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusServiceUnavailable:
			default:
				status = http.StatusBadGateway
			}
			http.Error(w, "Device provider refused the request", status)
			return
		}
		if response.StatusCode == http.StatusNoContent && (action == "release" || action == "input") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		media, limit := "application/json", int64(1<<20)
		if action == "frame" || action == "history-frame" {
			media, limit = "image/png", 24<<20
		}
		actual, _, mediaErr := mime.ParseMediaType(response.Header.Get("Content-Type"))
		payload, readErr := io.ReadAll(io.LimitReader(response.Body, limit+1))
		if readErr != nil || mediaErr != nil || actual != media || len(payload) == 0 || int64(len(payload)) > limit {
			http.Error(w, "Invalid response from device provider", http.StatusBadGateway)
			return
		}
		actorTarget := workspaceactor.Target{OwnerKey: ownerKey, Provider: "device", ID: target}
		switch action {
		case "", "physical":
			payload = p.actors.projectTargetInventory(ctx, actorTarget, principal.OwnerSubject(), payload)
		case "state", "share", "take-control", "return", "ready", "claim", "reconnect":
			payload = p.actors.projectTarget(ctx, actorTarget, principal.OwnerSubject(), payload, actorHandoff)
		case "history":
			payload = p.actors.projectHistory(ctx, actorTarget, principal.OwnerSubject(), payload)
		}
		w.Header().Set("Content-Type", media)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(response.StatusCode)
		_, _ = w.Write(payload)
	})
}
