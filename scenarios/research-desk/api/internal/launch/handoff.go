package launch

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"research-desk/internal/home"
)

const ManagedHandoffPath = ManagedDispatchPath + "/handoff"

type handoffRequest struct {
	CommissionID string `json:"commission_id"`
	PacketSHA256 string `json:"packet_sha256"`
	ContractID   string `json:"contract_id"`
}

// Handoff runs after the launch callback has closed. The owner verifies the
// immutable packet digest and fresh producer evidence on each admission.
func (m *ManagedHTTP) Handoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	status := m.handoffStatus(w, r)
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]bool{"ready": status == http.StatusOK})
}

func (m *ManagedHTTP) handoffStatus(w http.ResponseWriter, r *http.Request) int {
	if !isManagedPeer(r.Context(), time.Now()) {
		return http.StatusForbidden
	}
	var req handoffRequest
	if decodeManagedJSON(http.MaxBytesReader(w, r.Body, 4096), &req) != nil {
		return http.StatusBadRequest
	}
	parts := strings.Split(req.ContractID, ":")
	if len(parts) != 3 || parts[0] != "research" || !home.FolderID.MatchString(parts[1]) ||
		!home.FolderID.MatchString(parts[2]) || !home.FolderID.MatchString(req.CommissionID) {
		return http.StatusBadRequest
	}
	if sum, err := hex.DecodeString(req.PacketSHA256); err != nil || len(sum) != 32 {
		return http.StatusBadRequest
	}
	if m.VerifyHandoff == nil {
		return http.StatusServiceUnavailable
	}
	if err := m.VerifyHandoff(r.Context(), req.CommissionID, parts[1], parts[2], req.PacketSHA256); err != nil {
		return http.StatusPreconditionFailed
	}
	return http.StatusOK
}
