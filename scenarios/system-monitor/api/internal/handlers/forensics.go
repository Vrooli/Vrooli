// Package handlers — forensics surfaces.
//
// The REST responses stay plain JSON with typed Go structs so existing UI
// parsers and docs remain stable. The governed Connect verbs now wrap the same
// service so a remote machine can render the same page through Bridge without
// widening authority.
package handlers

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/operatorsession"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/autoheal"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/services/forensics"
)

// ForensicsService is the subset of *forensics.Service the handler needs.
type ForensicsService interface {
	Pstore() forensics.Envelope
	BootHistory(ctx context.Context) forensics.Envelope
	MCE(ctx context.Context) forensics.Envelope
}

// AutohealClient is the subset of *autoheal.Client the handler needs.
type AutohealClient interface {
	Forensics(ctx context.Context) autoheal.Envelope
}

// ForensicsHandler serves /api/v1/forensics/*.
type ForensicsHandler struct {
	svc      ForensicsService
	autoheal AutohealClient
	bridge   *nodereach.Client
	log      logx.Logger
	now      func() time.Time
}

// NewForensicsHandler builds the handler. Passing config enables remote node
// reads through the shared Bridge transport; local forensics still works
// without Bridge.
func NewForensicsHandler(svc ForensicsService, ah AutohealClient, log logx.Logger, configs ...*config.Config) *ForensicsHandler {
	var bridge *nodereach.Client
	if len(configs) > 0 && configs[0] != nil {
		bridge = nodereach.New(nodereach.Config{
			Token:         configs[0].Server.BridgeToken,
			TokenProvider: operatorsession.LocalOwnerTokenProvider(),
		})
	}
	return &ForensicsHandler{svc: svc, autoheal: ah, bridge: bridge, log: log, now: time.Now}
}

// Pstore handles GET /api/v1/forensics/pstore.
func (h *ForensicsHandler) Pstore(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteForensics(w, r, nodeID, "pstore")
		return
	}
	httputil.JSON(w, h.svc.Pstore()) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// BootHistory handles GET /api/v1/forensics/boot-history.
func (h *ForensicsHandler) BootHistory(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteForensics(w, r, nodeID, "boot-history")
		return
	}
	httputil.JSON(w, h.svc.BootHistory(r.Context())) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// MCE handles GET /api/v1/forensics/mce.
func (h *ForensicsHandler) MCE(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteForensics(w, r, nodeID, "mce")
		return
	}
	httputil.JSON(w, h.svc.MCE(r.Context())) //nolint:errcheck // response write failure cannot be recovered after disconnect
}

// SummaryResponse aggregates the four forensics signals.
type SummaryResponse struct {
	GeneratedAt time.Time          `json:"generatedAt"`
	Pstore      forensics.Envelope `json:"pstore"`
	BootHistory forensics.Envelope `json:"bootHistory"`
	MCE         forensics.Envelope `json:"mce"`
	Autoheal    autoheal.Envelope  `json:"autoheal"`
}

func (h *ForensicsHandler) summary(ctx context.Context) SummaryResponse {
	resp := SummaryResponse{
		GeneratedAt: h.now().UTC(),
		Pstore:      h.svc.Pstore(),
		BootHistory: h.svc.BootHistory(ctx),
		MCE:         h.svc.MCE(ctx),
	}
	if h.autoheal != nil {
		resp.Autoheal = h.autoheal.Forensics(ctx)
	} else {
		resp.Autoheal = autoheal.Envelope{Reason: "autoheal client not configured"}
	}
	return resp
}

// Summary handles GET /api/v1/forensics/summary.
func (h *ForensicsHandler) Summary(w http.ResponseWriter, r *http.Request) {
	if nodeID := strings.TrimSpace(r.URL.Query().Get("node")); nodeID != "" {
		h.handleRemoteForensics(w, r, nodeID, "summary")
		return
	}
	httputil.JSON(w, h.summary(r.Context())) //nolint:errcheck // response write failure cannot be recovered after disconnect
}
