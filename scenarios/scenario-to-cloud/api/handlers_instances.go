package main

import (
	"context"
	"net/http"
	"strings"

	"scenario-to-cloud/instance"
	"scenario-to-cloud/internal/httputil"
)

type qemuPublicKeyReadiness struct {
	State      string `json:"state"`
	NextAction string `json:"next_action"`
}

type qemuInstanceReadinessResponse struct {
	instance.LaneReadiness
	SSHPublicKey qemuPublicKeyReadiness `json:"ssh_public_key"`
}

// handleInstanceReadiness reports whether the disposable QEMU lane can run on
// this host. It is a read: an unready lane is a 200 report with state
// "unavailable" and one next action, never an opaque error.
func (s *Server) handleInstanceReadiness(w http.ResponseWriter, r *http.Request) {
	verify := r.URL.Query().Get("verify") == "1" || r.URL.Query().Get("verify") == "true"
	options := s.qemuReadiness
	options.VerifyImages = verify
	report := instance.Readiness(r.Context(), options)
	httputil.WriteJSON(w, http.StatusOK, qemuInstanceReadinessResponse{
		LaneReadiness: report,
		SSHPublicKey:  s.qemuPublicKeyReadiness(),
	})
}

// qemuPublicKeyReadiness observes only the supported Credential Authority
// identity and its adjacent public sidecar. It never returns the key, path,
// fingerprint, or any private material to this read-only status endpoint.
func (s *Server) qemuPublicKeyReadiness() qemuPublicKeyReadiness {
	_, err := s.resolveOperatorQEMUPublicKey(context.Background())
	if err == nil {
		return qemuPublicKeyReadiness{State: "ready", NextAction: "none"}
	}
	detail := err.Error()
	if strings.Contains(detail, "not configured") || strings.Contains(detail, "no valid public-key sidecar") || strings.Contains(detail, "public key is unavailable") {
		return qemuPublicKeyReadiness{
			State:      "missing_or_invalid",
			NextAction: "Credential Authority owner: configure the existing vrooli/scenario-to-cloud:ssh-key descriptor through its supported secure flow and ensure the adjacent .pub file contains exactly one OpenSSH public key.",
		}
	}
	return qemuPublicKeyReadiness{
		State:      "unavailable",
		NextAction: "Credential Authority owner: restore supported read access to the existing vrooli/scenario-to-cloud:ssh-key descriptor, then recheck QEMU readiness.",
	}
}
