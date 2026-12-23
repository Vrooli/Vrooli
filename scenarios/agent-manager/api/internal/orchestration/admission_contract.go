// This file validates opaque admission contract snapshots and bounded contract envelopes.
package orchestration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"agent-manager/internal/domain"
)

const (
	maxAdmissionContracts = 8
	// Desk freezes planned and carried work, independent of concurrent owner slots.
	// The same per-snapshot and aggregate byte ceilings apply to both paths.
	maxResearchContracts       = 128
	maxAdmissionContractBytes  = 256 << 10
	maxAdmissionContractsBytes = 512 << 10
)

var admissionContractID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// validateAdmissionContracts checks only the generic envelope. Snapshot bytes
// remain caller-owned and are never decoded into a Research Model type.
func validateAdmissionContracts(contracts []domain.AdmissionContractSnapshot) error {
	return validateContractEnvelope(contracts, maxAdmissionContracts)
}

func validateContractEnvelope(contracts []domain.AdmissionContractSnapshot, limit int) error {
	if len(contracts) > limit {
		return fmt.Errorf("at most %d admission contracts are allowed", limit)
	}
	seen := make(map[string]struct{}, len(contracts))
	total := 0
	for i, contract := range contracts {
		if !admissionContractID.MatchString(contract.ContractID) {
			return fmt.Errorf("admission_contracts[%d].contract_id is invalid", i)
		}
		if _, ok := seen[contract.ContractID]; ok {
			return fmt.Errorf("admission contract ID %q is duplicated", contract.ContractID)
		}
		seen[contract.ContractID] = struct{}{}
		if len(contract.JSONSnapshot) == 0 || len(contract.JSONSnapshot) > maxAdmissionContractBytes || !json.Valid(contract.JSONSnapshot) {
			return fmt.Errorf("admission contract %q must contain valid JSON up to %d bytes", contract.ContractID, maxAdmissionContractBytes)
		}
		total += len(contract.JSONSnapshot)
		if total > maxAdmissionContractsBytes {
			return fmt.Errorf("admission contract snapshots exceed %d bytes total", maxAdmissionContractsBytes)
		}
		got := fmt.Sprintf("%x", sha256.Sum256(contract.JSONSnapshot))
		if len(contract.SHA256) != 64 || strings.ToLower(contract.SHA256) != contract.SHA256 || !strings.EqualFold(got, contract.SHA256) {
			return fmt.Errorf("admission contract %q SHA-256 does not match its exact JSON bytes", contract.ContractID)
		}
	}
	return nil
}

func findAdmissionContract(contracts []domain.AdmissionContractSnapshot, contractID string) (domain.AdmissionContractSnapshot, bool) {
	for _, contract := range contracts {
		if contract.ContractID == contractID {
			return contract, true
		}
	}
	return domain.AdmissionContractSnapshot{}, false
}

func admissionContractDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
